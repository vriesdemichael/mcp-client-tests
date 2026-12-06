"""Drives Codex in the ChatGPT desktop app for the client tests.

Writes a Codex config with the scripted model as a custom provider and the
server under test as an MCP server, starts the app with a debugging port, and
runs each scenario in a chat of its own. A view lives in a separate webview
target, read over raw CDP. It decides nothing: it writes /out/driver.json, the
account of what ran when, and the text each scenario's views drew.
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

CT = "/opt/clienttests/clienttests"
CONFIG = json.load(open("/opt/clienttests/clienttests.json"))
SERVER = CONFIG["server"]
PORT = 9222
HOME = "/tmp/home"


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
            if check():
                return
        except Exception:  # noqa: BLE001 - a page in flux
            pass
        time.sleep(every)
    raise TimeoutError(f"timed out waiting for {what}")


def view_texts():
    """The text of every frame of every webview target, which is where the app
    draws a view."""
    texts = []
    ids = itertools.count(1)
    for target in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json")):
        if target["type"] != "webview":
            continue
        try:
            ws = websocket.create_connection(target["webSocketDebuggerUrl"], suppress_origin=True, timeout=10)
        except Exception:  # noqa: BLE001 - a target that went away
            continue

        def call(method, **params):
            i = next(ids)
            ws.send(json.dumps({"id": i, "method": method, "params": params}))
            while True:
                answer = json.loads(ws.recv())
                if answer.get("id") == i:
                    return answer.get("result", {})

        def walk(node):
            frame = node["frame"]
            context = call("Page.createIsolatedWorld", frameId=frame["id"], worldName="clienttests").get("executionContextId")
            if context:
                value = call("Runtime.evaluate", expression="document.body && document.body.innerText", contextId=context).get("result", {}).get("value")
                if value and value.strip():
                    texts.append(value.strip())
            for child in node.get("childFrames", []):
                walk(child)

        try:
            walk(call("Page.getFrameTree")["frameTree"])
        finally:
            ws.close()
    return texts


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
    subprocess.Popen(["chatgpt", "--no-sandbox", f"--remote-debugging-port={PORT}"], env=env, stdout=app_log, stderr=app_log)

    version = subprocess.run(["dpkg-query", "-W", "-f=${Version}", "chatgpt"], capture_output=True, text=True).stdout.strip()
    account("init", "-client", "codex", "-version", version, "-mode", "custom Responses provider, signed out, scripted model")

    until("the debugging port", lambda: urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json/version").status == 200, 120)
    # Connected before its window exists, Playwright does not see it appear:
    # wait for the window among the targets first.
    until("the app's window", lambda: any(t["type"] == "page" and t["url"].startswith("app://")
                                          for t in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json"))), 180)
    time.sleep(5)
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
        # function": wait for the app to say the server is ready.
        page.wait_for_timeout(8000)
        page.screenshot(path="/out/00-home.png")

        first = True
        for scenario in CONFIG["scenarios"]:
            before_views = set(view_texts())
            start, status, note = now(), "answered", ""
            try:
                if not first:
                    page.get_by_text("New chat", exact=True).first.click()
                    page.wait_for_timeout(3000)
                first = False
                for i, message in enumerate(scenario["messages"]):
                    before = done_count()
                    sent = now()
                    composer = page.locator("[contenteditable=true], textarea").first
                    composer.click()
                    page.keyboard.type(message)
                    page.keyboard.press("Enter")
                    until(f"the answer to {message}", lambda: done_count() > before, 90)
                    awaited = scenario.get("await_view_call")
                    if awaited and i < len(scenario["messages"]) - 1:
                        subprocess.run([CT, "wait", "-view-call", awaited["tool"], "-argument", awaited.get("argument", ""),
                                        "-since", sent, "-timeout", "90s"], check=True)
                page.wait_for_timeout(4000)
            except Exception as error:  # noqa: BLE001 - recorded, not raised
                status, note = "timeout", str(error).splitlines()[0][:300]
            page.screenshot(path=f"/out/{scenario['name']}-chat.png")
            drawn = [text for text in view_texts() if text not in before_views]
            with open(f"/out/{scenario['name']}-chat.view.txt", "w") as view:
                view.write("\n----\n".join(drawn))
            account("add", "-name", scenario["name"], "-surface", "chat", "-start", start, "-status", status, "-note", note)
            log(scenario["name"], status)
        browser.close()


if __name__ == "__main__":
    main()
