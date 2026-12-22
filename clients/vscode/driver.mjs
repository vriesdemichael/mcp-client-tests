// Drives VS Code for the client tests: starts it with a user data directory of
// its own (the server under test as its MCP server, views on), picks the
// scripted model, and runs each scenario in a chat of its own, approving each
// call. It decides nothing: it writes /out/driver.json, the account of what
// ran when, and the harness reads the logs.
import { execFile, execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { chromium } from "playwright-core";
import { followQuestion } from "../ask/question.mjs";
import { followLink, openedCount } from "../open/link.mjs";

const CT = "/usr/local/bin/clienttests";
const config = JSON.parse(fs.readFileSync("/opt/clienttests/clienttests.json", "utf8"));
const PORT = 9333;
// VS Code, as clienttests fetch unpacked it from Microsoft's archive.
const VSCODE = process.env.CLIENTTESTS_CLIENT_DIR;
const version = JSON.parse(fs.readFileSync(path.join(VSCODE, "resources/app/package.json"), "utf8")).version;
const account = (...args) => execFileSync(CT, ["account", ...args]);
const log = (...a) => console.error(new Date().toISOString().slice(11, 19), ...a);
// How many turns the model ended (Done, or no tool offered), and how many requests it
// had: the binary reads its log (ADR-009).
const modelCount = (what) => Number(execFileSync(CT, ["wait", "-log", "/out/model.jsonl", what, "0", "-timeout", "0s"], { encoding: "utf8" }).trim());
const doneCount = () => modelCount("-done");
// waitFor runs `clienttests wait` with args and fails with what it said. It
// does not block the driver while the binary waits: Playwright holds each new
// frame of the window until the driver answers for it, so a view that opens
// during a blocking wait would not run until the wait ends.
const waitFor = (args) => new Promise((resolve, reject) => {
  execFile(CT, ["wait", ...args], (error, _stdout, stderr) => {
    if (error) reject(new Error(String(stderr || error.message).trim().replace(/^clienttests: /, "")));
    else resolve();
  });
});

// What the driver finds in VS Code's own windows is in this release's layout
// file, by ARIA role and accessible name; a release without one tries the
// newest, and a calibrate run makes it one.
const HERE = "/harness/vscode";
const layoutFile = (() => {
  const exact = path.join(HERE, `layout-${version}.json`);
  if (fs.existsSync(exact)) return exact;
  const newest = fs.readdirSync(HERE).filter((f) => /^layout-.+\.json$/.test(f))
    .sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).pop();
  log(`no layout for ${version}: trying ${newest}; run with DRIVE=calibrate to make one`);
  return path.join(HERE, newest);
})();
const targets = JSON.parse(fs.readFileSync(layoutFile, "utf8")).targets;
const escape = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
// find is the layout's target key on p: a name starting with ~ is a regular
// expression, and {} in it stands for subject.
const find = (p, key, subject = "") => {
  const target = targets[key];
  if (!target) throw new Error(`${path.basename(layoutFile)} has no target ${key}`);
  const options = {};
  if (target.name !== undefined) {
    options.name = target.name.startsWith("~")
      ? new RegExp(target.name.slice(1).replaceAll("{}", () => escape(subject)))
      : target.name.replaceAll("{}", () => subject);
    options.exact = true;
  }
  if (target.level !== undefined) options.level = target.level;
  return (target.within ? find(p, target.within) : p).getByRole(target.role, options);
};

// A step finds and presses something in VS Code's own windows. One that does
// not find it stops the run with "layout drift at: <step>", a screenshot and
// the window's ARIA tree (/out/drift-*). DRIVE=calibrate walks every step
// without stopping and keeps both for each in /out/calibrate/, with
// steps.txt saying what each found, for whoever repairs the layout file.
const CALIBRATE = process.env.DRIVE === "calibrate";
if (CALIBRATE) fs.mkdirSync("/out/calibrate", { recursive: true });
class LayoutDrift extends Error {}
let evidenceCount = 0;
const evidence = async (p, prefix, label) => {
  const slug = label.replace(/[^A-Za-z0-9]+/g, "-").replace(/^-|-$/g, "").toLowerCase();
  const stem = `${prefix}${String(++evidenceCount).padStart(2, "0")}-${slug}`;
  await p.screenshot({ path: `${stem}.png`, scale: "css" }).catch(() => {});
  const tree = await p.locator("body").ariaSnapshot({ timeout: 10_000 }).catch((error) => `no tree: ${error.message}`);
  fs.writeFileSync(`${stem}.aria.yml`, `${tree}\n`);
  return path.basename(stem);
};
// keep keeps the window as it is now, in a calibrate run: for what shows
// only for a moment, such as a list to pick from.
const keep = async (p, label) => {
  if (CALIBRATE) await evidence(p, "/out/calibrate/", label);
};
const step = async (p, name, act) => {
  try {
    const result = await act();
    if (CALIBRATE) fs.appendFileSync("/out/calibrate/steps.txt", `${await evidence(p, "/out/calibrate/", name)}: ${name}: found\n`);
    return result;
  } catch (error) {
    if (CALIBRATE) {
      fs.appendFileSync("/out/calibrate/steps.txt", `${await evidence(p, "/out/calibrate/", name)}: ${name}: NOT FOUND: ${error.message}\n`);
      return undefined;
    }
    await evidence(p, "/out/drift-", name);
    throw new LayoutDrift(`layout drift at: ${name}: ${error.message}`);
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
  // Screen reader optimized mode: without it an editor, the chat's input
  // too, tells the accessibility tree only that it is not accessible.
  "editor.accessibilitySupport": "on",
  // VS Code draws its questions, such as whether to open a link, in its own
  // window, where the driver can answer them. Left to the system, as it is
  // on a desktop, a question is a window of the system's.
  "window.dialogStyle": "custom",
  "chat.mcp.discovery.enabled": { "claude-desktop": false, "copilot": false, "windsurf": false, "cursor-global": false, "cursor-workspace": false },
}));
// The server under test: `clienttests serve` for a stdio server, or the
// harness's proxy for an HTTP one, as /opt/clienttests/server.json says.
const served = fs.existsSync("/opt/clienttests/server.json")
  ? JSON.parse(fs.readFileSync("/opt/clienttests/server.json", "utf8")) : { type: "stdio" };
fs.writeFileSync(path.join(user, "mcp.json"), JSON.stringify({ servers: { [config.server]: served.type === "http"
  ? { type: "http", url: served.url }
  : { type: "stdio", command: CT, args: ["serve"] } } }));
const vscodeLog = fs.openSync("/out/vscode.log", "w");
// Two device pixels to a CSS pixel, on a screen twice the size
// (entrypoint.sh), so the window keeps its size in CSS pixels and a view's
// image is sharp. The screenshots of the whole window stay at CSS pixels.
// The extension that offers the scripted model is installed, as a person's
// extensions are, and not loaded for development, which VS Code says in the
// window's title.
const extensions = path.join(home, "data", "extensions");
const { publisher, name: extension, version: extensionVersion } = JSON.parse(fs.readFileSync("/harness/vscode/scripted-model/package.json", "utf8"));
fs.cpSync("/harness/vscode/scripted-model", path.join(extensions, `${publisher}.${extension}-${extensionVersion}`), { recursive: true });
const code = spawn(path.join(VSCODE, "code"), [
  "--no-sandbox", "--disable-gpu", "--password-store=basic", `--remote-debugging-port=${PORT}`, "--force-device-scale-factor=2",
  "--user-data-dir", path.join(home, "data"), "--extensions-dir", extensions,
  "--skip-welcome", "--skip-release-notes", "--disable-workspace-trust", "--new-window", path.join(home, "workspace"),
], { env: { ...process.env, SCRIPTED_MODEL_URL: "http://127.0.0.1:18080" }, stdio: ["ignore", vscodeLog, vscodeLog], detached: true });

let browser, page, failed = false;
try {
  await until("VS Code's debugging port", async () => (await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok);
  browser = await chromium.connectOverCDP(`http://127.0.0.1:${PORT}`);
  page = await until("the workbench", () => browser.contexts().flatMap((c) => c.pages()).find((p) => p.url().startsWith("vscode-file")));

  const runCommand = async (name) => {
    const input = find(page, "command-input");
    const row = find(page, "command", name).first();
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
    await keep(page, `the command ${name}`);
    await row.click();
  };

  await step(page, "the workbench shows", () => until("the workbench to show", async () => find(page, "workbench").first().isVisible()));
  await step(page, "get past the welcome", () => until("the welcome to be gone", async () => {
    if (!(await find(page, "welcome").count())) return true;
    await keep(page, "the welcome");
    const close = find(page, "welcome-close").first();
    if (await close.isVisible()) await close.click();
    else await page.keyboard.press("Escape");
    return false;
  }, 60_000, 1000));
  await step(page, "open the chat", async () => {
    await runCommand("Chat: Open Chat");
    await until("the chat's input", async () => find(page, "chat-input").first().isVisible());
  });
  // A model an extension offers is listed once the models were managed once.
  await step(page, "manage the language models", async () => {
    await runCommand("Chat: Manage Language Models");
    const modal = find(page, "language-models");
    await until("the language models", async () => modal.isVisible());
    await keep(page, "the language models");
    await until("the language models to close", async () => {
      if (!(await modal.count())) return true;
      await page.keyboard.press("Escape");
      return false;
    }, 30_000);
  });
  const pickModel = (p) => until("the scripted model, picked", async () => {
    if (await find(p, "models", "Scripted model").count()) return true;
    await p.keyboard.press("Escape");
    const picker = find(p, "models").first();
    if (await picker.isVisible()) {
      await picker.click();
      const row = find(p, "model", "Scripted model").first();
      await keep(p, "the models to pick from");
      if (await row.isVisible()) await row.click();
    }
    return false;
  }, 60_000, 1000);
  await step(page, "pick the scripted model", () => pickModel(page));
  log("ready");

  // fillQuestion fills in the form of a server's question, which VS Code
  // asks a value at a time: a text in its box, and true or false as one of
  // its choices.
  const fillQuestion = async (p, fields) => {
    for (let i = 0; i < fields.length; i++) {
      const left = [];
      for (const field of fields) if (await find(p, "question-page", field.title).isVisible()) left.push(field);
      const field = left[0];
      if (!field) throw new Error("no page of the form asks for a value that the scenario gives");
      const asks = find(p, "question-page", field.title);
      if (field.type === "boolean") await asks.getByRole("option", { name: field.value ? /: Yes$/ : /: No$/ }).first().click({ timeout: 5_000 });
      else {
        await asks.getByRole("textbox").first().focus();
        await p.keyboard.insertText(String(field.value));
      }
      const next = find(p, "question-next").first();
      if (await next.isVisible()) await next.click({ timeout: 5_000 });
    }
  };

  // What a surface is: the page it draws in, and how a new conversation starts
  // there. "chat" is the chat view at the side of the workbench; "agents" the
  // Agents Window, the full-width sessions window that is taking its place.
  const surfaces = (process.env.VSCODE_SURFACES || "chat,agents").split(",").map((s) => s.trim()).filter(Boolean);

  // send sends message in the conversation that the window shows, and
  // returns how many times it sent it. A message is sent when the
  // conversation shows it as a request. An Enter that lands while the window
  // lays itself out is lost, and the input keeps the message: Enter is
  // pressed again, and the third time the send button is pressed in its
  // place, because a window has been seen to take no Enter at all (the
  // night of 2026-12-14). A new conversation's first message can also reach the
  // model and not be in the conversation that the window then shows; with
  // again, such a message is sent once more, into the conversation shown.
  const send = (p, message, again = false) => step(p, "send a message", async () => {
    const editor = find(p, "chat-input").first();
    const requests = find(p, "request", message);
    for (let sent = 1; ; sent++) {
      await p.keyboard.press("Escape");
      await editor.focus();
      await p.keyboard.press("Control+A");
      await p.keyboard.press("Delete");
      await p.keyboard.insertText(message);
      const before = await requests.count();
      const asked = modelLines();
      let elsewhere = false;
      for (let attempt = 1; !elsewhere; attempt++) {
        if (attempt < 3) await p.keyboard.press("Enter");
        else await find(p, "send").first().click({ timeout: 5_000 });
        try {
          await until(`"${message}" in the conversation`, async () => (await requests.count()) > before, 5_000, 200);
          return sent;
        } catch (error) {
          // Whether the model was asked tells a lost Enter from a message
          // that went into a conversation the window does not show.
          elsewhere = modelLines() > asked;
          if (elsewhere && again && sent === 1) break;
          if (elsewhere || attempt === 3) throw new Error(`${error.message}; the model ${elsewhere ? "was asked, so the message went into a conversation that the window does not show" : "was not asked"}`);
          await editor.focus();
        }
      }
      log(`"${message}" reached the model and is not in the conversation shown: sending it again`);
    }
  });
  // VS Code's agent host asks before every call of the model's, a read too.
  const allowOn = (p) => find(p, "allow").last();

  // The text of every frame below a window, with that of the frames inside
  // each from its own origin: VS Code draws a view in a frame inside its
  // webview's.
  const framesWithText = async (p) => {
    const found = [];
    for (const frame of p.frames()) {
      if (frame === p.mainFrame()) continue;
      const text = await frame.evaluate(() => {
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
      }).catch(() => "");
      if (text) found.push({ frame, text });
    }
    return found;
  };
  const frameTexts = async (p) => (await framesWithText(p)).map((f) => f.text);

  // viewFit measures whether the last view's content is in sight to the side:
  // the width of the view's frame, how much of it the client shows, and how
  // far the view's content reaches (clients/fit). The widths are read until
  // two readings a moment apart agree. The binary judges them (ADR-009).
  const viewFit = async (p, drawn) => {
    const reach = fs.readFileSync("/harness/fit/reach.js", "utf8").replace(/^\/\/.*$/gm, "");
    const sight = (0, eval)(`(${fs.readFileSync("/harness/fit/sight.js", "utf8").replace(/^\/\/.*$/gm, "")})`);
    const frame = drawn[drawn.length - 1].frame;
    // The view's own page is the innermost page that draws text.
    let view = frame;
    const depth = (f) => { let n = 0; for (let at = f; at.parentFrame(); at = at.parentFrame()) n++; return n; };
    const outermost = (f) => { while (f.parentFrame() && f.parentFrame() !== p.mainFrame()) f = f.parentFrame(); return f; };
    for (const each of p.frames()) {
      if (each === p.mainFrame() || outermost(each) !== outermost(frame) || depth(each) <= depth(view)) continue;
      if (await each.evaluate(() => Boolean(document.body && document.body.innerText.trim())).catch(() => false)) view = each;
    }
    const measure = async () => {
      const at = await view.evaluate(`(${reach})()`);
      let shown = at.frame;
      // From the view's page outwards: what each page that holds it shows.
      let past = 0;
      for (let f = view; f.parentFrame(); f = f.parentFrame()) {
        const holder = await f.frameElement();
        shown = Math.min(shown, await holder.evaluate(sight) - past);
        past += await holder.evaluate((el) => el.getBoundingClientRect().left + el.clientLeft + parseFloat(getComputedStyle(el).paddingLeft));
      }
      return JSON.stringify({ frame: at.frame, shown: Math.max(0, Math.round(shown)), reach: at.reach });
    };
    let last;
    return until("the view's widths to stay the same", async () => {
      const now = await measure();
      const same = now === last;
      last = now;
      return same && now;
    }, 10_000, 200);
  };

  // viewImage writes the image of the last view drawn since shownBefore as
  // VS Code drew it: from the line of the tool call above the view down to
  // the view's bottom, with a margin, inside the conversation and nothing
  // else of the window. VS Code lays a view's webview over the conversation
  // rather than inside its turn, so the area is the call's line, found by
  // role and name (the layout's view-call), together with the webview's
  // frame. It returns why it wrote no image, or "" when it wrote one.
  const VIEW_MARGIN = 12;
  const viewImage = async (p, file, shownBefore) => {
    const drawn = (await framesWithText(p)).filter((f) => !shownBefore.has(f.text));
    if (!drawn.length) return "no image: no view drew text";
    let outer = drawn[drawn.length - 1].frame;
    while (outer.parentFrame() && outer.parentFrame() !== p.mainFrame()) outer = outer.parentFrame();
    const webview = await outer.frameElement().catch(() => null);
    if (!webview) return "no image: the view's frame is gone";
    let calls, conversation, turns;
    try {
      calls = find(p, "view-call", config.server);
      conversation = find(p, "conversation").first();
      turns = find(p, "turn");
    } catch (error) {
      return `no image: ${error.message}`;
    }
    // measure finds the call's line closest above the view.
    const measure = async () => {
      const view = await webview.boundingBox();
      // A locator waits for its element; a short wait, since one that is
      // not there now is not coming.
      const room = await conversation.boundingBox({ timeout: 2_000 }).catch(() => null);
      if (!view || !view.height || !room) return null;
      let line, at = -1;
      const all = await calls.all();
      for (let i = 0; i < all.length; i++) {
        const box = await all[i].boundingBox({ timeout: 2_000 }).catch(() => null);
        if (box && box.y <= view.y && (!line || box.y >= line.y)) { line = box; at = i; }
      }
      if (!line) return { view, room };
      // The call's icon, which has no role, is left of its button: the line
      // is the button's nearest ancestor that reaches further left, short of
      // the list item that is the turn.
      line = await all[at].evaluate((button) => {
        const start = button.getBoundingClientRect().left;
        let row = button;
        for (let n = button.parentElement; n && n.getAttribute("role") !== "listitem"; n = n.parentElement) {
          if (n.getBoundingClientRect().left < start - 1) { row = n; break; }
        }
        const r = row.getBoundingClientRect();
        return { x: r.x, y: r.y, width: r.width, height: r.height };
      }).catch(() => line);
      // The turn that holds the call's line.
      let turn;
      for (const each of await turns.all()) {
        const box = await each.boundingBox({ timeout: 2_000 }).catch(() => null);
        if (box && box.y <= line.y && line.y < box.y + box.height) turn = box;
      }
      if (!turn) return { view, room };
      return { view, room, line, turn, call: all[at] };
    };
    const same = (a, b) => JSON.stringify(a && [a.view, a.room, a.line, a.turn]) === JSON.stringify(b && [b.view, b.room, b.line, b.turn]);
    // stable measures until two measures a moment apart agree, so a view
    // that still moves after a scroll is not cut.
    const stable = async () => {
      let last = await measure();
      return until("the view to stay in place", async () => {
        const now = await measure();
        const settled = now && same(now, last);
        last = now;
        return settled && now;
      }, 10_000, 200);
    };
    let at = await stable().catch(() => null);
    if (!at) return "no image: the view has no size, or kept moving";
    if (!at.line) return `no image: no line of a call to ${config.server} in a turn above the view (layout targets view-call and turn)`;
    const areaTop = (a) => Math.min(a.line.y, a.view.y) - VIEW_MARGIN;
    const areaBottom = (a) => a.view.y + a.view.height + VIEW_MARGIN;
    const fits = (a) => areaTop(a) >= a.room.y && areaBottom(a) <= a.room.y + a.room.height;
    // How much of the conversation is out of sight: what its scroller, the
    // ancestor of the call's line that holds the most beyond its height,
    // holds beyond it.
    const unseen = (a) => a.call.evaluate((el) => {
      let most = 0;
      for (let n = el.parentElement; n; n = n.parentElement) {
        if (n.clientHeight > 0) most = Math.max(most, n.scrollHeight - n.clientHeight);
      }
      return most;
    }).catch(() => 0);
    // The page is made taller for the image until the whole conversation
    // fits, and put back after, so the next scenario runs in the window as
    // before. Emulation lays the page out at that size without moving the
    // window. With nothing out of sight, VS Code draws no sticky copy of the
    // request over the conversation's top and no button to scroll down. VS
    // Code gives a view's frame more room in a taller window, so the page
    // grows again, a few times at most, until all of it fits.
    let grown, size;
    try {
      for (let round = 0; round < 6; round++) {
        const rest = Math.max(await unseen(at), areaBottom(at) - areaTop(at) - at.room.height);
        if (rest <= 1) break;
        if (!grown) {
          size = await p.evaluate(() => [innerWidth, innerHeight]);
          grown = await p.context().newCDPSession(p);
        }
        const now = await p.evaluate(() => innerHeight);
        const height = Math.round(Math.min(now + rest + 50, 8000));
        if (height <= now) break;
        await grown.send("Emulation.setDeviceMetricsOverride", { width: size[0], height, deviceScaleFactor: 0, mobile: false });
        at = await stable().catch(() => null);
        if (!at || !at.line) return "no image: the view went out of sight when the page grew";
      }
      if (!fits(at)) {
        // Still out of sight in part: the mouse wheel over the conversation,
        // as a person scrolls, brings the line down to the conversation's
        // top. VS Code's list keeps a scroll position of its own, so
        // scrolling an element into view in the page does not move it. The
        // pointer then leaves the conversation, so that nothing shows only
        // because it is pointed at.
        // Left of the view, so the wheel turns the list and not the view.
        const cx = at.room.x + Math.max(4, (at.view.x - at.room.x) / 2), cy = at.room.y + at.room.height / 2;
        for (let turn = 0; turn < 40 && at && at.line && areaTop(at) < at.room.y; turn++) {
          await p.mouse.move(cx, cy);
          await p.mouse.wheel(0, -100);
          at = await stable().catch(() => null);
        }
        await p.mouse.move(1, 1);
        at = await stable().catch(() => null);
        if (!at || !at.line) return "no image: the view went out of sight when it was scrolled to";
      }
      // From the line of the call, with its icon, down to the view's bottom
      // right, inside the turn and the conversation.
      const { view, room, line, turn } = at;
      const left = Math.max(room.x, turn.x), right = Math.min(room.x + room.width, turn.x + turn.width);
      const x1 = Math.max(left, Math.min(line.x, view.x) - VIEW_MARGIN);
      const y1 = Math.max(room.y, areaTop(at));
      const x2 = Math.min(right, Math.max(line.x + line.width, view.x + view.width) + VIEW_MARGIN);
      const y2 = Math.min(room.y + room.height, areaBottom(at));
      if (x2 <= x1 || y2 <= y1) return "no image: the view is outside the conversation";
      await p.screenshot({ path: file, clip: { x: x1, y: y1, width: x2 - x1, height: y2 - y1 }, scale: "device" });
      // What the image leaves out, said as it is: a part of the view the
      // conversation cuts off, or a part that the client keeps inside a
      // frame that scrolls.
      const notes = [];
      if (y1 > line.y) notes.push("cut: the call's line is above the conversation's top");
      if (y2 < view.y + view.height) notes.push(`cut: the conversation shows ${Math.round(Math.max(0, y2 - view.y))} of the view's ${Math.round(view.height)} px`);
      const [scrolled, shown] = await drawn[drawn.length - 1].frame.evaluate(() => {
        const e = document.scrollingElement || document.documentElement;
        return [e.scrollHeight, innerHeight];
      }).catch(() => [0, 0]);
      if (scrolled > shown + 2) notes.push(`the client shows the view in a frame ${shown} px high that scrolls; the view is ${scrolled} px high`);
      return notes.length ? `written; ${notes.join("; ")}` : "written";
    } finally {
      if (grown) {
        await grown.send("Emulation.clearDeviceMetricsOverride").catch(() => {});
        await until("the page back at its size", async () => (await p.evaluate(() => innerHeight)) === size[1], 10_000, 200).catch(() => {});
        await grown.detach().catch(() => {});
      }
    }
  };

  // uncover brings a button in a view's frame to where a click reaches it. The
  // view's own page scrolls it to its middle. The conversation can still have
  // that part of the view above its top, or under the person's message, which
  // it keeps pinned there. Its list keeps a scroll position of its own, which
  // scrolling an element into view does not move, so the driver turns the
  // mouse wheel over the conversation, as a person does, until the view itself
  // is what lies at the button's middle. Where that does not come, the click
  // says what covers the button.
  const uncover = async (p, frame, button) => {
    await button.evaluate((el) => el.scrollIntoView({ block: "center" }));
    let outermost = frame;
    while (outermost.parentFrame() !== p.mainFrame()) outermost = outermost.parentFrame();
    const holder = await outermost.frameElement();
    // The button's box, once two measures a moment apart agree.
    const settled = async () => {
      let last;
      return until("the button to stay in place", async () => {
        const now = JSON.stringify(await button.boundingBox());
        const same = now === last;
        last = now;
        return same && JSON.parse(now);
      }, 10_000, 100);
    };
    for (let turn = 0; turn < 40; turn++) {
      const box = await settled().catch(() => null);
      if (!box) return;
      const x = box.x + box.width / 2, y = box.y + box.height / 2;
      if (await holder.evaluate((el, [x, y]) => document.elementFromPoint(x, y) === el, [x, y])) return;
      const room = await find(p, "conversation").first().boundingBox({ timeout: 2_000 }).catch(() => null);
      const view = await holder.boundingBox();
      if (!room || !view) return;
      // Left of the view, so the wheel turns the list and not the view.
      await p.mouse.move(room.x + Math.max(4, (view.x - room.x) / 2), room.y + room.height / 2);
      await p.mouse.wheel(0, y < room.y + room.height / 2 ? -100 : 100);
    }
  };

  // press presses a button inside a view as a person would, with a real click
  // at the button: the button or link whose accessible name is exactly
  // button (ADR-007), in a frame that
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
          const buttons = frame.getByRole("button", { name: exactly }).or(frame.getByRole("link", { name: exactly })).filter({ visible: true });
          if (await buttons.count().catch(() => 0)) candidates.push({ frame, button: buttons.last(), fresh: !framesBefore.has(frame) });
        }
        return candidates.filter((c) => c.fresh).pop() || candidates.pop();
      }, 30_000);
    } catch {
      throw new Error(`no button "${button}"${viewText ? ` in a view showing "${viewText}"` : ""}`);
    }
    await uncover(p, found.frame, found.button);
    await found.button.click({ timeout: 30_000 });
  };

  // pressPicture keeps a picture of the client's window once a press has
  // had its effect: <stem>.png, the whole window at device pixels, and
  // <stem>.json, the press's button and what happened. The press has had its
  // effect when the window stops changing: five screenshots in a row, three
  // tenths of a second apart, are the same. When the press opened a window of
  // its own, the picture is of that window. A picture that cannot be taken
  // costs the picture, never the run.
  const pressPicture = async (p, windowsBefore, pressed, stem, step) => {
    let said;
    try {
      const opened = browser.contexts().flatMap((c) => c.pages()).filter((w) => !windowsBefore.has(w));
      const shown = opened.length ? opened[opened.length - 1] : p;
      said = await settledPicture((options) => shown.screenshot(options), `${stem}.png`);
      if (opened.length && said.startsWith("written")) said += "; of the window that the press opened";
    } catch (error) {
      said = `no picture: ${error.message.split("\n")[0]}`;
    }
    fs.writeFileSync(`${stem}.json`, `${JSON.stringify({ step: step + 1, button: pressed.button, picture: pressed.picture, said })}\n`);
    log(`picture ${pressed.picture}: ${said}`);
  };
  // settledPicture takes screenshots until five in a row are the same, and
  // writes the last to file; after 15 s it writes the last one and says the
  // window was still changing.
  const settledPicture = async (shoot, file) => {
    const deadline = Date.now() + 15_000;
    const shots = [];
    while (Date.now() < deadline) {
      shots.push(await shoot({ scale: "device" }));
      if (shots.length > 5) shots.shift();
      if (shots.length === 5 && shots.every((shot) => shot.equals(shots[0]))) {
        fs.writeFileSync(file, shots[4]);
        return "written";
      }
      await new Promise((r) => setTimeout(r, 300));
    }
    if (!shots.length) return "no picture: no screenshot could be taken";
    fs.writeFileSync(file, shots[shots.length - 1]);
    return "written; the window was still changing after 15 s";
  };

  // untilShown waits until the views drawn since shownBefore show each text.
  const untilShown = async (p, texts, shownBefore) => {
    if (!texts || texts.length === 0) return;
    await until(`the views to show ${texts.join(", ")}`, async () => {
      const drawn = (await frameTexts(p)).filter((t) => !shownBefore.has(t)).join("\n");
      return texts.every((text) => drawn.includes(text));
    }, 30_000).catch(() => { /* the record says what was missing */ });
  };

  const modelLines = () => modelCount("-requests");

  // warmUp has the conversation answer a message without a script first.
  // VS Code 1.149 starts a server for each conversation and draws a view
  // only if it read the view's page while listing that server's tools, before
  // the model's call (measured 2026-12-06, in bb and mm-mcp): a scripted model
  // answers at once and can win that race, which a real model, thinking for
  // seconds, does not. The first chat after VS Code starts never draws one.
  // quiet waits until the server's traffic pauses for two seconds: a
  // conversation's server has listed its tools and read the page, or a view
  // has made its own calls.
  const quiet = async (what) => {
    try {
      await waitFor(["-quiet", "2s", "-timeout", "30s"]);
    } catch {
      throw new Error(`the server's traffic did not pause after ${what}`);
    }
  };

  // VS Code can also answer a conversation's first message with an error of
  // its own and never ask the model ("Client tools require a session
  // configuration refresh", the night of 2026-12-16). A warm-up measures
  // nothing, so when the model is not asked within a minute and restart is
  // given, the warm-up is made again in a new conversation, three in all.
  const warmUp = async (surface, p, restart, words = "Hello") => {
    for (let attempt = 1; ; attempt++) {
      const before = modelLines();
      const sent = await send(p, words, true);
      try {
        await until(`the warm-up answer in ${surface}`, () => modelLines() >= before + sent, 60_000);
        break;
      } catch (error) {
        if (!restart || attempt === 3) throw error;
        await evidence(p, "/out/warm-up-", `${surface} did not ask the model`);
        log(`${surface}: VS Code did not ask the model for the warm-up; a new conversation`);
        await restart();
      }
    }
    await quiet(`the warm-up in ${surface}`);
  };

  // How many of the server's tools the model's newest request held, offered
  // or named as held back: the binary reads the model's log (ADR-009).
  const serverTools = () => Number(execFileSync(CT, ["wait", "-log", "/out/model.jsonl", "-server-tools", config.server], { encoding: "utf8" }).trim());
  // warmConversation starts a conversation with start and warms it up, until
  // the warm-up's request gives the model the server's tools. VS Code starts
  // the server some time after its first conversations, and until then it
  // gives the model none of the server's tools, so a scenario run then would
  // measure the tool as not offered. When the warm-up's request holds none,
  // it waits until the server has answered a tools/list, and starts another
  // conversation, three in all. A server that has given the model no tool
  // in the whole run, as one whose tools are all for its views, is asked
  // this way once and not again.
  let toolsSeen = false, toolsNever = false;
  // The warm-up says the title that the scenario gives its conversation: VS
  // Code names a conversation after its first message.
  const warmConversation = async (surface, p, start, title) => {
    for (let conversation = 1; ; conversation++) {
      await start();
      await warmUp(surface, p, start, title);
      if (toolsNever) return;
      if (serverTools() > 0) {
        toolsSeen = true;
        return;
      }
      if (conversation === 3) {
        log(`${surface}: the model was given none of the server's tools in three conversations`);
        toolsNever = !toolsSeen;
        return;
      }
      log(`${surface}: the warm-up gave the model none of the server's tools; another conversation once the server has listed them`);
      await waitFor(["-method", "tools/list", "-timeout", "15s"]).catch(() => {});
    }
  };

  // runSurface runs every scenario in a conversation of its own on page p,
  // each after a warm-up message, and after a warm-up conversation.
  const runSurface = async (surface, p, newConversation) => {
    await warmUp(surface, p, newConversation);

    for (const scenario of config.scenarios) {
      const shownBefore = new Set(await frameTexts(p));
      const framesBefore = new Set(p.frames());
      const start = new Date().toISOString();
      let status = "answered", note = "";
      // since is when the last say or press was made: a view's call awaited
      // after it must come later.
      let since = start;
      try {
        await warmConversation(surface, p, newConversation, scenario.conversation_title);
        for (const scripted of scenario.steps) {
          if (scripted.say) {
            const done = doneCount();
            since = new Date().toISOString();
            await send(p, scripted.say);
            const allow = allowOn(p);
            const question = scripted.call?.question;
            if (question) {
              const place = scenario.steps.indexOf(scripted);
              await followQuestion({
                file: `/out/${scenario.name}-${surface}.question-${place + 1}.json`, step: place + 1, time: since, question,
                ended: () => doneCount() > done,
                meanwhile: async () => { if (await allow.isVisible().catch(() => false)) await allow.click(); },
                choices: Object.fromEntries(["accept", "decline", "cancel"].map((answer) => [answer, find(p, `question-${answer}`).first()])),
                fill: (fields) => fillQuestion(p, fields),
                // Before it opens an address, VS Code asks what it asks for
                // any link.
                after: { accept: [find(p, "link-open").first()] },
                picture: () => p.screenshot({ path: `/out/${scenario.name}-${surface}.question-${place + 1}.png`, scale: "css" }),
              });
            }
            await until(`the answer to ${scripted.say}`, async () => {
              if (await allow.isVisible().catch(() => false)) {
                await keep(p, "a call to allow");
                await allow.click();
              }
              return doneCount() > done;
            }, 90_000);
          } else if (scripted.prompt) {
            // Neither the chat view nor the Agents Window has a way to run a
            // server's prompt.
            const place = scenario.steps.indexOf(scripted) + 1;
            fs.writeFileSync(`/out/${scenario.name}-${surface}.prompt-${place}.json`, `${JSON.stringify({ step: place, time: new Date().toISOString(), ran: false })}\n`);
          } else if (scripted.attach) {
            // Neither offers a person a server's resources.
            const place = scenario.steps.indexOf(scripted) + 1;
            fs.writeFileSync(`/out/${scenario.name}-${surface}.attach-${place}.json`, `${JSON.stringify({ step: place, time: new Date().toISOString(), ran: false })}\n`);
          } else if (scripted.press) {
            since = new Date().toISOString();
            const windowsBefore = new Set(browser.contexts().flatMap((c) => c.pages()));
            const openedBefore = openedCount();
            try {
              await press(p, scripted.press, framesBefore);
            } catch (error) {
              status = "failed";
              throw error;
            }
            const place = scenario.steps.indexOf(scripted);
            const picture = scripted.press.picture && (() =>
              pressPicture(p, windowsBefore, scripted.press, `/out/${scenario.name}-${surface}.picture-${scripted.press.picture}`, place));
            if (scripted.press.link) {
              const seen = await followLink({
                file: `/out/${scenario.name}-${surface}.link-${place + 1}.json`, step: place + 1, time: since, before: openedBefore,
                choice: scripted.press.link, dialog: find(p, "link-question").first(),
                choices: { open: find(p, "link-open").first(), cancel: find(p, "link-cancel").first() }, picture,
              });
              log(`link ${scripted.press.button}: ${JSON.stringify(seen)}`);
            } else if (picture) {
              await picture();
            }
          } else if (scripted.await_view_call) {
            const awaited = scripted.await_view_call;
            await waitFor(["-view-call", awaited.tool, "-argument", awaited.argument ?? "", "-since", since, "-timeout", "90s"]);
          }
        }
        await untilShown(p, scenario.expect_view_text, shownBefore);
        // The view's own calls belong to this scenario: it ends once the
        // server's traffic pauses.
        await quiet(scenario.name);
      } catch (error) {
        if (error instanceof LayoutDrift) throw error; // stops the run, naming the step
        // A scenario that fails is a measurement: the account says so, and
        // the verdict compares it with what is expected (ADR-005, ADR-009).
        if (status === "answered") status = "timeout";
        note = error.message.slice(0, 300);
      }
      await p.screenshot({ path: `/out/${scenario.name}-${surface}.png`, scale: "css" }).catch(() => {});
      // What the views drew in this scenario: frames whose text is new.
      const drawn = (await frameTexts(p)).filter((t) => !shownBefore.has(t));
      fs.writeFileSync(`/out/${scenario.name}-${surface}.view.txt`, drawn.join("\n----\n"));
      account("add", "-name", scenario.name, "-surface", surface, "-start", start, "-status", status, "-note", note);
      log(surface, scenario.name, status, note);
      // Whether the last view fits the width in sight, before its image
      // makes the page taller.
      const fresh = (await framesWithText(p)).filter((f) => !shownBefore.has(f.text));
      if (fresh.length) {
        const fit = await viewFit(p, fresh).catch((error) => JSON.stringify({ why: error.message.split("\n")[0] }));
        fs.writeFileSync(`/out/${scenario.name}-${surface}.view-fit.json`, `${fit}\n`);
        log(surface, scenario.name, "view fit:", fit);
      }
      // The image of the last view, once the scenario has ended, so nothing
      // that taking it sets off counts in the record. It is for people: a
      // client that moved what frames it costs the image, never the run.
      const imaged = await viewImage(p, `/out/${scenario.name}-${surface}.view.png`, shownBefore).catch((error) => `no image: ${error.message}`);
      // What the image holds or why there is none, for the report.
      fs.writeFileSync(`/out/${scenario.name}-${surface}.view-image.txt`, `${imaged}\n`);
      log(surface, scenario.name, "view image:", imaged);
    }
  };

  // startAnew starts a new conversation with press, and returns once the
  // last one has left the window: its list, which was showing, is gone, and
  // with it every request. That no request shows says nothing by itself: it
  // is as true of a window that has not changed yet when the requests are
  // scrolled out of sight.
  const startAnew = async (p, press) => {
    const last = find(p, "conversation").first();
    await last.waitFor({ timeout: 30_000 });
    await press();
    await until("the last conversation to leave the window", async () => !(await last.isVisible()) && (await find(p, "request").count()) === 0, 30_000, 100);
  };

  if (surfaces.includes("chat")) {
    await runSurface("chat", page, () => step(page, "start a new chat", async () => {
      await startAnew(page, () => find(page, "new-chat").first().click());
    }));
  }

  // A calibrate run goes on past a step not found, but without the Agents
  // Window there is nothing of it to walk.
  const agents = surfaces.includes("agents") && await step(page, "open the Agents Window", async () => {
    await runCommand("Chat: Open Agents Window");
    const window = await until("the Agents Window", () => browser.contexts().flatMap((c) => c.pages()).find((p) => p.url().includes("/sessions/")), 60_000);
    await find(window, "chat-input").first().waitFor({ timeout: 60_000 });
    return window;
  });
  if (agents) {
    await step(agents, "pick the scripted model in the Agents Window", () => pickModel(agents));
    // Whether the Agents Window has opened its side panel (Changes and Files)
    // when it is ready depends on timing, and the panel takes a view's room.
    // Each conversation starts with it closed, so what is measured does not
    // depend on that race. Opening it instead brings an editor into the side
    // pane as well, which moves the input as a message is sent.
    const hideSidePanel = () => step(agents, "close the side panel", async () => {
      const toggle = find(agents, "side-panel").first();
      await toggle.waitFor({ timeout: 30_000 });
      if ((await toggle.getAttribute("aria-pressed")) !== "true") return;
      await toggle.click();
      await until("the Agents Window's side panel to close", async () => (await toggle.getAttribute("aria-pressed")) === "false", 10_000, 200);
    });
    await hideSidePanel();
    await agents.screenshot({ path: "/out/agents-ready.png", scale: "css" }).catch(() => {});
    await runSurface("agents", agents, async () => {
      await step(agents, "start a new session", async () => {
        await agents.keyboard.press("Escape");
        await startAnew(agents, () => find(agents, "new-session").first().click());
        await find(agents, "chat-input").first().waitFor({ timeout: 30_000 });
      });
      await hideSidePanel();
    });
  }
} catch (error) {
  failed = true;
  log("FAILED", error.message);
  if (page) await page.screenshot({ path: "/out/failure.png", scale: "css" }).catch(() => {});
} finally {
  if (browser) await browser.close().catch(() => {});
  try { process.kill(-code.pid, "SIGTERM"); } catch { /* gone */ }
  process.exit(failed ? 1 : 0);
}
