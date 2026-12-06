// Drives VS Code for the client tests: starts it with a user data directory of
// its own (the server under test as its MCP server, views on), picks the
// scripted model, and runs each scenario in a chat of its own, approving each
// call. It decides nothing: it writes /out/driver.json, the account of what
// ran when, and the harness reads the logs.
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { chromium } from "playwright-core";

const CT = "/opt/clienttests/clienttests";
const config = JSON.parse(fs.readFileSync("/opt/clienttests/clienttests.json", "utf8"));
const PORT = 9333;
const version = JSON.parse(fs.readFileSync("/opt/vscode/resources/app/package.json", "utf8")).version;
const account = (...args) => execFileSync(CT, ["account", ...args]);
const log = (...a) => console.error(new Date().toISOString().slice(11, 19), ...a);
const doneCount = () => {
  try {
    return fs.readFileSync("/out/model.jsonl", "utf8").split("\n").filter((l) => l.includes('"text":"Done."')).length;
  } catch {
    return 0;
  }
};

async function until(what, check, ms = 90_000, every = 500) {
  const deadline = Date.now() + ms;
  let last;
  while (Date.now() < deadline) {
    try {
      const found = await check();
      if (found) return found;
    } catch (error) {
      last = error;
    }
    await new Promise((r) => setTimeout(r, every));
  }
  throw new Error(`timed out waiting for ${what}${last ? `: ${last.message}` : ""}`);
}

account("init", "-client", "vscode", "-version", version, "-mode", "scripted model through a language-model provider extension");

const home = fs.mkdtempSync("/tmp/vscode-");
const user = path.join(home, "data", "User");
fs.mkdirSync(user, { recursive: true });
fs.mkdirSync(path.join(home, "workspace"));
fs.writeFileSync(path.join(user, "settings.json"), JSON.stringify({
  "chat.mcp.autostart": "never", "chat.mcp.apps.enabled": true, "chat.tools.autoApprove": true,
  "security.workspace.trust.enabled": false, "telemetry.telemetryLevel": "off", "update.mode": "none",
  "extensions.autoUpdate": false, "workbench.startupEditor": "none",
  "chat.mcp.discovery.enabled": { "claude-desktop": false, "copilot": false, "windsurf": false, "cursor-global": false, "cursor-workspace": false },
}));
fs.writeFileSync(path.join(user, "mcp.json"), JSON.stringify({ servers: { [config.server]: { type: "stdio", command: CT, args: ["serve"] } } }));
const vscodeLog = fs.openSync("/out/vscode.log", "w");
const code = spawn("/opt/vscode/code", [
  "--no-sandbox", "--disable-gpu", "--password-store=basic", `--remote-debugging-port=${PORT}`,
  "--user-data-dir", path.join(home, "data"), "--extensions-dir", path.join(home, "data", "extensions"),
  `--extensionDevelopmentPath=/harness/scripted-model`,
  "--skip-welcome", "--skip-release-notes", "--disable-workspace-trust", "--new-window", path.join(home, "workspace"),
], { env: { ...process.env, SCRIPTED_MODEL_URL: "http://127.0.0.1:18080" }, stdio: ["ignore", vscodeLog, vscodeLog], detached: true });

let browser, page, failed = false;
try {
  await until("VS Code's debugging port", async () => (await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok);
  browser = await chromium.connectOverCDP(`http://127.0.0.1:${PORT}`);
  page = await until("the workbench", () => browser.contexts().flatMap((c) => c.pages()).find((p) => p.url().startsWith("vscode-file")));

  const runCommand = async (name) => {
    const input = page.locator(".quick-input-widget input");
    const row = page.locator(".quick-input-widget .monaco-list-row", { hasText: name }).filter({ hasNotText: "Ask in Chat" }).first();
    await until(`the command ${name}`, async () => {
      if (await row.isVisible()) return true;
      if (!(await input.isVisible())) {
        await page.keyboard.press("Escape");
        await page.keyboard.press("Control+Shift+P");
        return false;
      }
      await input.fill(">");
      await input.fill(">" + name);
      return false;
    }, 90_000, 1000);
    await row.click();
  };

  await until("the workbench to show", async () => page.locator(".monaco-workbench").isVisible());
  await until("the welcome to be gone", async () => {
    const overlay = page.locator(".onboarding-a-overlay.visible");
    if (!(await overlay.count())) return true;
    const choice = overlay.getByText(/Continue without Signing In|Skip|Continue|Next|Done|Get Started|Close/).last();
    if (await choice.count()) await choice.click();
    else await page.keyboard.press("Escape");
    return false;
  }, 60_000, 1000);
  await runCommand("Chat: Open Chat");
  await until("the chat's input", async () => page.locator(".interactive-input-editor").first().isVisible());
  // A model an extension offers is listed once the models were managed once.
  await runCommand("Chat: Manage Language Models");
  const modal = page.locator(".monaco-modal-editor-block");
  await until("the language models", async () => modal.isVisible());
  await until("the language models to close", async () => {
    if (!(await modal.count())) return true;
    await page.keyboard.press("Escape");
    return false;
  }, 30_000);
  await until("the scripted model, picked", async () => {
    if (await page.locator('[aria-label^="Models, Scripted model"]').count()) return true;
    await page.keyboard.press("Escape");
    const picker = page.locator('[aria-label^="Models, "]').first();
    if (await picker.isVisible()) {
      await picker.click();
      const row = page.locator(".quick-input-widget .monaco-list-row, .context-view .monaco-list-row, .context-view .action-item").filter({ hasText: /Scripted model/ }).first();
      if (await row.isVisible()) await row.click();
    }
    return false;
  }, 60_000, 1000);
  log("ready");

  const send = async (message) => {
    await page.keyboard.press("Escape");
    const editor = page.locator(".interactive-input-editor").first();
    await editor.click();
    await page.keyboard.press("Control+A");
    await page.keyboard.press("Delete");
    await page.keyboard.insertText(message);
    await page.keyboard.press("Enter");
  };
  // VS Code's agent host asks before every call of the model's, a read too.
  const allow = page.locator("button, a.monaco-button").filter({ hasText: /^(Allow Once|Allow in this Session|Allow)$/ }).last();

  // The text of every frame below the window, with that of the frames inside
  // each from its own origin: VS Code draws a view in a frame inside its
  // webview's.
  const frameTexts = async () => {
    const texts = [];
    for (const frame of page.frames()) {
      if (frame === page.mainFrame()) continue;
      texts.push(await frame.evaluate(() => {
        const out = [];
        const walk = (doc) => {
          if (!doc) return;
          out.push(doc.body ? doc.body.innerText : "");
          for (const inner of doc.querySelectorAll("iframe")) {
            try { walk(inner.contentDocument); } catch { /* another origin, listed itself */ }
          }
        };
        walk(document);
        return out.join("\n").trim();
      }).catch(() => ""));
    }
    return texts.filter(Boolean);
  };

  // VS Code 1.149 draws no view in the first chat after it starts, whatever
  // the tool (measured 2026-12-06): it reads a view's page when it lists a
  // chat's tools, except in the first. A chat without a script comes first.
  {
    const before = fs.existsSync("/out/model.jsonl") ? fs.readFileSync("/out/model.jsonl", "utf8").split("\n").length : 0;
    await send("Hello");
    await until("the warm-up chat's answer", () => fs.existsSync("/out/model.jsonl") && fs.readFileSync("/out/model.jsonl", "utf8").split("\n").length > before, 60_000);
    await new Promise((r) => setTimeout(r, 2000));
  }

  let first = false;
  for (const scenario of config.scenarios) {
    const shownBefore = new Set(await frameTexts());
    const start = new Date().toISOString();
    let status = "answered", note = "";
    try {
      if (!first) await page.locator('a.action-label[aria-label^="New Chat"]').first().click();
      first = false;
      for (const [i, message] of scenario.messages.entries()) {
        const before = doneCount();
        const sent = new Date().toISOString();
        await send(message);
        await until(`the answer to ${message}`, async () => {
          if (await allow.isVisible().catch(() => false)) await allow.click();
          return doneCount() > before;
        }, 90_000);
        const awaited = scenario.await_view_call;
        if (awaited && i < scenario.messages.length - 1) {
          execFileSync(CT, ["wait", "-view-call", awaited.tool, "-argument", awaited.argument ?? "", "-since", sent, "-timeout", "90s"]);
        }
      }
      // Let the view's own checks run before the next scenario.
      await new Promise((r) => setTimeout(r, 4000));
    } catch (error) {
      status = "timeout";
      note = error.message.slice(0, 300);
      failed = true;
    }
    await page.screenshot({ path: `/out/${scenario.name}-chat.png` }).catch(() => {});
    // What the views drew in this scenario: frames whose text is new.
    const drawn = (await frameTexts()).filter((t) => !shownBefore.has(t));
    fs.writeFileSync(`/out/${scenario.name}-chat.view.txt`, drawn.join("\n----\n"));
    account("add", "-name", scenario.name, "-surface", "chat", "-start", start, "-status", status, "-note", note);
    log(scenario.name, status);
  }
} catch (error) {
  failed = true;
  log("FAILED", error.message);
  if (page) await page.screenshot({ path: "/out/failure.png" }).catch(() => {});
} finally {
  if (browser) await browser.close().catch(() => {});
  try { process.kill(-code.pid, "SIGTERM"); } catch { /* gone */ }
  process.exit(failed ? 1 : 0);
}
