"""Drives Codex in the ChatGPT desktop app for the client tests.

Writes a Codex config with the scripted model as a custom provider and the
server under test as an MCP server, starts the app with a debugging port, and
runs each scenario in a chat of its own. A view lives in a separate webview
target, read and pressed over raw CDP. It decides nothing: it writes
/out/driver.json, the account of what ran when, the text each scenario's views
drew, and /out/runtime.json, what the app fetched for itself at run time.
"""
import itertools
import json
import os
import re
import subprocess
import time
import urllib.request
from datetime import datetime, timezone

import websocket
from playwright.sync_api import sync_playwright

CT = "/usr/local/bin/clienttests"
CONFIG = json.load(open("/opt/clienttests/clienttests.json"))
SERVER = CONFIG["server"]
PORT = 9222
HOME = "/tmp/home"
# The app, where clienttests fetch unpacked its .deb, and the version fetched.
APP_ROOT = os.environ["CLIENTTESTS_CLIENT_DIR"]
CHATGPT = os.path.join(APP_ROOT, "usr/bin/chatgpt")
BUNDLED_CODEX = os.path.join(APP_ROOT, "usr/lib/chatgpt/resources/codex")
VERSION = os.environ["CLIENTTESTS_CLIENT_VERSION"]


def now():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%fZ")


def log(*parts):
    print(datetime.now().strftime("%H:%M:%S"), *parts, flush=True)


def account(*args):
    subprocess.run([CT, "account", *args], check=True)


def done_count():
    try:
        return open("/out/model.jsonl").read().count('"text":"Done."')
    except FileNotFoundError:
        return 0


def until(what, check, seconds=90, every=0.5):
    deadline = time.time() + seconds
    while time.time() < deadline:
        try:
            found = check()
            if found:
                return found
        except Exception:  # noqa: BLE001 - a page in flux
            pass
        time.sleep(every)
    raise TimeoutError(f"timed out waiting for {what}")


def webviews():
    """The webview targets, where the app draws a view."""
    return [t for t in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json")) if t["type"] == "webview"]


class Target:
    """A raw CDP session on one target, with each of its frames' parents."""

    def __init__(self, target):
        self.ws = websocket.create_connection(target["webSocketDebuggerUrl"], suppress_origin=True, timeout=10)
        self.ids = itertools.count(1)

    def call(self, method, **params):
        i = next(self.ids)
        self.ws.send(json.dumps({"id": i, "method": method, "params": params}))
        while True:
            answer = json.loads(self.ws.recv())
            if answer.get("id") == i:
                if "error" in answer:
                    raise RuntimeError(f"{method}: {answer['error'].get('message')}")
                return answer.get("result", {})

    def frames(self):
        """Each frame's id, with its parent's (None for the target's own)."""
        out = {}

        def walk(node, parent):
            out[node["frame"]["id"]] = parent
            for child in node.get("childFrames", []):
                walk(child, node["frame"]["id"])

        walk(self.call("Page.getFrameTree")["frameTree"], None)
        return out

    def world(self, frame):
        """A context of the harness's own in the frame, apart from its page's."""
        return self.call("Page.createIsolatedWorld", frameId=frame, worldName="clienttests")["executionContextId"]

    def evaluate(self, context, expression):
        return self.call("Runtime.evaluate", expression=expression, contextId=context, returnByValue=True).get("result", {}).get("value")

    def close(self):
        self.ws.close()


def view_texts():
    """The text of every frame of every webview target."""
    texts = []
    for target in webviews():
        try:
            session = Target(target)
        except Exception:  # noqa: BLE001 - a target that went away
            continue
        try:
            for frame in session.frames():
                try:
                    value = session.evaluate(session.world(frame), "document.body && document.body.innerText")
                except RuntimeError:
                    continue
                if value and value.strip():
                    texts.append(value.strip())
        except Exception:  # noqa: BLE001 - a target that went away
            pass
        finally:
            session.close()
    return texts


# Finds the button whose text is exactly `want` among what a person sees in
# the frame, scrolls it into view, and gives its middle in the frame's own
# viewport, and whether that point hits it.
FIND_BUTTON = """(() => {
  const want = %s;
  const shown = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const found = [...document.querySelectorAll("button, [role=button], a")]
    .filter((el) => el.innerText.trim() === want && shown(el)).pop();
  if (!found) return null;
  found.scrollIntoView({ block: "center", inline: "center" });
  const r = found.getBoundingClientRect();
  const x = r.left + r.width / 2, y = r.top + r.height / 2;
  const hit = document.elementFromPoint(x, y);
  return { x, y, disabled: Boolean(found.disabled), hits: Boolean(hit && (hit === found || found.contains(hit))) };
})()"""

# Where an iframe's content starts in its own frame's viewport.
CONTENT_BOX = """function () {
  const r = this.getBoundingClientRect(), s = getComputedStyle(this);
  return { x: r.left + parseFloat(s.borderLeftWidth) + parseFloat(s.paddingLeft),
           y: r.top + parseFloat(s.borderTopWidth) + parseFloat(s.paddingTop) };
}"""


def press_once(target, button, view_text):
    """Presses the button in one webview target if a frame showing view_text
    has it: a real click (mouse moved, pressed, released) at its middle, in
    the target's own coordinates. Returns whether it pressed."""
    session = Target(target)
    try:
        session.call("DOM.enable")
        parents = session.frames()
        worlds = {}
        for frame in parents:
            try:
                worlds[frame] = session.world(frame)
            except RuntimeError:
                continue
        for frame, world in worlds.items():
            text = session.evaluate(world, "document.body ? document.body.innerText : ''") or ""
            if view_text and view_text not in text:
                continue
            spot = session.evaluate(world, FIND_BUTTON % json.dumps(button))
            if not spot or spot["disabled"] or not spot["hits"]:
                continue
            # From the frame's viewport to the target's: add where each frame
            # sits in its parent's, up to the target's own.
            x, y, at = spot["x"], spot["y"], frame
            while parents[at] is not None:
                owner = session.call("DOM.getFrameOwner", frameId=at)["backendNodeId"]
                iframe = session.call("DOM.resolveNode", backendNodeId=owner, executionContextId=worlds[parents[at]])["object"]["objectId"]
                box = session.call("Runtime.callFunctionOn", objectId=iframe, functionDeclaration=CONTENT_BOX, returnByValue=True)["result"]["value"]
                x, y, at = x + box["x"], y + box["y"], parents[at]
            session.call("Input.dispatchMouseEvent", type="mouseMoved", x=x, y=y, button="none", buttons=0)
            session.call("Input.dispatchMouseEvent", type="mousePressed", x=x, y=y, button="left", buttons=1, clickCount=1)
            session.call("Input.dispatchMouseEvent", type="mouseReleased", x=x, y=y, button="left", buttons=0, clickCount=1)
            return True
        return False
    finally:
        session.close()


def press(step, targets_before):
    """Presses a button inside a view as a person would, in a view drawn in
    this scenario first. Fails naming the button when no view has it."""
    button, view_text = step["button"], step.get("view_text", "")

    def attempt():
        targets = webviews()
        fresh = [t for t in targets if t["id"] not in targets_before]
        for target in fresh + [t for t in targets if t["id"] in targets_before]:
            try:
                if press_once(target, button, view_text):
                    return True
            except Exception:  # noqa: BLE001 - a target that went away
                continue
        return False

    try:
        until(f"the button {button}", attempt, 30, 1)
    except TimeoutError:
        raise RuntimeError(f'no button "{button}"' + (f' in a view showing "{view_text}"' if view_text else "")) from None


def runtime_record(version):
    """What the app fetched for itself at run time, which the .deb does not
    pin: the primary runtime bundle, from the app's log, and the codex the
    .deb bundles, which the app runs as its app server."""
    try:
        text = open("/out/app.log", errors="replace").read()
    except FileNotFoundError:
        text = ""

    def last(pattern):
        found = re.findall(pattern, text)
        return found[-1] if found else None

    cli = subprocess.run([BUNDLED_CODEX, "--version"], capture_output=True, text=True).stdout.strip()
    record = {
        "chatgpt": version,
        "primary_runtime": {
            "bundle_version": last(r"primary_runtime_bundle_install_outcome [^\n]*?bundleVersion=(\S+)")
            or last(r"Primary runtime download source bundleVersion=(\S+)"),
            "outcome": last(r"primary_runtime_bundle_install_outcome [^\n]*?outcome=(\S+)"),
            "release": last(r"primary_runtime_bundle_install_started [^\n]*?release=(\S+)"),
            "archive": last(r"Primary runtime download source [^\n]*?runtimeArchiveUrl=(\S+)"),
        },
        "bundled_codex_cli": cli.removeprefix("codex-cli ").strip() or None,
        "app_server": last(r"Current reported app-server version: currentVersion=(\S+)"),
    }
    with open("/out/runtime.json", "w") as out:
        json.dump(record, out, indent=2)
        out.write("\n")
    log("runtime:", json.dumps(record))


def main():
    os.makedirs(f"{HOME}/.codex", exist_ok=True)
    with open(f"{HOME}/.codex/config.toml", "w") as config:
        config.write(f'''model = "gpt-6-sol"
model_provider = "scripted"
approval_policy = "never"
web_search = "disabled"

[model_providers.scripted]
name = "Scripted model"
base_url = "http://127.0.0.1:18080/v1"
wire_api = "responses"
env_key = "SCRIPTED_KEY"
requires_openai_auth = false

[mcp_servers.{SERVER}]
command = "{CT}"
args = ["serve"]
default_tools_approval_mode = "approve"
''')
    env = dict(os.environ, HOME=HOME, SCRIPTED_KEY="placeholder", DISPLAY=":99")
    model_err = open("/out/model.err", "w")
    subprocess.Popen([CT, "model", "-addr", "127.0.0.1:18080", "-server", SERVER, "-log", "/out/model.jsonl"], stderr=model_err)
    subprocess.Popen(["Xvfb", ":99", "-screen", "0", "1400x900x24", "-nolisten", "tcp"], stderr=subprocess.DEVNULL)
    until("the display", lambda: os.path.exists("/tmp/.X11-unix/X99"), 10, 0.2)
    bus = subprocess.run(["dbus-launch", "--sh-syntax"], capture_output=True, text=True, env=env).stdout
    for name, value in re.findall(r"(\w+)='([^']*)'", bus):
        env[name] = value
    app_log = open("/out/app.log", "w")
    subprocess.Popen([CHATGPT, "--no-sandbox", f"--remote-debugging-port={PORT}"], env=env, stdout=app_log, stderr=app_log)

    version = VERSION
    account("init", "-client", "codex", "-version", version, "-mode", "custom Responses provider, signed out, scripted model")

    until("the debugging port", lambda: urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json/version").status == 200, 120)
    # Connected before its window exists, Playwright does not see it appear:
    # wait for the window among the targets first.
    until("the app's window", lambda: any(t["type"] == "page" and t["url"].startswith("app://")
                                          for t in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json"))), 180)
    time.sleep(5)
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.connect_over_cdp(f"http://127.0.0.1:{PORT}")

            def app_page():
                for context in browser.contexts:
                    for page in context.pages:
                        if page.url.startswith("app://"):
                            return page
                return None

            until("the app's page", app_page, 120)
            page = app_page()
            # A fresh profile asks a few things first: answer and skip.
            for step, kind in (("Engineering", "text"), ("Continue", "button"), ("Skip", "text"), ("Go to ChatGPT", "button")):
                try:
                    target = page.get_by_text(step, exact=True).first if kind == "text" else page.get_by_role("button", name=step).first
                    target.click(timeout=20000)
                    page.wait_for_timeout(1500)
                except Exception as error:  # noqa: BLE001 - a step this release does not show
                    log("onboarding:", step, "not shown:", str(error).splitlines()[0])
            composer = page.locator("[contenteditable=true], textarea").first
            until("the composer", composer.is_visible, 60)
            # A prompt sent before the MCP server is ready fails with "is not a
            # function": wait for the server the app starts to list its tools.
            listed = subprocess.run([CT, "wait", "-method", "tools/list", "-timeout", "90s"], capture_output=True)
            if listed.returncode != 0:
                raise RuntimeError("the app never listed the server's tools")
            page.screenshot(path="/out/00-home.png")

            first = True
            for scenario in CONFIG["scenarios"]:
                before_views = set(view_texts())
                targets_before = {t["id"] for t in webviews()}
                start, status, note = now(), "answered", ""
                # since is when the last say or press was made: a view's call
                # awaited after it must come later.
                since = start
                try:
                    if not first:
                        page.get_by_text("New chat", exact=True).first.click()
                        page.wait_for_timeout(3000)
                    first = False
                    for step in scenario["steps"]:
                        if step.get("say"):
                            message = step["say"]
                            before = done_count()
                            since = now()
                            composer = page.locator("[contenteditable=true], textarea").filter(visible=True).first
                            try:
                                composer.click(timeout=10000)
                            except Exception as error:  # noqa: BLE001 - said, then typed into anyway
                                log("the composer took no click:", " | ".join(str(error).splitlines())[:2000])
                                page.screenshot(path=f"/out/{scenario['name']}-composer.png")
                                composer.focus(timeout=10000)
                            # What a view put in the box is not the person's.
                            page.keyboard.press("Control+A")
                            page.keyboard.press("Delete")
                            page.keyboard.type(message)
                            page.keyboard.press("Enter")
                            until(f"the answer to {message}", lambda: done_count() > before, 90)
                        elif step.get("press"):
                            since = now()
                            try:
                                press(step["press"], targets_before)
                            except RuntimeError:
                                status = "failed"
                                raise
                        elif step.get("await_view_call"):
                            awaited = step["await_view_call"]
                            waited = subprocess.run([CT, "wait", "-view-call", awaited["tool"], "-argument", awaited.get("argument", ""),
                                                     "-since", since, "-timeout", "90s"], capture_output=True)
                            if waited.returncode != 0:
                                argument = f" with {awaited['argument']}" if awaited.get("argument") else ""
                                raise RuntimeError(f"the view never called {awaited['tool']}{argument}")
                    expected = scenario.get("expect_view_text") or []
                    if expected:
                        try:
                            until("the views to show " + ", ".join(expected),
                                  lambda: all(text in "\n".join(t for t in view_texts() if t not in before_views) for text in expected), 30, 1)
                        except TimeoutError:
                            pass  # the record says what was missing
                    # The view's own calls belong to this scenario: it ends
                    # once the server's traffic pauses.
                    paused = subprocess.run([CT, "wait", "-quiet", "2s", "-timeout", "30s"], capture_output=True)
                    if paused.returncode != 0:
                        raise RuntimeError("the server's traffic did not pause")
                except Exception as error:  # noqa: BLE001 - recorded, not raised
                    if status == "answered":
                        status = "timeout"
                    note = str(error).splitlines()[0][:300]
                page.screenshot(path=f"/out/{scenario['name']}-chat.png")
                drawn = [text for text in view_texts() if text not in before_views]
                with open(f"/out/{scenario['name']}-chat.view.txt", "w") as view:
                    view.write("\n----\n".join(drawn))
                account("add", "-name", scenario["name"], "-surface", "chat", "-start", start, "-status", status, "-note", note)
                log(scenario["name"], status, note)
            browser.close()
    finally:
        runtime_record(version)


if __name__ == "__main__":
    main()
