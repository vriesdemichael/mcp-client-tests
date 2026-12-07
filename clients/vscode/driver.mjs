// Drives VS Code for the client tests: starts it with a user data directory of
// its own (the server under test as its MCP server, views on), picks the
// scripted model, and runs each scenario in a chat of its own, approving each
// call. It decides nothing: it writes /out/driver.json, the account of what
// ran when, and the harness reads the logs.
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { chromium } from "playwright-core";

const CT = "/usr/local/bin/clienttests";
const config = JSON.parse(fs.readFileSync("/opt/clienttests/clienttests.json", "utf8"));
const PORT = 9333;
// VS Code, as clienttests fetch unpacked it from Microsoft's archive.
const VSCODE = process.env.CLIENTTESTS_CLIENT_DIR;
const version = JSON.parse(fs.readFileSync(path.join(VSCODE, "resources/app/package.json"), "utf8")).version;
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
const code = spawn(path.join(VSCODE, "code"), [
  "--no-sandbox", "--disable-gpu", "--password-store=basic", `--remote-debugging-port=${PORT}`,
  "--user-data-dir", path.join(home, "data"), "--extensions-dir", path.join(home, "data", "extensions"),
  `--extensionDevelopmentPath=/harness/vscode/scripted-model`,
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

  // What a surface is: the page it draws in, and how a new conversation starts
  // there. "chat" is the chat view at the side of the workbench; "agents" the
  // Agents Window, the full-width sessions window that is taking its place.
  const surfaces = (process.env.VSCODE_SURFACES || "chat,agents").split(",").map((s) => s.trim()).filter(Boolean);

  const send = async (p, message) => {
    await p.keyboard.press("Escape");
    const editor = p.locator(".interactive-input-editor").first();
    await editor.click();
    await p.keyboard.press("Control+A");
    await p.keyboard.press("Delete");
    await p.keyboard.insertText(message);
    // A message is sent when the conversation shows it as a request. An
    // Enter that lands while the window lays itself out is lost, and the
    // input keeps the message: Enter is pressed again.
    const requests = p.locator(".interactive-request");
    const before = await requests.count();
    for (let attempt = 1; ; attempt++) {
      await p.keyboard.press("Enter");
      try {
        await until(`"${message}" in the conversation`, async () => (await requests.count()) > before, 5_000, 200);
        return;
      } catch (error) {
        if (attempt === 3) throw error;
        await editor.click();
      }
    }
  };
  // VS Code's agent host asks before every call of the model's, a read too.
  const allowOn = (p) => p.locator("button, a.monaco-button").filter({ hasText: /^(Allow Once|Allow in this Session|Allow)$/ }).last();

  // The text of every frame below a window, with that of the frames inside
  // each from its own origin: VS Code draws a view in a frame inside its
  // webview's.
  const frameTexts = async (p) => {
    const texts = [];
    for (const frame of p.frames()) {
      if (frame === p.mainFrame()) continue;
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

  // press presses a button inside a view as a person would, with a real click
  // at the button: the button whose text is exactly button, in a frame that
  // shows viewText when given, a frame drawn since framesBefore first. A
  // frame from another origin is a frame of its own here, so nested views are
  // reached too. It fails naming the button when no view has it.
  const press = async (p, { button, view_text: viewText }, framesBefore) => {
    const exactly = new RegExp(`^\\s*${button.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\s*$`);
    let found;
    try {
      found = await until(`the button ${button}`, async () => {
        const candidates = [];
        for (const frame of p.frames()) {
          if (frame === p.mainFrame()) continue;
          if (viewText) {
            const text = await frame.evaluate(() => (document.body ? document.body.innerText : "")).catch(() => "");
            if (!text.includes(viewText)) continue;
          }
          const buttons = frame.locator("button, [role=button], a").filter({ hasText: exactly, visible: true });
          if (await buttons.count().catch(() => 0)) candidates.push({ button: buttons.last(), fresh: !framesBefore.has(frame) });
        }
        return candidates.filter((c) => c.fresh).pop() || candidates.pop();
      }, 30_000);
    } catch {
      throw new Error(`no button "${button}"${viewText ? ` in a view showing "${viewText}"` : ""}`);
    }
    await found.button.click({ timeout: 30_000 });
  };

  // untilShown waits until the views drawn since shownBefore show each text.
  const untilShown = async (p, texts, shownBefore) => {
    if (!texts || texts.length === 0) return;
    await until(`the views to show ${texts.join(", ")}`, async () => {
      const drawn = (await frameTexts(p)).filter((t) => !shownBefore.has(t)).join("\n");
      return texts.every((text) => drawn.includes(text));
    }, 30_000).catch(() => { /* the record says what was missing */ });
  };

  const modelLines = () => (fs.existsSync("/out/model.jsonl") ? fs.readFileSync("/out/model.jsonl", "utf8").split("\n").length : 0);

  // warmUp has the conversation answer a message without a script first.
  // VS Code 1.149 starts a server for each conversation and draws a view
  // only if it read the view's page while listing that server's tools, before
  // the model's call (measured 2026-12-06, in bb and mm-mcp): a scripted model
  // answers at once and can win that race, which a real model, thinking for
  // seconds, does not. The first chat after VS Code starts never draws one.
  // quiet waits until the server's traffic pauses for two seconds: a
  // conversation's server has listed its tools and read the page, or a view
  // has made its own calls.
  const quiet = (what) => {
    try {
      execFileSync(CT, ["wait", "-quiet", "2s", "-timeout", "30s"], { stdio: "pipe" });
    } catch {
      throw new Error(`the server's traffic did not pause after ${what}`);
    }
  };

  const warmUp = async (surface, p) => {
    const before = modelLines();
    await send(p, "Hello");
    await until(`the warm-up answer in ${surface}`, () => modelLines() > before, 60_000);
    quiet(`the warm-up in ${surface}`);
  };

  // runSurface runs every scenario in a conversation of its own on page p,
  // each after a warm-up message, and after a warm-up conversation.
  const runSurface = async (surface, p, newConversation) => {
    await warmUp(surface, p);

    for (const scenario of config.scenarios) {
      const shownBefore = new Set(await frameTexts(p));
      const framesBefore = new Set(p.frames());
      const start = new Date().toISOString();
      let status = "answered", note = "";
      // since is when the last say or press was made: a view's call awaited
      // after it must come later.
      let since = start;
      try {
        await newConversation();
        await warmUp(surface, p);
        for (const step of scenario.steps) {
          if (step.say) {
            const done = doneCount();
            since = new Date().toISOString();
            await send(p, step.say);
            const allow = allowOn(p);
            await until(`the answer to ${step.say}`, async () => {
              if (await allow.isVisible().catch(() => false)) await allow.click();
              return doneCount() > done;
            }, 90_000);
          } else if (step.press) {
            since = new Date().toISOString();
            try {
              await press(p, step.press, framesBefore);
            } catch (error) {
              status = "failed";
              throw error;
            }
          } else if (step.await_view_call) {
            const awaited = step.await_view_call;
            try {
              execFileSync(CT, ["wait", "-view-call", awaited.tool, "-argument", awaited.argument ?? "", "-since", since, "-timeout", "90s"], { stdio: "pipe" });
            } catch {
              throw new Error(`the view never called ${awaited.tool}${awaited.argument ? ` with ${awaited.argument}` : ""}`);
            }
          }
        }
        await untilShown(p, scenario.expect_view_text, shownBefore);
        // The view's own calls belong to this scenario: it ends once the
        // server's traffic pauses.
        quiet(scenario.name);
      } catch (error) {
        if (status === "answered") status = "timeout";
        note = error.message.slice(0, 300);
        failed = true;
      }
      await p.screenshot({ path: `/out/${scenario.name}-${surface}.png` }).catch(() => {});
      // What the views drew in this scenario: frames whose text is new.
      const drawn = (await frameTexts(p)).filter((t) => !shownBefore.has(t));
      fs.writeFileSync(`/out/${scenario.name}-${surface}.view.txt`, drawn.join("\n----\n"));
      account("add", "-name", scenario.name, "-surface", surface, "-start", start, "-status", status, "-note", note);
      log(surface, scenario.name, status, note);
    }
  };

  if (surfaces.includes("chat")) {
    await runSurface("chat", page, () => page.locator('a.action-label[aria-label^="New Chat"]').first().click());
  }

  if (surfaces.includes("agents")) {
    await runCommand("Chat: Open Agents Window");
    const agents = await until("the Agents Window", () => browser.contexts().flatMap((c) => c.pages()).find((p) => p.url().includes("/sessions/")), 60_000);
    await agents.locator(".interactive-input-editor").first().waitFor({ timeout: 60_000 });
    await until("the scripted model in the Agents Window", async () => {
      if (await agents.locator('[aria-label^="Models, Scripted model"]').count()) return true;
      await agents.keyboard.press("Escape");
      const picker = agents.locator('[aria-label^="Models, "]').first();
      if (await picker.isVisible()) {
        await picker.click();
        const row = agents.locator(".quick-input-widget .monaco-list-row, .context-view .monaco-list-row, .context-view .action-item").filter({ hasText: /Scripted model/ }).first();
        if (await row.isVisible()) await row.click();
      }
      return false;
    }, 60_000, 1000);
    // Whether the Agents Window has opened its side panel (Changes and Files)
    // when it is ready depends on timing, and the panel takes a view's room.
    // Each conversation starts with it closed, so what is measured does not
    // depend on that race. Opening it instead brings an editor into the side
    // pane as well, which moves the input as a message is sent.
    const hideSidePanel = async () => {
      const toggle = agents.getByRole("button", { name: /^Toggle Side Panel\b/ }).first();
      await toggle.waitFor({ timeout: 30_000 });
      if ((await toggle.getAttribute("aria-pressed")) !== "true") return;
      await toggle.click();
      await until("the Agents Window's side panel to close", async () => (await toggle.getAttribute("aria-pressed")) === "false", 10_000, 200);
    };
    await hideSidePanel();
    await agents.screenshot({ path: "/out/agents-ready.png" }).catch(() => {});
    await runSurface("agents", agents, async () => {
      await agents.keyboard.press("Escape");
      await agents.locator('[aria-label^="New Session"]').first().click();
      await agents.locator(".interactive-input-editor").first().waitFor({ timeout: 30_000 });
      await hideSidePanel();
    });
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
