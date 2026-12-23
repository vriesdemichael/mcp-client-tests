// Drives Goose's desktop app for the client tests: writes Goose's config with
// the scripted model as a custom provider and the server under test as its
// extension, starts the app with a debugging port, and runs each scenario in
// a chat of its own. It decides nothing: it writes /out/driver.json, the
// account of what ran when, the text each scenario's views drew and an image
// of its last view, and the harness reads the logs.
import { execFile, execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { chromium } from "playwright-core";
import { followQuestion } from "../ask/question.mjs";
import { followLink, openedCount } from "../open/link.mjs";

const CT = "/usr/local/bin/clienttests";
const config = JSON.parse(fs.readFileSync("/opt/clienttests/clienttests.json", "utf8"));
const PORT = 9444;
const SURFACE = "chat";
// The home that clienttests made new for this run: Goose keeps its config,
// its sessions and its window's profile there.
const HOME = process.env.HOME;
// The app, where clienttests fetch unpacked its .deb, and the version fetched.
const GOOSE = path.join(process.env.CLIENTTESTS_CLIENT_DIR, "usr/lib/goose/Goose");
const version = process.env.CLIENTTESTS_CLIENT_VERSION;
const account = (...args) => execFileSync(CT, ["account", ...args]);
const log = (...a) => console.error(new Date().toISOString().slice(11, 19), ...a);
// How many turns the model ended (Done, or no tool offered): the binary
// reads its log (ADR-009).
const doneCount = () => Number(execFileSync(CT, ["wait", "-log", "/out/model.jsonl", "-done", "0", "-timeout", "0s"], { encoding: "utf8" }).trim());
// waitFor runs `clienttests wait` with args and fails with what it said. It
// does not block the driver while the binary waits: Playwright holds each new
// frame of the window until the driver answers for it, so a view that opens
// during a blocking wait would not run until the wait ends.
const waitFor = (args, signal) => new Promise((resolve, reject) => {
  execFile(CT, ["wait", ...args], { signal }, (error, _stdout, stderr) => {
    if (error) reject(new Error(String(stderr || error.message).trim().replace(/^clienttests: /, "")));
    else resolve();
  });
});

// What the driver finds in Goose's own window is in this release's layout
// file, by ARIA role and accessible name; a release without one tries the
// newest, and a calibrate run makes it one.
const HERE = "/harness/goose";
const layoutFile = (() => {
  const exact = path.join(HERE, `layout-${version}.json`);
  if (fs.existsSync(exact)) return exact;
  const newest = fs.readdirSync(HERE).filter((f) => /^layout-.+\.json$/.test(f))
    .sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).pop();
  log(`no layout for ${version}: trying ${newest}; run with DRIVE=calibrate to make one`);
  return path.join(HERE, newest);
})();
const targets = JSON.parse(fs.readFileSync(layoutFile, "utf8")).targets;
// find is the layout's target key on p: a name starting with ~ is a regular
// expression.
const find = (p, key) => {
  const target = targets[key];
  if (!target) throw new Error(`${path.basename(layoutFile)} has no target ${key}`);
  return target.name.startsWith("~")
    ? p.getByRole(target.role, { name: new RegExp(target.name.slice(1)) })
    : p.getByRole(target.role, { name: target.name, exact: true });
};

// A step finds and presses something in Goose's own window. One that does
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
    throw new LayoutDrift(`layout drift at: ${name}: ${error.message.split("\n")[0]}`);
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
  throw new Error(`timed out waiting for ${what}${last ? `: ${last.message.split("\n")[0]}` : ""}`);
}

account("init", "-client", "goose", "-version", version, "-mode", "custom provider on Chat Completions, no key, scripted model");

// Goose's config, as its documentation gives it: a custom provider that
// speaks OpenAI's Chat Completions and needs no key, made the active one,
// and the server under test as the only extension the file names. Goose adds
// its own bundled extensions to the file when it starts, as on any machine.
// The server is `clienttests serve` for a stdio server, or the harness's
// proxy for an HTTP one, as /opt/clienttests/server.json says.
const gooseConfig = path.join(HOME, ".config", "goose");
fs.mkdirSync(path.join(gooseConfig, "custom_providers"), { recursive: true });
fs.writeFileSync(path.join(gooseConfig, "custom_providers", "scripted.json"), `${JSON.stringify({
  name: "scripted",
  engine: "openai",
  display_name: "Scripted model",
  description: "The scripted model of the client tests",
  base_url: "http://127.0.0.1:18080/v1/chat/completions",
  models: [{ name: "scripted-model", context_limit: 128000 }],
  supports_streaming: true,
  requires_auth: false,
}, null, 2)}\n`);
const served = fs.existsSync("/opt/clienttests/server.json")
  ? JSON.parse(fs.readFileSync("/opt/clienttests/server.json", "utf8")) : { type: "stdio" };
// YAML takes a JSON value as it is, so each value is written as JSON.
const extension = served.type === "http"
  ? { type: "streamable_http", name: config.server, enabled: true, uri: served.url, headers: {}, env_keys: [], envs: {}, timeout: 300 }
  : { type: "stdio", name: config.server, enabled: true, cmd: CT, args: ["serve"], env_keys: [], envs: {}, timeout: 300 };
fs.writeFileSync(path.join(gooseConfig, "config.yaml"), [
  "active_provider: scripted",
  "providers:",
  `  scripted: ${JSON.stringify({ enabled: true, model: "scripted-model", configured: true })}`,
  // The model's calls run without a question, as Goose's default has it.
  "GOOSE_MODE: auto",
  "GOOSE_TELEMETRY_ENABLED: false",
  "extensions:",
  `  ${JSON.stringify(config.server)}: ${JSON.stringify(extension)}`,
  "",
].join("\n"));

const appLog = fs.openSync("/out/app.log", "w");
// Two device pixels to a CSS pixel, on a screen twice the size
// (entrypoint.sh), so the window keeps its size in CSS pixels and a view's
// image is sharp. The screenshots of the whole window stay at CSS pixels.
// Goose keeps its secrets in a file and not in a keyring, of which the
// container has none to unlock, and does not ask the model to name a chat.
const app = spawn(GOOSE, ["--no-sandbox", "--password-store=basic", `--remote-debugging-port=${PORT}`, "--force-device-scale-factor=2"], {
  env: { ...process.env, GOOSE_DISABLE_KEYRING: "1" },
  stdio: ["ignore", appLog, appLog], detached: true,
});

let browser, page, failed = false;
try {
  await until("Goose's debugging port", async () => (await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok, 120_000);
  browser = await chromium.connectOverCDP(`http://127.0.0.1:${PORT}`);
  const windows = () => browser.contexts().flatMap((c) => c.pages());
  page = await until("Goose's window", () => windows().find((p) => p.url().startsWith("file:") && p.url().includes("main_window")), 120_000);
  // Goose has started when its window shows the composer: a new profile
  // with a provider in its config asks nothing first.
  await step(page, "the composer shows", () => find(page, "composer").filter({ visible: true }).first().waitFor({ timeout: 120_000 }));
  await page.screenshot({ path: "/out/00-home.png", scale: "css" }).catch(() => {});
  log("ready");

  // The frames of the views that draw text, apart from the window's own:
  // Goose draws a view in a frame of its own address inside a frame that its
  // backend serves, both below the window.
  const framesWithText = async (p) => {
    const found = [];
    for (const frame of p.frames()) {
      if (frame === p.mainFrame()) continue;
      const text = await frame.evaluate(() => (document.body ? document.body.innerText.trim() : "")).catch(() => "");
      if (text) found.push({ frame, text });
    }
    return found;
  };
  // The views drawn since framesBefore, by their frames: a chat that was
  // left keeps its views' frames, out of sight.
  const drawnSince = async (p, framesBefore) => (await framesWithText(p)).filter((f) => !framesBefore.has(f.frame));

  // send types message into the composer and sends it. It is sent when the
  // conversation shows one more message of the person's. Goose names a
  // message's button by the message's start alone, so the driver counts the
  // messages and does not look for this one.
  const send = (p, message) => step(p, "send a message", async () => {
    const composer = find(p, "composer").filter({ visible: true }).first();
    const sent = find(p, "message").filter({ visible: true });
    const before = await sent.count();
    await composer.click({ timeout: 10_000 });
    // What a view put in the box is not the person's.
    await p.keyboard.press("Control+A");
    await p.keyboard.press("Delete");
    await p.keyboard.insertText(message);
    await p.keyboard.press("Enter");
    await until(`"${message}" in the conversation`, async () => (await sent.count()) > before, 30_000, 100);
  });

  // ownWords is what Goose wrote after the person's last message in a turn
  // that it ended without the model, or "". Goose writes an error as it writes
  // an answer, so what tells them apart is that it stopped working and the
  // model ended no turn since done.
  const ownWords = async (p, done) => {
    const last = find(p, "message").filter({ visible: true }).last();
    if (await find(p, "stop").filter({ visible: true }).count() || !(await last.count())) return "";
    const texts = await p.getByRole("paragraph").filter({ visible: true }).evaluateAll((all, after) =>
      all.filter((el) => after.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING).map((el) => el.innerText.trim()), await last.elementHandle());
    return doneCount() > done ? "" : texts.filter(Boolean).join(" ").replace(/\s+/g, " ").slice(0, 300);
  };
  // answered waits until the model has ended a turn since done, and returns
  // "", or what Goose wrote when it ended the turn itself: the same words in
  // two looks, so that a turn that is about to go on is not taken for one.
  const answered = async (p, done, what) => {
    const waiting = new AbortController();
    const model = waitFor(["-log", "/out/model.jsonl", "-done", String(done + 1), "-timeout", "90s"], waiting.signal)
      .then(() => "", () => { throw new Error(`timed out waiting for the answer to ${what}`); });
    let last = "";
    const goose = until("Goose's own words", async () => {
      const now = await ownWords(p, done);
      const same = now && now === last;
      last = now;
      return waiting.signal.aborted || (same && now);
    }, 95_000).catch(() => new Promise(() => {}));
    try {
      return await Promise.race([model, goose]);
    } finally {
      waiting.abort();
    }
  };

  // quiet waits until the server's traffic pauses for two seconds: a view
  // has made its own calls.
  const quiet = async (what) => {
    try {
      await waitFor(["-quiet", "2s", "-timeout", "30s"]);
    } catch {
      throw new Error(`the server's traffic did not pause after ${what}`);
    }
  };

  // press presses a button inside a view as a person would, with a real click
  // at the button: the button or link whose accessible name is exactly
  // button (ADR-007), in a frame that shows viewText when given, a frame
  // drawn since framesBefore first. It fails naming the button when no view
  // has it.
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
          if (await buttons.count().catch(() => 0)) candidates.push({ button: buttons.last(), fresh: !framesBefore.has(frame) });
        }
        return candidates.filter((c) => c.fresh).pop() || candidates.pop();
      }, 30_000);
    } catch {
      throw new Error(`no button "${button}"${viewText ? ` in a view showing "${viewText}"` : ""}`);
    }
    await found.button.click({ timeout: 30_000 });
  };

  // pressPicture keeps a picture of the app's window once a press has had
  // its effect: <stem>.png, the whole window at device pixels, and
  // <stem>.json, the press's button and what happened. The press has had its
  // effect when the window stops changing: five screenshots in a row, three
  // tenths of a second apart, are the same. When the press opened a window of
  // its own, the picture is of that window. A picture that cannot be taken
  // costs the picture, never the run.
  const pressPicture = async (p, windowsBefore, pressed, stem, at) => {
    let said;
    try {
      const opened = windows().filter((w) => !windowsBefore.has(w));
      const shown = opened.length ? opened[opened.length - 1] : p;
      said = await settledPicture((options) => shown.screenshot(options), `${stem}.png`);
      if (opened.length && said.startsWith("written")) said += "; of the window that the press opened";
    } catch (error) {
      said = `no picture: ${error.message.split("\n")[0]}`;
    }
    fs.writeFileSync(`${stem}.json`, `${JSON.stringify({ step: at + 1, button: pressed.button, picture: pressed.picture, said })}\n`);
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

  // viewImage writes the image of the last view drawn since framesBefore as
  // Goose drew it: from the line of the tool call above the view down to the
  // view's bottom, with a margin, inside the part of the conversation in
  // sight and above the composer's card. The line is found by role and name
  // (the layout's view-call), the view by its frame, and the conversation as
  // the nearest ancestor of the line that scrolls. It returns what it wrote,
  // or why it wrote no image.
  const VIEW_MARGIN = 12;
  const viewImage = async (p, file, framesBefore) => {
    const drawn = await drawnSince(p, framesBefore);
    if (!drawn.length) return "no image: no view drew text";
    let outer = drawn[drawn.length - 1].frame;
    while (outer.parentFrame() && outer.parentFrame() !== p.mainFrame()) outer = outer.parentFrame();
    const holder = await outer.frameElement().catch(() => null);
    if (!holder) return "no image: the view's frame is gone";
    let calls, composer;
    try {
      calls = find(p, "view-call").filter({ visible: true });
      composer = find(p, "composer").filter({ visible: true });
    } catch (error) {
      return `no image: ${error.message}`;
    }
    const measure = async () => {
      const view = await holder.boundingBox();
      if (!view || !view.height) return null;
      let line, call;
      for (const each of await calls.all()) {
        const box = await each.boundingBox({ timeout: 2_000 }).catch(() => null);
        if (box && box.y <= view.y && (!line || box.y >= line.y)) { line = box; call = each; }
      }
      if (!line) return { view };
      // The part of the conversation in sight, and how much of it is not.
      const room = await call.evaluate((el) => {
        for (let n = el.parentElement; n; n = n.parentElement) {
          if (/(auto|scroll)/.test(getComputedStyle(n).overflowY) && n.clientHeight > 0) {
            const r = n.getBoundingClientRect();
            return { x: r.x, y: r.y, width: r.width, height: r.height, unseen: n.scrollHeight - n.clientHeight };
          }
        }
        return null;
      }).catch(() => null);
      if (!room) return { view };
      // The composer's card: the highest ancestor of the text box that is no
      // taller than a card.
      const cover = await composer.first().evaluate((el) => {
        const box = el.getBoundingClientRect();
        if (!box.height) return null;
        let top = box.top;
        for (let n = el.parentElement; n; n = n.parentElement) {
          const r = n.getBoundingClientRect();
          if (r.height > 300) break;
          if (r.top <= box.top && r.bottom >= box.bottom) top = Math.min(top, r.top);
        }
        return top;
      }).catch(() => null);
      const bottom = cover === null ? room.y + room.height : Math.min(room.y + room.height, cover - VIEW_MARGIN);
      return { view, line, room, bottom, call };
    };
    const same = (a, b) => JSON.stringify(a && [a.view, a.line, a.room, a.bottom]) === JSON.stringify(b && [b.view, b.line, b.room, b.bottom]);
    // stable measures until two measures a moment apart agree, so a view
    // that still moves after a scroll is not cut.
    const stable = async () => {
      let last = await measure();
      return until("the view to stay in place", async () => {
        const now = await measure();
        const settled = now && same(now, last);
        last = now;
        return settled && now;
      }, 10_000, 200).catch(() => null);
    };
    let at = await stable();
    if (!at) return "no image: the view has no size, or kept moving";
    if (!at.line) return "no image: no line of a tool call above the view (layout target view-call)";
    if (!at.room) return "no image: nothing around the call's line scrolls, so the conversation was not found";
    const areaTop = (a) => Math.min(a.line.y, a.view.y) - VIEW_MARGIN;
    const areaBottom = (a) => a.view.y + a.view.height + VIEW_MARGIN;
    const fits = (a) => areaTop(a) >= a.room.y && areaBottom(a) <= a.bottom;
    // The page is laid out taller for the image when the line and the view
    // do not fit, without moving the window, and put back after, so the next
    // scenario runs in the window as before.
    let grown, size;
    try {
      const need = Math.max(at.room.unseen, areaBottom(at) - areaTop(at) - (at.bottom - at.room.y));
      if (need > 1) {
        size = await p.evaluate(() => [innerWidth, innerHeight]);
        grown = await p.context().newCDPSession(p);
        await grown.send("Emulation.setDeviceMetricsOverride", { width: size[0], height: Math.round(Math.min(size[1] + need + 100, 8000)), deviceScaleFactor: 0, mobile: false });
        at = await stable();
        if (!at || !at.line || !at.room) return "no image: the view went out of sight when the page grew";
      }
      if (!fits(at)) {
        await at.call.evaluate((el) => el.scrollIntoView({ block: "start" }));
        at = await stable();
        if (!at || !at.line || !at.room) return "no image: the view went out of sight when it was scrolled to";
      }
      const { view, line, room } = at;
      const x1 = Math.max(room.x, Math.min(line.x, view.x) - VIEW_MARGIN);
      const y1 = Math.max(room.y, areaTop(at));
      const x2 = Math.min(room.x + room.width, Math.max(line.x + line.width, view.x + view.width) + VIEW_MARGIN);
      const y2 = Math.min(at.bottom, areaBottom(at));
      if (x2 <= x1 || y2 <= y1) return "no image: the view is outside the conversation";
      await p.screenshot({ path: file, clip: { x: x1, y: y1, width: x2 - x1, height: y2 - y1 }, scale: "device" });
      // What the image leaves out, said as it is.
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

  let first = true;
  for (const scenario of config.scenarios) {
    const framesBefore = new Set(page.frames());
    const start = new Date().toISOString();
    let status = "answered", note = "";
    // since is when the last say or press was made: a view's call awaited
    // after it must come later.
    let since = start;
    try {
      if (!first) {
        await step(page, "start a new chat", async () => {
          await find(page, "new-chat").first().click({ timeout: 10_000 });
          // The new chat is there when the last chat's messages have left
          // the window and a composer shows. Goose starts a chat's session,
          // and the server for it, with the chat's first message.
          await until("the last chat to leave the window and a composer to show", async () =>
            (await find(page, "message").filter({ visible: true }).count()) === 0
            && (await find(page, "composer").filter({ visible: true }).count()) > 0, 60_000, 100);
        });
      }
      first = false;
      for (const scripted of scenario.steps) {
        if (scripted.say) {
          const done = doneCount();
          since = new Date().toISOString();
          await send(page, scripted.say);
          const question = scripted.call?.question;
          if (question) {
            const place = scenario.steps.indexOf(scripted);
            await followQuestion({
              file: `/out/${scenario.name}-${SURFACE}.question-${place + 1}.json`, step: place + 1, time: since, question,
              ended: () => doneCount() > done,
              // Goose's form has no button that declines or cancels.
              choices: { accept: find(page, "question-accept").filter({ visible: true }).last() },
              // Goose names a value by its property, and marks one that must be given.
              fill: async (fields) => {
                for (const field of fields) {
                  const named = new RegExp(`^${field.name}\\*?$`);
                  if (field.type === "boolean") await page.getByRole("checkbox", { name: named }).last().setChecked(field.value);
                  else await page.getByRole("textbox", { name: named }).last().fill(String(field.value));
                }
              },
              picture: () => page.screenshot({ path: `/out/${scenario.name}-${SURFACE}.question-${place + 1}.png`, scale: "css" }),
            });
          }
          const said = await answered(page, done, scripted.say);
          if (said) {
            status = "failed";
            throw new Error(`Goose ended the turn without the model and said: ${said}`);
          }
        } else if (scripted.prompt) {
          // Goose runs a server's prompt by its /prompt command, and takes the
          // arguments by name.
          const { name, arguments: given = {} } = scripted.prompt;
          const typed = [`/prompt ${name}`, ...Object.entries(given).map(([key, value]) => `${key}=${value}`)].join(" ");
          const place = scenario.steps.indexOf(scripted) + 1;
          const done = doneCount();
          since = new Date().toISOString();
          const seen = { step: place, time: since, ran: true, typed };
          const file = `/out/${scenario.name}-${SURFACE}.prompt-${place}.json`;
          fs.writeFileSync(file, `${JSON.stringify(seen)}\n`);
          await send(page, typed);
          const said = await answered(page, done, typed);
          if (said) {
            fs.writeFileSync(file, `${JSON.stringify({ ...seen, said })}\n`);
            status = "failed";
            throw new Error(`Goose ended the turn without the model and said: ${said}`);
          }
        } else if (scripted.attach) {
          // Goose offers a person no resources of a server's.
          const place = scenario.steps.indexOf(scripted) + 1;
          fs.writeFileSync(`/out/${scenario.name}-${SURFACE}.attach-${place}.json`, `${JSON.stringify({ step: place, time: new Date().toISOString(), ran: false })}\n`);
        } else if (scripted.press) {
          since = new Date().toISOString();
          const windowsBefore = new Set(windows());
          const openedBefore = openedCount();
          try {
            await press(page, scripted.press, framesBefore);
          } catch (error) {
            status = "failed";
            throw error;
          }
          const place = scenario.steps.indexOf(scripted);
          const picture = scripted.press.picture && (() =>
            pressPicture(page, windowsBefore, scripted.press, `/out/${scenario.name}-${SURFACE}.picture-${scripted.press.picture}`, place));
          if (scripted.press.link) {
            // Goose does not ask before it opens a link.
            const seen = await followLink({
              file: `/out/${scenario.name}-${SURFACE}.link-${place + 1}.json`, step: place + 1, time: since,
              before: openedBefore, choice: scripted.press.link, picture,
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
      const expected = scenario.expect_view_text || [];
      if (expected.length) {
        await until(`the views to show ${expected.join(", ")}`, async () => {
          const drawn = (await drawnSince(page, framesBefore)).map((f) => f.text).join("\n");
          return expected.every((text) => drawn.includes(text));
        }, 30_000).catch(() => { /* the record says what was missing */ });
      }
      // The view's own calls belong to this scenario: it ends once the
      // server's traffic pauses.
      await quiet(scenario.name);
    } catch (error) {
      if (error instanceof LayoutDrift) throw error; // stops the run, naming the step
      // A scenario that fails is a measurement: the account says so, and
      // the verdict compares it with what is expected (ADR-005, ADR-009).
      if (status === "answered") status = "timeout";
      note = error.message.split("\n")[0].slice(0, 300);
    }
    await page.screenshot({ path: `/out/${scenario.name}-${SURFACE}.png`, scale: "css" }).catch(() => {});
    const drawn = (await drawnSince(page, framesBefore)).map((f) => f.text);
    fs.writeFileSync(`/out/${scenario.name}-${SURFACE}.view.txt`, drawn.join("\n----\n"));
    account("add", "-name", scenario.name, "-surface", SURFACE, "-start", start, "-status", status, "-note", note);
    log(scenario.name, status, note);
    // Whether the last view fits the width in sight, before its image makes
    // the page taller.
    const fresh = await drawnSince(page, framesBefore);
    if (fresh.length) {
      const fit = await viewFit(page, fresh).catch((error) => JSON.stringify({ why: error.message.split("\n")[0] }));
      fs.writeFileSync(`/out/${scenario.name}-${SURFACE}.view-fit.json`, `${fit}\n`);
      log(scenario.name, "view fit:", fit);
    }
    // The image of the last view, once the scenario has ended, so nothing
    // that taking it sets off counts in the record. It is for people: a
    // release that moved what frames it costs the image, never the run.
    const imaged = await viewImage(page, `/out/${scenario.name}-${SURFACE}.view.png`, framesBefore).catch((error) => `no image: ${error.message.split("\n")[0]}`);
    // What the image holds or why there is none, for the report.
    fs.writeFileSync(`/out/${scenario.name}-${SURFACE}.view-image.txt`, `${imaged}\n`);
    log(scenario.name, "view image:", imaged);
  }
} catch (error) {
  failed = true;
  log("FAILED", error.message);
  if (page) await page.screenshot({ path: "/out/failure.png", scale: "css" }).catch(() => {});
} finally {
  if (browser) await browser.close().catch(() => {});
  try { process.kill(-app.pid, "SIGTERM"); } catch { /* gone */ }
  process.exit(failed ? 1 : 0);
}
