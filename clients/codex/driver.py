"""Drives Codex in the ChatGPT desktop app for the client tests.

Writes a Codex config with the scripted model as a custom provider and the
server under test as an MCP server, starts the app with a debugging port, and
runs each scenario in a chat of its own. A view lives in a separate webview
target, read and pressed over raw CDP. It decides nothing: it writes
/out/driver.json, the account of what ran when, the text each scenario's views
drew and an image of its last view, and /out/runtime.json, what the app
fetched for itself at run time.
"""
import itertools
import json
import os
import re
import subprocess
import sys
import time
import urllib.request
from datetime import datetime, timezone

import websocket
from playwright.sync_api import sync_playwright

CT = "/usr/local/bin/clienttests"
CONFIG = json.load(open("/opt/clienttests/clienttests.json"))
SERVER = CONFIG["server"]
PORT = 9222
# The home that clienttests made new for this run: the app keeps its profile
# there, and a profile of an earlier run opens that run's last chat again.
HOME = os.environ["HOME"]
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
    """How many turns the model ended (Done, or no tool offered): the binary reads its
    log (ADR-009)."""
    counted = subprocess.run([CT, "wait", "-log", "/out/model.jsonl", "-done", "0", "-timeout", "0s"],
                             capture_output=True, text=True, check=True)
    return int(counted.stdout.strip())


# What the driver finds in the app's own window is in this release's layout
# file, by ARIA role and accessible name; a release without one tries the
# newest, and a calibrate run makes it one.
HERE = "/harness/codex"


def layout_file():
    exact = os.path.join(HERE, f"layout-{VERSION}.json")
    if os.path.exists(exact):
        return exact

    def by_version(name):
        return [int(part) if part.isdigit() else part for part in re.split(r"(\d+)", name)]

    newest = sorted((f for f in os.listdir(HERE) if re.fullmatch(r"layout-.+\.json", f)), key=by_version)[-1]
    log(f"no layout for {VERSION}: trying {newest}; run with DRIVE=calibrate to make one")
    return os.path.join(HERE, newest)


LAYOUT_FILE = layout_file()
with open(LAYOUT_FILE) as layout_json:
    LAYOUT = json.load(layout_json)


def by_role(page, target):
    """A target of the layout on the page: a name starting with ~ is a
    regular expression."""
    name = target["name"]
    if name.startswith("~"):
        return page.get_by_role(target["role"], name=re.compile(name[1:]))
    return page.get_by_role(target["role"], name=name, exact=True)


def find(page, key):
    if key not in LAYOUT["targets"]:
        raise RuntimeError(f"{os.path.basename(LAYOUT_FILE)} has no target {key}")
    return by_role(page, LAYOUT["targets"][key])


# A step finds and presses something in the app's own window. One that does
# not find it stops the run with "layout drift at: <step>", a screenshot and
# the window's ARIA tree (/out/drift-*). DRIVE=calibrate walks every step
# without stopping and keeps both for each in /out/calibrate/, with steps.txt
# saying what each found, for whoever repairs the layout file.
CALIBRATE = os.environ.get("DRIVE", "") == "calibrate"
evidence_count = itertools.count(1)


class LayoutDrift(RuntimeError):
    pass


def window_shot(page, path):
    """A screenshot of the whole window at CSS pixels, as it was before the
    app ran at two device pixels to one: Playwright takes it at device
    pixels, and ImageMagick scales it down."""
    page.screenshot(path=path)
    scale = page.evaluate("window.devicePixelRatio") or 1
    if scale != 1:
        subprocess.run(["convert", path, "-resize", f"{100 / scale:g}%", path], check=False)


def evidence(page, prefix, label):
    slug = re.sub(r"[^A-Za-z0-9]+", "-", label).strip("-").lower()
    stem = f"{prefix}{next(evidence_count):02d}-{slug}"
    try:
        window_shot(page, f"{stem}.png")
    except Exception:  # noqa: BLE001 - evidence is best effort
        pass
    try:
        tree = page.locator("body").aria_snapshot(timeout=10000)
    except Exception as error:  # noqa: BLE001
        tree = f"no tree: {error}"
    with open(f"{stem}.aria.yml", "w") as out:
        out.write(tree + "\n")
    return os.path.basename(stem)


def step(page, name, act):
    try:
        result = act()
    except Exception as error:  # noqa: BLE001 - reported as drift
        message = str(error).splitlines()[0] if str(error) else type(error).__name__
        if CALIBRATE:
            with open("/out/calibrate/steps.txt", "a") as steps:
                steps.write(f"{evidence(page, '/out/calibrate/', name)}: {name}: NOT FOUND: {message}\n")
            return None
        evidence(page, "/out/drift-", name)
        raise LayoutDrift(f"layout drift at: {name}: {message}") from None
    if CALIBRATE:
        with open("/out/calibrate/steps.txt", "a") as steps:
            steps.write(f"{evidence(page, '/out/calibrate/', name)}: {name}: found\n")
    return result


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


def first_run_shows(page, questions, seconds):
    """Waits until the app's window shows one of the first-run questions, or
    the composer, which shows once nothing is left to ask. Returns
    ("question", its place in questions) or ("composer", None). A question
    shows when it is in sight and takes an answer: a button that waits for
    an answer above it does not show yet. The questions are read in their
    order, and a reading counts once the next one agrees, so a screen that
    is drawn between two looks is not read as half of itself."""
    last = [None]

    def shown():
        now = None
        for place, question in enumerate(questions):
            target = by_role(page, question).first
            if target.is_visible() and target.is_enabled():
                now = ("question", place)
                break
        if now is None and find(page, "composer").first.is_visible():
            now = ("composer", None)
        agrees, last[0] = now is not None and now == last[0], now
        return now if agrees else None

    return until("a first-run question or the composer", shown, seconds, 0.2)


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


# Finds the button or link whose accessible name is exactly `want` among what
# a person sees in the frame (ADR-007), scrolls it into view, and gives its
# middle and size in the frame's own viewport, and whether that point hits
# it. The name is the one aria-labelledby or aria-label gives, else the text,
# with each run of white space as one space, so that a text on two lines has
# the name that a screen reader reads.
FIND_BUTTON = """(() => {
  const want = %s;
  const shown = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
  const name = (el) => {
    const labelledBy = (el.getAttribute("aria-labelledby") || "").split(" ")
      .map((id) => id && document.getElementById(id)).filter(Boolean).map((n) => n.textContent.trim()).join(" ");
    return (labelledBy || (el.getAttribute("aria-label") || "").trim() || el.innerText || "").replace(/\\s+/g, " ").trim();
  };
  const found = [...document.querySelectorAll("button, [role=button], a[href], [role=link]")]
    .filter((el) => name(el) === want && shown(el)).pop();
  if (!found) return null;
  found.scrollIntoView({ block: "center", inline: "center" });
  const r = found.getBoundingClientRect();
  const x = r.left + r.width / 2, y = r.top + r.height / 2;
  const hit = document.elementFromPoint(x, y);
  return { x, y, width: r.width, height: r.height, disabled: Boolean(found.disabled),
           hits: Boolean(hit && (hit === found || found.contains(hit))) };
})()"""

# Where an iframe's content starts in its own frame's viewport.
CONTENT_BOX = """function () {
  const r = this.getBoundingClientRect(), s = getComputedStyle(this);
  return { x: r.left + parseFloat(s.borderLeftWidth) + parseFloat(s.paddingLeft),
           y: r.top + parseFloat(s.borderTopWidth) + parseFloat(s.paddingTop) };
}"""


class StillMoving(Exception):
    """A button that did not stay in place for a press."""


# How many readings in a row, HOLD_EVERY seconds apart, must find a button
# at the same place before it is pressed, and how long it may take to.
HOLD_READINGS, HOLD_EVERY, HOLD_SECONDS = 3, 0.2, 10


def hold_still(what, read, seconds=HOLD_SECONDS, every=HOLD_EVERY, readings=HOLD_READINGS):
    """Reads until `readings` readings in a row are the same, and returns
    that reading. A reading of None, or one that fails, counts as a change.
    Raises StillMoving, naming `what`, when the deadline passes first."""
    seen = []

    def settled():
        try:
            now = read()
        except Exception:  # noqa: BLE001 - a page in flux
            now = None
        seen.append(now)
        del seen[:-readings]
        return now if now is not None and len(seen) == readings and all(each == now for each in seen) else None
    try:
        return until(what, settled, seconds, every)
    except TimeoutError:
        raise StillMoving(f"{what} did not stay in place for {seconds} s") from None


def button_spot(session, parents, worlds, frame, button):
    """Where the button is in the frame, found by its role and name, in the
    target's own coordinates: its middle and its size. None when the frame
    does not have it, or it cannot be pressed there."""
    spot = session.evaluate(worlds[frame], FIND_BUTTON % json.dumps(button))
    if not spot or spot["disabled"] or not spot["hits"]:
        return None
    # From the frame's viewport to the target's: add where each frame sits in
    # its parent's, up to the target's own.
    x, y, at = spot["x"], spot["y"], frame
    while parents[at] is not None:
        owner = session.call("DOM.getFrameOwner", frameId=at)["backendNodeId"]
        iframe = session.call("DOM.resolveNode", backendNodeId=owner, executionContextId=worlds[parents[at]])["object"]["objectId"]
        box = session.call("Runtime.callFunctionOn", objectId=iframe, functionDeclaration=CONTENT_BOX, returnByValue=True)["result"]["value"]
        x, y, at = x + box["x"], y + box["y"], parents[at]
    return {"x": x, "y": y, "width": spot["width"], "height": spot["height"]}


def press_once(target, button, view_text):
    """Presses the button in one webview target if a frame showing view_text
    has it: a real click (mouse moved, pressed, released) at its middle, in
    the target's own coordinates. The app resizes a view's frame after the
    view changes or grows, and a click sent while the frame moves lands
    where the button no longer is. So the click waits until the button is
    found at the same place and size several times in a row (hold_still),
    and goes to the last place read. Returns whether it pressed; raises
    StillMoving when the button never stayed in place."""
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
            if not button_spot(session, parents, worlds, frame, button):
                continue
            spot = hold_still(f'the button "{button}"', lambda frame=frame: button_spot(session, parents, worlds, frame, button))
            x, y = spot["x"], spot["y"]
            session.call("Input.dispatchMouseEvent", type="mouseMoved", x=x, y=y, button="none", buttons=0)
            session.call("Input.dispatchMouseEvent", type="mousePressed", x=x, y=y, button="left", buttons=1, clickCount=1)
            session.call("Input.dispatchMouseEvent", type="mouseReleased", x=x, y=y, button="left", buttons=0, clickCount=1)
            return True
        return False
    finally:
        session.close()


def press(step, targets_before):
    """Presses a button inside a view as a person would, in a view drawn in
    this scenario first. Fails naming the button when no view has it, or
    when it never stayed in place to be pressed."""
    button, view_text = step["button"], step.get("view_text", "")
    moving = []

    def attempt():
        targets = webviews()
        fresh = [t for t in targets if t["id"] not in targets_before]
        del moving[:]
        for target in fresh + [t for t in targets if t["id"] in targets_before]:
            try:
                if press_once(target, button, view_text):
                    return True
            except StillMoving as error:
                moving.append(str(error))
            except Exception:  # noqa: BLE001 - a target that went away
                continue
        return False

    try:
        until(f"the button {button}", attempt, 30, 1)
    except TimeoutError:
        where = f' in a view showing "{view_text}"' if view_text else ""
        if moving:
            raise RuntimeError(moving[-1] + where) from None
        raise RuntimeError(f'no button "{button}"' + where) from None


def fit_script(name):
    """One of the functions of clients/fit, without the comment above it."""
    with open(f"/harness/fit/{name}.js", encoding="utf-8") as f:
        return "".join(line for line in f if not line.startswith("//")).strip()


def view_fit(page, before_views):
    """Whether the last view's content is in sight to the side: the width of
    the view's frame, how much of it the app shows, and how far the view's
    content reaches (clients/fit), read until two readings a moment apart
    agree. The binary judges them (ADR-009)."""
    reach, sight = fit_script("reach"), fit_script("sight")
    conversation = find(page, "conversation").first

    def on_element(session, world, frame):
        owner = session.call("DOM.getFrameOwner", frameId=frame)["backendNodeId"]
        holder = session.call("DOM.resolveNode", backendNodeId=owner, executionContextId=world)["object"]["objectId"]
        def run(body):
            return session.call("Runtime.callFunctionOn", objectId=holder, returnByValue=True, functionDeclaration=body)["result"]["value"]
        return run(f"function () {{ return ({sight})(this); }}"), run(CONTENT_BOX)["x"]

    def lowest():
        """How much the app shows of the lowest webview of the conversation,
        and how wide that webview is."""
        room = conversation.bounding_box()
        held = []
        for each in page.locator("webview").all():
            box = each.bounding_box()
            if room and box and box["width"] > 0 and box["height"] > 0 and room["x"] <= box["x"] + box["width"] / 2 <= room["x"] + room["width"]:
                held.append((box["y"] + box["height"], each))
        if not held:
            raise RuntimeError("no view in the conversation")
        return max(held, key=lambda h: h[0])[1]

    def measure():
        webview = lowest()
        url = webview.get_attribute("src") or webview.evaluate("el => el.getURL ? el.getURL() : ''")
        width = round(webview.bounding_box()["width"])
        in_sight = webview.evaluate(sight)
        found = None
        for target in webviews():
            try:
                session = Target(target)
            except Exception:  # noqa: BLE001 - a target that went away
                continue
            try:
                session.call("DOM.enable")
                parents = session.frames()
                worlds = {frame: session.world(frame) for frame in parents}
                top = next(frame for frame, parent in parents.items() if parent is None)
                if session.evaluate(worlds[top], "innerWidth") != width:
                    continue
                # The view's own page is the innermost page that draws text.
                texts = [f for f in parents if (session.evaluate(worlds[f], "document.body ? document.body.innerText : ''") or "").strip()]
                texts = [f for f in texts if session.evaluate(worlds[f], "document.body.innerText").strip() not in before_views]
                if not texts:
                    continue
                view = texts[-1]
                at = session.evaluate(worlds[view], f"({reach})()")
                shown, past, frame = at["frame"], 0, view
                while parents[frame] is not None:
                    seen, left = on_element(session, worlds[parents[frame]], frame)
                    shown, past, frame = min(shown, seen - past), past + left, parents[frame]
                found = {"frame": at["frame"], "shown": max(0, round(min(shown, in_sight - past))), "reach": at["reach"]}
            finally:
                session.close()
        if found is None:
            raise RuntimeError(f"no page of a view as wide as the webview in the conversation, {width} px ({url})")
        return found

    last = [None]

    def settled():
        now = measure()
        same = now == last[0]
        last[0] = now
        return now if same else None
    return until("the view's widths to stay the same", settled, 10, 0.2)


VIEW_MARGIN = 12


def view_image(page, path):
    """Writes the image of the conversation's last view as the app drew it:
    from the line of the tool call above the view down to the view's bottom,
    with a margin, inside the conversation and above the composer, which the
    app draws over the conversation's bottom. The app lays a view's webview
    over the conversation rather than inside its turn, so the area is the
    call's line, found by role and name (the layout's view-call), together
    with the lowest webview element that has a size. When the conversation
    is too short for the line and the whole view, the page is laid out
    taller for the image and put back after. A screenshot clipped to an area
    leaves the webviews out, so the whole window is taken and cut with
    ImageMagick. Returns what it wrote, or why it wrote no image."""
    try:
        conversation = find(page, "conversation").first
        calls = by_role(conversation, LAYOUT["targets"]["view-call"])
        composer = find(page, "composer")
    except RuntimeError as error:
        return f"no image: {error}"

    def measure():
        room = conversation.bounding_box()
        boxes = [w.bounding_box() for w in page.locator("webview").all()]
        if not room:
            return None
        # A view of the conversation, not a page the app opened beside it.
        boxes = [b for b in boxes if b and b["width"] > 0 and b["height"] > 0
                 and room["x"] <= b["x"] + b["width"] / 2 <= room["x"] + room["width"]]
        if not boxes:
            return None
        view = max(boxes, key=lambda b: b["y"] + b["height"])
        line, call = None, None
        for each in calls.all():
            box = each.bounding_box()
            if box and box["y"] <= view["y"] and (line is None or box["y"] >= line["y"]):
                line, call = box, each
        # The composer's card, which the app draws over the conversation:
        # the highest ancestor of the composer's text box that is still no
        # taller than a card.
        cover = None
        for each in composer.filter(visible=True).all():
            try:
                top = each.evaluate(COMPOSER_TOP)
            except Exception:  # noqa: BLE001 - a composer that went away
                continue
            if top is not None and (cover is None or top < cover):
                cover = top
        bottom = room["y"] + room["height"]
        if cover is not None:
            bottom = min(bottom, cover - VIEW_MARGIN)
        return {"view": view, "room": room, "line": line, "call": call, "bottom": bottom}

    def stable():
        """Measures until two measures a moment apart agree, so a view that
        still moves after a scroll is not cut."""
        last = [measure()]

        def settled():
            now = measure()
            same = now and last[0] and all(now[k] == last[0][k] for k in ("view", "room", "line", "bottom"))
            last[0] = now
            return now if same else None
        try:
            return until("the view to stay in place", settled, 10, 0.2)
        except TimeoutError:
            return None

    def area_top(a):
        return min(a["line"]["y"], a["view"]["y"]) - VIEW_MARGIN

    def area_bottom(a):
        return a["view"]["y"] + a["view"]["height"] + VIEW_MARGIN

    def fits(a):
        return area_top(a) >= a["room"]["y"] and area_bottom(a) <= a["bottom"]

    at = stable()
    if not at:
        return "no image: no webview with a size, or it kept moving"
    if not at["line"]:
        return "no image: no line of a tool call above the view (layout target view-call)"
    grown, size = None, None
    try:
        need = max(0, at["room"]["y"] - area_top(at)) + max(0, area_bottom(at) - at["bottom"])
        # Tall enough for the whole conversation: then nothing below the view
        # is out of sight, and the app draws no button to scroll down over it.
        if need > 0:
            try:
                need = max(need, at["call"].evaluate(UNSEEN))
            except Exception:  # noqa: BLE001 - grown by what the view needs
                pass
        if need > 0:
            # Laid out taller for the image, without moving the window, and
            # put back after, so the next scenario runs as before.
            size = page.evaluate("[innerWidth, innerHeight]")
            grown = page.context.new_cdp_session(page)
            grown.send("Emulation.setDeviceMetricsOverride", {
                "width": size[0], "height": min(size[1] + round(need) + 100, 8000), "deviceScaleFactor": 0, "mobile": False})
            at = stable()
            if not at or not at["line"]:
                return "no image: the view went out of sight when the page grew"
        if not fits(at):
            # Scrolled out of sight in part: bring the call's line into
            # sight, and the view under it as far as the conversation has room.
            at["call"].evaluate("el => el.scrollIntoView({ block: 'start' })")
            at = stable()
            if not at or not at["line"]:
                return "no image: the view went out of sight when it was scrolled to"
        view, room, line = at["view"], at["room"], at["line"]
        x1 = max(room["x"], min(line["x"], view["x"]) - VIEW_MARGIN)
        y1 = max(room["y"], area_top(at))
        x2 = min(room["x"] + room["width"], max(line["x"] + line["width"], view["x"] + view["width"]) + VIEW_MARGIN)
        y2 = min(at["bottom"], area_bottom(at))
        if x2 <= x1 or y2 <= y1:
            return "no image: the view is outside the conversation"
        scale = page.evaluate("window.devicePixelRatio") or 1
        whole = "/tmp/view-window.png"
        page.screenshot(path=whole, scale="device")
        x, y, w, h = (round(v * scale) for v in (x1, y1, x2 - x1, y2 - y1))
        cut = subprocess.run(["convert", whole, "-crop", f"{w}x{h}+{x}+{y}", "+repage", path], capture_output=True, text=True)
        if cut.returncode != 0:
            return f"no image: ImageMagick could not cut the image: {cut.stderr.strip()[:200]}"
        # What the image leaves out, said as it is.
        notes = []
        if y1 > line["y"]:
            notes.append("cut: the call's line is above the conversation's top")
        if y2 < view["y"] + view["height"]:
            notes.append(f"cut: the conversation shows {round(max(0, y2 - view['y']))} of the view's {round(view['height'])} px")
        return "written; " + "; ".join(notes) if notes else "written"
    finally:
        if grown is not None:
            try:
                grown.send("Emulation.clearDeviceMetricsOverride")
                until("the page back at its size", lambda: page.evaluate("innerHeight") == size[1], 10, 0.2)
            except Exception:  # noqa: BLE001 - measured again by the next scenario
                pass
            try:
                grown.detach()
            except Exception:  # noqa: BLE001
                pass


# Scrolls the conversation to its end, when there is more below what is in
# sight: its scroller is the tallest element in it, or around it, that
# scrolls. Returns how far it scrolled.
TO_THE_END = """(el) => {
  const scrolls = (n) => /(auto|scroll)/.test(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight + 1;
  const candidates = [...el.querySelectorAll("*"), el];
  for (let n = el.parentElement; n; n = n.parentElement) candidates.push(n);
  const scroller = candidates.filter(scrolls).sort((a, b) => b.clientHeight - a.clientHeight)[0];
  if (!scroller) return 0;
  const rest = scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop;
  if (rest <= 2) return 0;
  scroller.scrollTop = scroller.scrollHeight;
  return rest;
}"""

# How much of the conversation is out of sight: what its scroller, the
# nearest ancestor of the element that scrolls, holds beyond its height.
UNSEEN = """(el) => {
  for (let n = el.parentElement; n; n = n.parentElement) {
    const style = getComputedStyle(n);
    if (/(auto|scroll)/.test(style.overflowY) && n.scrollHeight > n.clientHeight + 1) return n.scrollHeight - n.clientHeight;
  }
  return 0;
}"""

# The top of the composer's card: the highest ancestor of the text box that
# is no taller than a card, which the app draws over the conversation.
COMPOSER_TOP = """(el) => {
  const box = el.getBoundingClientRect();
  if (!box.height) return null;
  let top = box.top;
  for (let n = el.parentElement; n; n = n.parentElement) {
    const r = n.getBoundingClientRect();
    if (r.height > 300) break;
    if (r.top <= box.top && r.bottom >= box.bottom) top = Math.min(top, r.top);
  }
  return top;
}"""


def settled_picture(shoot, path):
    """Takes screenshots until five in a row are the same, three tenths of a
    second apart, and writes the last to path; after 15 s it writes the last
    one and says the window was still changing."""
    deadline = time.time() + 15
    shots = []
    while time.time() < deadline:
        shots = (shots + [shoot()])[-5:]
        if len(shots) == 5 and all(shot == shots[0] for shot in shots):
            with open(path, "wb") as out:
                out.write(shots[4])
            return "written"
        time.sleep(0.3)
    if not shots:
        return "no picture: no screenshot could be taken"
    with open(path, "wb") as out:
        out.write(shots[-1])
    return "written; the window was still changing after 15 s"


def external_opens():
    """How many times the app's log says it handed something to the system
    to open (openExternal), such as a link it does not show itself."""
    try:
        with open("/out/app.log", errors="replace") as log_file:
            return log_file.read().count("method=openExternal")
    except OSError:
        return 0


def opened_count():
    """How many addresses the app has handed the system to open: the
    container's stand-in for a browser keeps them (clients/open)."""
    try:
        with open("/out/opened.jsonl", encoding="utf-8") as opened:
            return sum(1 for line in opened if line.strip())
    except OSError:
        return 0


def follow_link(path, step, pressed_at, before, targets_before, externals_before, picture):
    """After the press of a link: waits until the app has handed the system
    the address or opened it in its own browser, a panel beside the
    conversation, takes the press's picture, and keeps what it saw in path,
    for the record. This app does not ask the person before it opens a
    link, so there is nothing to choose."""
    def panel():
        targets = json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json"))
        return next((t["url"] for t in targets if t["id"] not in targets_before and t["url"].startswith("http")), "")

    seen = {"step": step, "time": pressed_at, "asked": False}
    deadline = time.time() + 15
    while time.time() < deadline and opened_count() <= before:
        shown = panel()
        if shown:
            seen["shown"] = shown
            break
        time.sleep(0.1)
    if "shown" not in seen and opened_count() <= before and external_opens() > externals_before:
        # Where the app then takes an http link, the container does not see.
        seen["handed"] = True
    if picture:
        picture()
    with open(path, "w", encoding="utf-8") as out:
        out.write(json.dumps(seen) + "\n")


def asked(since):
    """The first question that the server asked since a time, with the
    app's answer once it gave one, or None: the binary reads the traffic."""
    return json.loads(subprocess.run([CT, "question", "-since", since], capture_output=True, text=True, check=True).stdout)


def follow_question(page, path, step, sent_at, question, before):
    """After the message that has the model call: when the server asks the
    person a question, whether the app shows it, and the scenario's answer in
    the app's own form. Keeps what it saw in path, for the record, and a
    picture of the form beside it."""
    def ended():
        return done_count() > before

    def wait(check, seconds):
        deadline = time.time() + seconds
        while time.time() < deadline:
            found = check()
            if found:
                return found
            time.sleep(0.2)
        return None

    def button(answer):
        return find(page, "question-" + answer).filter(visible=True).last

    def shows():
        return any(button(answer).count() for answer in ("accept", "decline", "cancel"))

    seen = {"step": step, "time": sent_at, "shown": False}
    wait(lambda: asked(sent_at) or ended(), 90)
    wanted = asked(sent_at)
    if wanted:
        wait(lambda: shows() or asked(sent_at)["answer"] or ended(), 30)
        seen["shown"] = shows()
        if seen["shown"]:
            try:
                window_shot(page, path.removesuffix(".json") + ".png")
                values = question.get("values") or {}
                for field in wanted["fields"]:
                    if field["name"] not in values:
                        continue
                    value = values[field["name"]]
                    if field["type"] == "boolean":
                        choices = page.get_by_role("group", name=field["title"], exact=True)
                        choices.get_by_role("radio", name="Yes" if value else "No", exact=True).check(timeout=5000, force=True)
                    else:
                        page.get_by_role("textbox", name=field["title"], exact=True).fill(str(value), timeout=5000)
                if button(question["answer"]).count():
                    button(question["answer"]).click(timeout=10000)
                    seen["chose"] = question["answer"]

                    def answered():
                        # Once the page is open, the app asks to go on.
                        if question["answer"] == "accept" and find(page, "question-continue").filter(visible=True).count():
                            find(page, "question-continue").filter(visible=True).last.click(timeout=5000)
                        return asked(sent_at)["answer"] or ended()
                    wait(answered, 15)
            except Exception as error:  # noqa: BLE001 - the record says it was not answered
                seen["why"] = f"the driver could not answer {question['answer']}: {str(error).splitlines()[0]}"
    with open(path, "w", encoding="utf-8") as out:
        out.write(json.dumps(seen) + "\n")
    log("question", question["answer"] + ":", json.dumps(seen))
    if seen["shown"] and "chose" not in seen and "why" not in seen:
        # The call then stays open for as long as the app waits.
        raise RuntimeError(f"the client's question has no way to {question['answer']}")


def press_picture(page, windows_before, targets_before, externals_before, windows, pressed, stem, step):
    """Keeps a picture of the app's window once a press has had its effect:
    stem.png, the whole window at device pixels, and stem.json, the press's
    button and what happened. The app opens a link, or a view in full screen,
    in a page of its own beside the conversation, which can take seconds to
    load, so the driver first waits up to 5 s for a new target of the app's
    debugging port. Then the press has had its effect when the window stops
    changing (settled_picture). When the press opened a window of its own,
    the picture is of that window. A picture that cannot be taken costs the
    picture, never the run."""
    try:
        new_target = True
        try:
            until("a page that the press opened",
                  lambda: any(t["id"] not in targets_before for t in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json"))),
                  5, 0.2)
        except TimeoutError:
            new_target = False  # a press that opens nothing, such as a view's message
        handed = not new_target and external_opens() > externals_before
        opened = [w for w in windows() if w not in windows_before]
        shown = opened[-1] if opened else page
        said = settled_picture(lambda: shown.screenshot(), stem + ".png")
        if opened and said.startswith("written"):
            said += "; of the window that the press opened"
        elif said.startswith("written"):
            # What a press adds to the conversation, such as a view's message,
            # lands below the view, where the app shows a button to scroll
            # down rather than scrolling. The picture then follows the
            # conversation to its end, as a person who presses the button.
            try:
                scrolled = find(page, "conversation").first.evaluate(TO_THE_END)
            except Exception:  # noqa: BLE001 - the picture as it was
                scrolled = 0
            if scrolled:
                said = settled_picture(lambda: shown.screenshot(), stem + ".png")
                if said.startswith("written"):
                    said += "; the conversation scrolled to its end"
        if handed and said.startswith("written"):
            # The app's log says it opened a link outside its window, where
            # this picture does not reach.
            said += "; the app's log says it opened the link outside its window"
    except Exception as error:  # noqa: BLE001 - the picture is for people
        said = "no picture: " + (str(error).splitlines()[0] if str(error) else type(error).__name__)
    with open(stem + ".json", "w") as out:
        json.dump({"step": step + 1, "button": pressed["button"], "picture": pressed["picture"], "said": said}, out)
        out.write("\n")
    log(f"picture {pressed['picture']}: {said}")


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
    # The server under test: `clienttests serve` for a stdio server, or the
    # harness's proxy for an HTTP one, as /opt/clienttests/server.json says.
    served = {"type": "stdio"}
    if os.path.exists("/opt/clienttests/server.json"):
        served = json.load(open("/opt/clienttests/server.json"))
    if served["type"] == "http":
        server = f'url = "{served["url"]}"'
    else:
        server = f'command = "{CT}"\nargs = ["serve"]'
    with open(f"{HOME}/.codex/config.toml", "w") as config:
        config.write(f'''model = "gpt-6-sol"
model_provider = "scripted"
approval_policy = {{ granular = {{ sandbox_approval = false, rules = false, mcp_elicitations = true, request_permissions = false, skill_approval = false }} }}
web_search = "disabled"

[model_providers.scripted]
name = "Scripted model"
base_url = "http://127.0.0.1:18080/v1"
wire_api = "responses"
env_key = "SCRIPTED_KEY"
requires_openai_auth = false

[mcp_servers.{SERVER}]
{server}
default_tools_approval_mode = "approve"
''')
    env = dict(os.environ, HOME=HOME, SCRIPTED_KEY="placeholder", DISPLAY=":99")
    model_err = open("/out/model.err", "w")
    subprocess.Popen([CT, "model", "-addr", "127.0.0.1:18080", "-server", SERVER, "-config", "/opt/clienttests/clienttests.json", "-log", "/out/model.jsonl"], stderr=model_err)
    # Two device pixels to a CSS pixel, on a screen twice 1400x900, so the
    # window keeps its size in CSS pixels and a view's image is sharp. The
    # screenshots of the whole window stay at CSS pixels.
    subprocess.Popen(["Xvfb", ":99", "-screen", "0", "2800x1800x24", "-nolisten", "tcp"], stderr=subprocess.DEVNULL)
    until("the display", lambda: os.path.exists("/tmp/.X11-unix/X99"), 10, 0.2)
    bus = subprocess.run(["dbus-launch", "--sh-syntax"], capture_output=True, text=True, env=env).stdout
    for name, value in re.findall(r"(\w+)='([^']*)'", bus):
        env[name] = value
    app_log = open("/out/app.log", "w")
    subprocess.Popen([CHATGPT, "--no-sandbox", f"--remote-debugging-port={PORT}", "--force-device-scale-factor=2"],
                     env=env, stdout=app_log, stderr=app_log)

    version = VERSION
    account("init", "-client", "codex", "-version", version, "-mode", "custom Responses provider, signed out, scripted model")

    until("the debugging port", lambda: urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json/version").status == 200, 120)
    # Connected before its window exists, Playwright does not see it appear:
    # wait for the window among the targets first.
    until("the app's window", lambda: any(t["type"] == "page" and t["url"].startswith("app://")
                                          for t in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json"))), 180)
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

            def windows():
                return [p for context in browser.contexts for p in context.pages]
            page = app_page()
            if CALIBRATE:
                os.makedirs("/out/calibrate", exist_ok=True)
            # A fresh profile asks a few things first: answer and skip. The
            # app has started when its window shows the first question, or
            # the composer when it asks nothing. Each answer brings the next
            # question, and the last one the composer, so the driver waits
            # for whichever shows and never for a fixed time (ADR-006).
            asked = LAYOUT["onboarding"]
            at = 0
            while at < len(asked):
                shown = step(page, "the first-run questions or the composer show",
                             lambda at=at: first_run_shows(page, asked[at:], 180 if at == 0 else 60))
                if shown is None or shown[0] == "composer":
                    break
                for skipped in asked[at:at + shown[1]]:
                    log("onboarding:", skipped["name"], "not shown")
                at += shown[1]
                choice = asked[at]
                target = by_role(page, choice).first

                def answer(target=target, choice=choice):
                    if choice["role"] == "radio":
                        # The radio is there for screen readers; the circle
                        # drawn over it takes the pointer, so it is checked
                        # directly.
                        target.check(force=True, timeout=10000)
                    else:
                        target.click(timeout=10000)
                        # The app took the answer when the button left, or
                        # no longer takes a press.
                        until(f"the question {choice['name']} to leave",
                              lambda: not (target.is_visible() and target.is_enabled()), 60, 0.1)
                step(page, f"answer the first-run question {choice['name']}", answer)
                at += 1
            for skipped in asked[at:]:
                log("onboarding:", skipped["name"], "not shown")
            composer = find(page, "composer").first
            step(page, "the composer shows", lambda: until("the composer", composer.is_visible, 60))
            # A prompt sent before the MCP server is ready fails with "is not a
            # function": wait for the server the app starts to list its tools.
            listed = subprocess.run([CT, "wait", "-method", "tools/list", "-timeout", "90s"], capture_output=True)
            if listed.returncode != 0:
                raise RuntimeError("the app never listed the server's tools")
            window_shot(page, "/out/00-home.png")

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
                        def new_chat():
                            find(page, "new-chat").first.click()
                            # The new chat is there when the app has taken
                            # the last chat's conversation away and shows a
                            # composer. The app starts the chat's thread, and
                            # the server for it, only with the first message,
                            # so nothing else happens to wait on.
                            until("the last chat's conversation to leave and a composer to show",
                                  lambda: not find(page, "conversation").first.is_visible()
                                  and find(page, "composer").filter(visible=True).count() > 0, 60, 0.1)
                        step(page, "start a new chat", new_chat)
                    first = False
                    for scripted in scenario["steps"]:
                        if scripted.get("say"):
                            message = scripted["say"]
                            before = done_count()
                            since = now()

                            def type_message(message=message):
                                composer = find(page, "composer").filter(visible=True).first
                                try:
                                    composer.click(timeout=10000)
                                except Exception as error:  # noqa: BLE001 - said, then typed into anyway
                                    log("the composer took no click:", " | ".join(str(error).splitlines())[:2000])
                                    window_shot(page, f"/out/{scenario['name']}-composer.png")
                                    composer.focus(timeout=10000)
                                # What a view put in the box is not the person's.
                                page.keyboard.press("Control+A")
                                page.keyboard.press("Delete")
                                page.keyboard.type(message)
                                page.keyboard.press("Enter")
                            step(page, "send a message", type_message)
                            question = (scripted.get("call") or {}).get("question")
                            if question:
                                place = scenario["steps"].index(scripted) + 1
                                follow_question(page, f"/out/{scenario['name']}-chat.question-{place}.json", place, since, question, before)
                            answered = subprocess.run([CT, "wait", "-log", "/out/model.jsonl", "-done", str(before + 1), "-timeout", "90s"],
                                                      capture_output=True)
                            if answered.returncode != 0:
                                raise TimeoutError(f"timed out waiting for the answer to {message}")
                        elif scripted.get("prompt"):
                            # Codex has no way to run a server's prompt.
                            place = scenario["steps"].index(scripted) + 1
                            with open(f"/out/{scenario['name']}-chat.prompt-{place}.json", "w") as kept:
                                kept.write(json.dumps({"step": place, "time": now(), "ran": False}) + "\n")
                        elif scripted.get("attach"):
                            # Codex offers a person no resources of a server's.
                            place = scenario["steps"].index(scripted) + 1
                            with open(f"/out/{scenario['name']}-chat.attach-{place}.json", "w") as kept:
                                kept.write(json.dumps({"step": place, "time": now(), "ran": False}) + "\n")
                        elif scripted.get("press"):
                            since = now()
                            windows_before = set(windows())
                            pages_before = {t["id"] for t in json.load(urllib.request.urlopen(f"http://127.0.0.1:{PORT}/json"))}
                            externals_before = external_opens()
                            opened_before = opened_count()
                            try:
                                press(scripted["press"], targets_before)
                            except RuntimeError:
                                status = "failed"
                                raise
                            place = scenario["steps"].index(scripted)

                            def picture(pressed=scripted["press"], place=place, before=(windows_before, pages_before, externals_before)):
                                press_picture(page, *before, windows, pressed,
                                              f"/out/{scenario['name']}-chat.picture-{pressed['picture']}", place)
                            pictured = picture if scripted["press"].get("picture") else None
                            if scripted["press"].get("link"):
                                follow_link(f"/out/{scenario['name']}-chat.link-{place + 1}.json", place + 1, since, opened_before, pages_before, externals_before, pictured)
                            elif pictured:
                                pictured()
                        elif scripted.get("await_view_call"):
                            awaited = scripted["await_view_call"]
                            waited = subprocess.run([CT, "wait", "-view-call", awaited["tool"], "-argument", awaited.get("argument", ""),
                                                     "-since", since, "-timeout", "90s"], capture_output=True)
                            if waited.returncode != 0:
                                raise RuntimeError(waited.stderr.decode(errors="replace").strip().removeprefix("clienttests: "))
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
                except LayoutDrift:
                    raise  # stops the run, naming the step
                except Exception as error:  # noqa: BLE001 - recorded, not raised
                    if status == "answered":
                        status = "timeout"
                    note = str(error).splitlines()[0][:300]
                window_shot(page, f"/out/{scenario['name']}-chat.png")
                drawn = [text for text in view_texts() if text not in before_views]
                with open(f"/out/{scenario['name']}-chat.view.txt", "w") as view:
                    view.write("\n----\n".join(drawn))
                account("add", "-name", scenario["name"], "-surface", "chat", "-start", start, "-status", status, "-note", note)
                log(scenario["name"], status, note)
                # Whether the last view fits the width in sight, before its
                # image makes the page taller.
                if drawn:
                    try:
                        fit = view_fit(page, before_views)
                    except Exception as error:  # noqa: BLE001 - the record says it was not measured
                        fit = {"why": str(error).splitlines()[0] if str(error) else type(error).__name__}
                    with open(f"/out/{scenario['name']}-chat.view-fit.json", "w") as fit_file:
                        fit_file.write(json.dumps(fit) + "\n")
                    log(scenario["name"], "view fit:", json.dumps(fit))
                # The image of the last view, once the scenario has ended, so
                # nothing that taking it sets off counts in the record. It is
                # for people: a client that moved what frames it costs the
                # image, never the run.
                if drawn:
                    try:
                        imaged = view_image(page, f"/out/{scenario['name']}-chat.view.png")
                    except Exception as error:  # noqa: BLE001 - no image, the run goes on
                        imaged = "no image: " + (str(error).splitlines()[0] if str(error) else type(error).__name__)
                else:
                    imaged = "no image: no view drew text"
                # What the image holds or why there is none, for the report.
                with open(f"/out/{scenario['name']}-chat.view-image.txt", "w") as note_file:
                    note_file.write(imaged + "\n")
                log(scenario["name"], "view image:", imaged)
            browser.close()
    finally:
        runtime_record(version)


if __name__ == "__main__":
    try:
        main()
    except LayoutDrift as drift:
        log("FAILED", drift)
        sys.exit(1)
