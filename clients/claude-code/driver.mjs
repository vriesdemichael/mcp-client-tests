// Drives Claude Code's CLI for the client tests: starts the scripted model and
// runs each scenario of /opt/clienttests/clienttests.json as one conversation
// without a person, and then once more in its terminal (terminal.mjs).
// Without a person, a conversation sends its first message with `claude -p`
// and each later one in the same session with `claude -p --resume <session
// id>`, the id the first run's stream-json names. Every tool the scenarios script is allowed up front, so nothing asks.
// The CLI draws no view: a step that waits for a view's call is skipped and
// the account says so, a press fails. It decides nothing: it writes
// /out/driver.json (the account of what ran when), each run's stream-json as
// /out/<scenario>-<n>.jsonl, each session's transcript and /out/runtime.json.
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { runTerminal } from "./terminal.mjs";

const CT = "/usr/local/bin/clienttests";
// The CLI, laid out as `npm install -g` lays it out, where clienttests fetch
// unpacked it.
const CLAUDE = path.join(process.env.CLIENTTESTS_CLIENT_DIR, "bin", "claude");
const CONFIG = JSON.parse(fs.readFileSync("/opt/clienttests/clienttests.json", "utf8"));
const SERVER = CONFIG.server;
const OUT = "/out";
const MODEL_URL = "http://127.0.0.1:18080";
// The CLI logs unrecognized_model for an id it does not know; a known id is
// only a name sent to the scripted model.
const MODEL_ID = "claude-sonnet-5-5";
const SURFACE = "cli";
const NO_VIEW = "the CLI draws no view";
const ANSWER_TIMEOUT = 120_000;

const log = (...parts) => console.error(new Date().toISOString().slice(11, 19), ...parts);
const account = (...args) => execFileSync(CT, ["account", ...args], { stdio: ["ignore", "ignore", "inherit"] });
const scripted = (message) => (/SCRIPT[ _]([\w.-]+)/.exec(message) || [])[1];
const firstLine = (text) => String(text ?? "").trim().split("\n")[0].slice(0, 300);

// A scenario's steps, or, in a config that gives only messages, its says with
// the scenario's await_view_call after each but the last, as LoadConfig makes them.
const steps = (scenario) => scenario.steps ?? scenario.messages.flatMap((say, i, all) =>
  (scenario.await_view_call && i < all.length - 1 ? [{ say }, { await_view_call: scenario.await_view_call }] : [{ say }]));

// Every tool a scenario scripts, as the CLI names it: the server's as
// mcp__<server>__<tool>, a client's own (mcp__...) as written.
const allowed = [...new Set(CONFIG.scenarios
  .flatMap((scenario) => steps(scenario).map((step) => step.say && scripted(step.call ? `SCRIPT_${step.call.tool}` : step.say)).filter(Boolean))
  .map((tool) => (tool.startsWith("mcp__") ? tool : `mcp__${SERVER}__${tool}`)))];

const home = fs.mkdtempSync(path.join(os.tmpdir(), "claude-"));
const configDir = path.join(home, "config");
const workdir = path.join(home, "work");
fs.mkdirSync(workdir);
const mcpConfig = path.join(home, "mcp.json");
// The server under test: `clienttests serve` for a stdio server, or the
// harness's proxy for an HTTP one, as /opt/clienttests/server.json says.
const served = fs.existsSync("/opt/clienttests/server.json")
  ? JSON.parse(fs.readFileSync("/opt/clienttests/server.json", "utf8")) : { type: "stdio" };
fs.writeFileSync(mcpConfig, JSON.stringify({ mcpServers: { [SERVER]: served.type === "http"
  ? { type: "http", url: served.url }
  : { type: "stdio", command: CT, args: ["serve"] } } }));
const env = {
  ...process.env,
  CLAUDE_CONFIG_DIR: configDir,
  ANTHROPIC_BASE_URL: MODEL_URL,
  ANTHROPIC_API_KEY: "placeholder-not-a-secret",
  CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
  DISABLE_AUTOUPDATER: "1",
};

// claude runs `claude -p` once and keeps its stream-json in file. It resolves
// to what the stream says: the session, the result line, and how it ended.
function claude(prompt, session, file) {
  const args = ["-p", prompt, "--mcp-config", mcpConfig, "--strict-mcp-config", "--allowedTools", allowed.join(","),
    "--model", MODEL_ID, "--output-format", "stream-json", "--verbose"];
  if (session) args.push("--resume", session);
  return new Promise((resolve) => {
    const child = spawn(CLAUDE, args, { cwd: workdir, env, stdio: ["ignore", "pipe", "pipe"] });
    let stdout = "";
    let stderr = "";
    let timedOut = false;
    child.stdout.on("data", (chunk) => (stdout += chunk));
    child.stderr.on("data", (chunk) => (stderr += chunk));
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill("SIGTERM");
    }, ANSWER_TIMEOUT);
    child.on("close", (code) => {
      clearTimeout(timer);
      fs.writeFileSync(file, stdout);
      if (stderr.trim()) fs.writeFileSync(file.replace(/\.jsonl$/, ".stderr.txt"), stderr);
      const lines = stdout.split("\n").flatMap((line) => {
        try {
          return [JSON.parse(line)];
        } catch {
          return [];
        }
      });
      const init = lines.find((line) => line.type === "system" && line.subtype === "init");
      const result = lines.findLast((line) => line.type === "result");
      resolve({ code, timedOut, session: init?.session_id ?? result?.session_id, result, stderr });
    });
  });
}

// keepTranscripts copies each session's transcript, which the CLI keeps under
// CLAUDE_CONFIG_DIR/projects, to /out.
function keepTranscripts(name, sessions) {
  const projects = path.join(configDir, "projects");
  if (!fs.existsSync(projects)) return;
  const files = fs.readdirSync(projects, { recursive: true }).map(String);
  sessions.forEach((session, i) => {
    const found = files.find((file) => path.basename(file) === `${session}.jsonl`);
    const to = sessions.length === 1 ? `${name}.transcript.jsonl` : `${name}.${i + 1}.transcript.jsonl`;
    if (found) fs.copyFileSync(path.join(projects, found), path.join(OUT, to));
  });
}

async function until(what, check, ms = 30_000) {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    try {
      if (await check()) return;
    } catch {
      // not up yet
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`timed out waiting for ${what}`);
}

const model = spawn(CT, ["model", "-addr", "127.0.0.1:18080", "-server", SERVER, "-config", "/opt/clienttests/clienttests.json", "-log", `${OUT}/model.jsonl`],
  { stdio: ["ignore", "ignore", fs.openSync(`${OUT}/model.err`, "w")] });
let exit = 0;
try {
  await until("the scripted model", async () => (await fetch(`${MODEL_URL}/v1/models`)).ok);
  const version = execFileSync(CLAUDE, ["--version"], { env, cwd: workdir }).toString().trim();
  fs.writeFileSync(`${OUT}/runtime.json`, JSON.stringify({ "claude --version": version, node: process.version, model: MODEL_ID,
    allowedTools: allowed }, null, 2) + "\n");
  account("init", "-client", "claude-code", "-version", version.split(" ")[0],
    "-mode", "ANTHROPIC_BASE_URL gateway, placeholder key, scripted Anthropic Messages", "-no-views");

  for (const scenario of CONFIG.scenarios) {
    const start = new Date().toISOString();
    const notes = [];
    const sessions = [];
    let status = "answered";
    let said = 0;
    for (const step of steps(scenario)) {
      if (step.say || step.prompt) {
        said++;
        let message = step.say;
        if (step.prompt) {
          // The CLI runs a server's prompt as a slash command, and takes the
          // arguments by their place.
          message = [`/mcp__${SERVER}__${step.prompt.name}`, ...Object.values(step.prompt.arguments ?? {})].join(" ");
          const place = steps(scenario).indexOf(step) + 1;
          fs.writeFileSync(path.join(OUT, `${scenario.name}-${SURFACE}.prompt-${place}.json`),
            `${JSON.stringify({ step: place, time: new Date().toISOString(), ran: true, typed: message })}\n`);
        }
        if (step.call?.question) {
          const place = steps(scenario).indexOf(step) + 1;
          fs.writeFileSync(path.join(OUT, `${scenario.name}-${SURFACE}.question-${place}.json`),
            `${JSON.stringify({ step: place, time: new Date().toISOString(), shown: false, nobody: "claude -p runs without a person" })}\n`);
        }
        const ran = await claude(message, sessions.at(-1), path.join(OUT, `${scenario.name}-${said}.jsonl`));
        if (ran.session && !sessions.includes(ran.session)) {
          if (sessions.length) notes.push(`--resume went on in a new session ${ran.session}`);
          sessions.push(ran.session);
        }
        if (ran.timedOut) {
          status = "timeout";
          notes.push(`no answer to ${message} in ${ANSWER_TIMEOUT / 1000} s`);
          break;
        }
        if (ran.code !== 0 || !ran.result || ran.result.is_error) {
          status = "failed";
          notes.push(`claude -p exited ${ran.code}: ${firstLine(ran.result?.result ?? ran.stderr)}`);
          break;
        }
      } else if (step.attach) {
        // claude -p leaves a mention of a resource as the text it is.
        const place = steps(scenario).indexOf(step) + 1;
        fs.writeFileSync(path.join(OUT, `${scenario.name}-${SURFACE}.attach-${place}.json`),
          `${JSON.stringify({ step: place, time: new Date().toISOString(), ran: false })}\n`);
      } else if (step.await_view_call) {
        const awaited = `did not wait for the view's ${step.await_view_call.tool} call: ${NO_VIEW}`;
        if (!notes.includes(awaited)) notes.push(awaited);
      } else if (step.press) {
        status = "failed";
        notes.push(`cannot press ${step.press.button}: ${NO_VIEW}`);
        break;
      }
    }
    keepTranscripts(scenario.name, sessions);
    account("add", "-name", scenario.name, "-surface", SURFACE, "-start", start, "-status", status, "-note", notes.join("; "));
    log(scenario.name, status, notes.join("; "));
  }

  // The terminal has a config folder of its own, so it starts as it does for
  // a person who has just installed it.
  const terminalConfig = path.join(home, "terminal-config");
  const started = new Date().toISOString();
  try {
    await runTerminal({
      claude: CLAUDE, workdir, version: version.split(" ")[0], server: SERVER, scenarios: CONFIG.scenarios, steps, account, log,
      env: { ...env, CLAUDE_CONFIG_DIR: terminalConfig },
      args: ["--mcp-config", mcpConfig, "--strict-mcp-config", "--allowedTools", allowed.join(","), "--model", MODEL_ID, "--permission-mode", "default"],
      keepTranscripts: (name, since) => {
        const projects = path.join(terminalConfig, "projects");
        if (!fs.existsSync(projects)) return;
        for (const file of fs.readdirSync(projects, { recursive: true }).map((f) => path.join(projects, String(f)))) {
          if (file.endsWith(".jsonl") && fs.statSync(file).mtime >= new Date(since)) fs.copyFileSync(file, path.join(OUT, `${name}.transcript.jsonl`));
        }
      },
    });
  } catch (error) {
    account("rest", "-surface", "terminal", "-start", started, "-status", "failed", "-note", error.message);
    throw error;
  }
} catch (error) {
  log("driver:", error.message);
  exit = 1;
} finally {
  model.kill();
}
process.exit(exit);
