// Runs the scenarios in Claude Code's terminal, as a person has it: one
// session for each scenario in a terminal of its own (tmux), with the
// messages typed. The terminal runs in its screen reader mode, which writes
// flat text, so the driver finds what it answers by its words and never by
// its place on the screen (ADR-007). A person's first-run questions, such as
// whether to use the API key in the environment, are answered as they come.
// It decides nothing: it writes the account of what ran when, what the
// screen held, and each session's transcript.
import { execFile, execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { followQuestion } from "../ask/question.mjs";
import { brings, held, labelOf, offers, parts as partsOf } from "./lines.mjs";

const CT = "/usr/local/bin/clienttests";
const HERE = "/harness/claude-code";
const OUT = "/out";
const SURFACE = "terminal";
const PIECE = 200; // characters of a message typed at once
const NO_VIEW = "the terminal draws no view";
// What a person types for a yes-or-no field, and what the form then shows.
const BOOLEAN = { true: { key: "y", shown: "Yes" }, false: { key: "n", shown: "No" } };

class LayoutDrift extends Error {}

const pause = (ms) => new Promise((r) => setTimeout(r, ms));
let environment = process.env;
const tmux = (...args) => execFileSync("tmux", args, { encoding: "utf8", env: environment, stdio: ["ignore", "pipe", "pipe"] });
const key = (name) => tmux("send-keys", "-t", SURFACE, name);
const type = (text) => text && tmux("send-keys", "-t", SURFACE, "-l", "--", text);
// screen is all that the terminal holds, a wrapped line as one.
const screen = () => {
  try {
    return tmux("capture-pane", "-p", "-J", "-S", "-", "-t", SURFACE).split("\n").map((line) => line.trimEnd()).filter(Boolean);
  } catch {
    return []; // the CLI left, and its terminal with it
  }
};
const doneCount = () => Number(execFileSync(CT, ["wait", "-log", `${OUT}/model.jsonl`, "-done", "0", "-timeout", "0s"], { encoding: "utf8" }).trim());
const waitFor = (...args) => new Promise((resolve, reject) => {
  execFile(CT, ["wait", ...args], (error, _stdout, stderr) => {
    if (error) reject(new Error(String(stderr || error.message).trim().replace(/^clienttests: /, "")));
    else resolve();
  });
});
async function until(check, ms) {
  const deadline = Date.now() + ms;
  for (;;) {
    const found = check();
    if (found || Date.now() > deadline) return found;
    await pause(100);
  }
}

// loadLayout is this release's layout file, or the newest for a release
// without one.
function loadLayout(version, log) {
  let file = path.join(HERE, `layout-${version}.json`);
  if (!fs.existsSync(file)) {
    const newest = fs.readdirSync(HERE).filter((f) => /^layout-.+\.json$/.test(f)).sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).pop();
    log(`no layout for ${version}: trying ${newest}`);
    file = path.join(HERE, newest);
  }
  const layout = JSON.parse(fs.readFileSync(file, "utf8"));
  return {
    screens: layout.screens.map((s) => ({ ...s, text: new RegExp(s.text) })),
    targets: Object.fromEntries(Object.entries(layout.targets).map(([name, text]) => [name, new RegExp(text)])),
  };
}

// runTerminal runs every scenario. claude is the CLI, args its arguments, env
// its environment with a config folder of its own, and steps a scenario's.
export async function runTerminal({ claude, args, env, workdir, version, server, scenarios, steps, account, log, keepTranscripts }) {
  // The terminals take their environment from tmux's first command.
  environment = env;
  const { screens, targets } = loadLayout(version, log);
  const shows = (name) => screen().some((line) => targets[name].test(line));
  const drift = (what) => {
    fs.writeFileSync(`${OUT}/drift-${SURFACE}.txt`, `${screen().join("\n")}\n`);
    return new LayoutDrift(`layout drift at: ${what} in ${SURFACE}: the screen is in drift-${SURFACE}.txt`);
  };

  // keep is calibrate mode's: the screen's text at each step.
  let kept = 0;
  const keep = (step) => {
    if (process.env.DRIVE !== "calibrate") return;
    fs.mkdirSync(`${OUT}/calibrate`, { recursive: true });
    fs.writeFileSync(`${OUT}/calibrate/${String(++kept).padStart(3, "0")}-${step}.txt`, `${screen().join("\n")}\n`);
  };

  // answer types what a first-run question is answered with, and sends it once
  // the question's line holds it. A question that was given a key as it came up
  // takes no letter after it, until Enter has it ask again.
  async function answer(question) {
    if (question.type) {
      const holds = () => screen().some((line) => line.endsWith(`: ${question.type}`));
      type(question.type);
      await until(holds, 1_000);
    }
    key("Enter");
  }

  // open starts the CLI in a new terminal and answers its first-run
  // questions until it takes a message.
  async function open() {
    const since = new Date().toISOString();
    tmux("new-session", "-d", "-s", SURFACE, "-x", "200", "-y", "50", "-c", workdir, claude, "--ax-screen-reader", ...args);
    const asked = () => screens.find((s) => screen().some((line) => s.text.test(line)));
    const ready = () => shows("ready") && targets.box.test(screen().at(-1) ?? "");
    for (let i = 0; !ready(); i++) {
      const now = (await until(() => ready() || asked(), 30_000)) || undefined;
      if (now === true) break;
      if (!now || i === 20) throw drift(now ? `the question of the ${now.name}` : "the message box");
      keep(now.name.replaceAll(" ", "-"));
      await answer(now);
      await until(() => asked()?.name !== now.name, 2_000);
    }
    keep("ready");
    // The CLI takes a message before it has the server's tools.
    await waitFor("-method", "tools/list", "-since", since, "-timeout", "60s");
    await waitFor("-quiet", "1s", "-timeout", "30s");
  }

  // box is what the message box and the lines below it hold, without white
  // space, because the CLI breaks a long message over lines.
  const boxLines = () => {
    const lines = screen();
    return lines.slice(lines.findLastIndex((line) => targets.box.test(line)));
  };
  const box = () => boxLines().join("").replace(/\s/g, "");
  // send types a message in pieces, each once the box holds the one before it,
  // because the CLI takes a long text that comes at once as a pasted file.
  async function send(text) {
    await write(text);
    keep("typed");
    key("Enter");
  }
  // write types text after what the box holds of the message already.
  async function write(text, already = "") {
    for (let at = 0; at < text.length; at += PIECE) {
      type(text.slice(at, at + PIECE));
      const typed = (already + text.slice(0, at + PIECE)).replace(/\s/g, "");
      if (!(await until(() => box().includes(typed), 10_000))) throw drift("the typed message");
    }
  }

  // suggested is what the CLI suggests for the word that is being typed.
  const suggested = () => screen().map((line) => targets.suggestion.exec(line)?.[1]).filter(Boolean);
  // mention types the server's resource as a person does, after @. In a
  // template's address it types each value a letter at a time, until the value
  // is the first that the CLI suggests, and picks it when that brings what the
  // address has next. Another value is typed whole, as a person does who wants
  // this resource. It returns what it typed, the variables whose values were
  // offered, and what the CLI suggested last for each variable.
  async function mention({ resource, template, arguments: given = {} }) {
    let typed = `@${server}:`;
    if (resource) {
      await write(typed + resource);
      return { typed: typed + resource, offered: [], suggested: {} };
    }
    await write(typed);
    const offered = [], suggestions = {};
    // The address, its literal parts at the even places and the variables'
    // names at the odd ones.
    const parts = template.split(/\{(\w+)\}/);
    for (const [i, part] of parts.entries()) {
      if (i % 2 === 0) {
        // Picking a value brought what follows it, up to the next variable.
        if (part && !box().includes(typed + part)) await write(part, typed);
        typed += part;
        if (part && !(await until(() => held(boxLines(), typed), 5_000))) throw new Error(`the terminal ended the mention before ${typed}`);
        continue;
      }
      const value = given[part];
      const holds = (text) => offers(text, value);
      for (let n = 1; n <= value.length; n++) {
        await write(value[n - 1], typed + value.slice(0, n - 1));
        const offer = await until(() => suggested().some(holds), n === 1 ? 5_000 : 1_000);
        const now = suggested();
        if (now.length) suggestions[part] = now.slice(0, 10);
        if (!offer) continue;
        if (!offered.includes(part)) offered.push(part);
        if (!brings(now[0] ?? "", value, parts[i + 1])) continue;
        keep(`offered-${part}`);
        key("Tab");
        if (!(await until(() => box().includes(typed + value), 5_000))) throw drift("the picked value");
        break;
      }
      typed += value;
    }
    return { typed, offered, suggested: suggestions };
  }

  // The lines of the question that shows, from its heading on.
  const form = () => {
    const lines = screen();
    const at = lines.findLastIndex((line) => targets.question.test(line));
    return at < 0 ? [] : lines.slice(at + 1);
  };
  // names are what the form's line holds, buttons or one field, and focused
  // the one that the keyboard is on.
  const names = (line) => partsOf(line, targets.focus);
  const focused = () => {
    const line = form().find((l) => targets.focus.test(l));
    return line && names(line.slice(line.search(targets.focus)))[0];
  };
  // focus moves the keyboard to what has the name: down the form, and to the
  // right along a line that holds it.
  async function focus(is, what) {
    for (let i = 0; i < 40; i++) {
      const now = focused();
      if (now !== undefined && is(now)) return;
      const line = form().find((l) => targets.focus.test(l)) ?? "";
      key(names(line).some(is) ? "Right" : "Down");
      await until(() => focused() !== now, 1_000);
    }
    throw new Error(`the question has no ${what}`);
  }
  const button = (target) => ({
    isVisible: async () => form().some((line) => names(line).some((name) => targets[target].test(name))),
    click: async () => {
      await focus((name) => targets[target].test(name), target);
      // The CLI can miss a key that comes just as the keyboard has moved, so
      // Enter is pressed again while the question stays as it was.
      const before = form().join("\n");
      for (let i = 0; i < 5 && form().join("\n") === before; i++) {
        key("Enter");
        await until(() => form().join("\n") !== before, 1_000);
      }
    },
  });
  const escape = { isVisible: async () => form().length > 0, click: async () => key("Escape") };
  async function fill(fields) {
    const labels = fields.map((field) => field.title || field.name);
    for (const field of fields) {
      const label = field.title || field.name;
      const { key: typed, shown } = field.type === "boolean" ? BOOLEAN[field.value] : { key: String(field.value), shown: String(field.value) };
      await focus((name) => labelOf(name, labels) === label, `field ${label}`);
      type(typed);
      const holds = () => form().some((line) => targets.focus.test(line) && line.endsWith(`: ${shown}`));
      if (!(await until(holds, 10_000))) throw new Error(`the question's field ${label} never showed ${shown}`);
    }
  }

  for (const scenario of scenarios) {
    const start = new Date().toISOString();
    const notes = [];
    let status = "answered";
    try {
      await open();
      for (const [i, step] of steps(scenario).entries()) {
        if (step.say || step.prompt || step.attach) {
          const place = i + 1;
          const done = doneCount();
          const since = new Date().toISOString();
          let message = step.say;
          if (step.prompt) {
            message = [`/mcp__${server}__${step.prompt.name}`, ...Object.values(step.prompt.arguments ?? {})].join(" ");
            fs.writeFileSync(`${OUT}/${scenario.name}-${SURFACE}.prompt-${place}.json`, `${JSON.stringify({ step: place, time: since, ran: true, typed: message })}\n`);
          }
          if (step.attach) {
            const { typed, offered, suggested: suggestions } = await mention(step.attach);
            message = `${typed} ${step.attach.say}`;
            await write(` ${step.attach.say}`, typed);
            keep("typed");
            const box = boxLines().join("\n").replace(targets.box, "").trim();
            fs.writeFileSync(`${OUT}/${scenario.name}-${SURFACE}.attach-${place}.json`, `${JSON.stringify({ step: place, time: since, ran: true, typed: message, held: box, offered, suggested: suggestions })}\n`);
            key("Enter");
          } else {
            await send(message);
          }
          const question = step.call?.question;
          if (question) {
            const file = `${OUT}/${scenario.name}-${SURFACE}.question-${place}`;
            const url = { isVisible: async () => (await button("accept").isVisible()) || (await button("open").isVisible()),
              click: async () => ((await button("open").isVisible()) ? button("open") : button("accept")).click() };
            await followQuestion({
              file: `${file}.json`, step: place, time: since, question, ended: () => doneCount() > done,
              choices: { accept: url, decline: button("decline"), cancel: escape },
              after: { accept: [button("opened")] },
              fill,
              picture: async () => {
                fs.writeFileSync(`${file}.txt`, `${screen().join("\n")}\n`);
                keep("question");
              },
            });
          }
          try {
            await waitFor("-log", `${OUT}/model.jsonl`, "-done", String(done + 1), "-timeout", "90s");
          } catch {
            throw new Error(`timed out waiting for the answer to ${message}`);
          }
          if (!(await until(() => targets.box.test(screen().at(-1) ?? ""), 30_000))) throw drift("the message box after an answer");
        } else if (step.await_view_call) {
          const awaited = `did not wait for the view's ${step.await_view_call.tool} call: ${NO_VIEW}`;
          if (!notes.includes(awaited)) notes.push(awaited);
        } else if (step.press) {
          status = "failed";
          notes.push(`cannot press ${step.press.button}: ${NO_VIEW}`);
          break;
        }
      }
      await waitFor("-quiet", "1s", "-timeout", "30s");
    } catch (error) {
      if (error instanceof LayoutDrift) throw error; // stops the run, naming the step
      status = "timeout";
      notes.push(error.message.split("\n")[0].slice(0, 300));
    } finally {
      keep("end");
      fs.writeFileSync(`${OUT}/${scenario.name}-${SURFACE}.screen.txt`, `${screen().join("\n")}\n`);
      try {
        tmux("kill-session", "-t", SURFACE);
      } catch {
        // the CLI left by itself
      }
    }
    keepTranscripts(`${scenario.name}-${SURFACE}`, start);
    account("add", "-name", scenario.name, "-surface", SURFACE, "-start", start, "-status", status, "-note", notes.join("; "));
    log(SURFACE, scenario.name, status, notes.join("; "));
  }
}
