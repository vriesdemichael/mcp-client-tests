#!/usr/bin/env python3
"""Finds, presses and reads Claude Desktop through the accessibility tree
(AT-SPI), the interface screen readers use. The app refuses a debugging port,
but started with --force-renderer-accessibility it hands a screen reader every
element, the views' frames from other origins included.

    ui.py run SEQUENCE              a sequence of the layout file, each step checked
    ui.py say SURFACE MESSAGE       type a message in the surface's composer and send it
    ui.py press-target NAME         press the layout's target NAME if it is there (exit 1 if not)
    ui.py press-in-view BUTTON [TEXT]  press a button in the last view that shows TEXT
    ui.py views [SECONDS]           the text the conversation's views drew
    ui.py view-image FILE SURFACE   the image of the last view and its tool call, as drawn
    ui.py picture STEM BUTTON NAME STEP  the window once a press has had its effect
    ui.py hold FILE                 stay with the app as a client, and write FILE once there
    ui.py note LABEL                with DRIVE=calibrate, the screenshot and tree now
    ui.py evidence STEM             STEM.png and STEM.atspi.txt
    ui.py dump FILE | find SPEC | wait SPEC [SECONDS] | press SPEC

The layout file is $LAYOUT. A SPEC on the command line is ROLE:NAME
(button:Continue) or a NAME; in the layout it is {"app", "role", "name"}. A
name starting with ~ is a regular expression. When several elements match, the
last counts: the newest message is the lowest.

Each step of a layout sequence names what to find (by role and name, or, as a
last resort, a screen position) and what must hold after it: an element there
or gone, or a line in a log. A step whose checkpoint fails stops the run with
"layout drift at: <step>", a screenshot and the tree (/out/drift-*). With
DRIVE=calibrate no step fails: each leaves its screenshot and tree in
/out/calibrate/, numbered, and steps.txt says what each found, for whoever
repairs the layout file.
"""
import datetime
import json
import os
import re
import shutil
import subprocess
import sys
import time

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi, GLib  # noqa: E402

APP = "claude-desktop"
WINDOW = "Claude"
OUT = os.environ.get("OUT", "/out")
CALIBRATE = os.environ.get("DRIVE", "") == "calibrate"
# Device pixels to a CSS pixel, as driver.sh starts the app.
SCALE = float(os.environ.get("SCALE", "1"))
ROLES = {
    "button": "push button",
    "toggle": "toggle button",
    "radio": "radio button",
    "check": "check box",
    "entry": "entry",
    "link": "link",
    "text": "static",
    "heading": "heading",
    "frame": "internal frame",
    "document": "document web",
    "item": "menu item",
    "dialog": "dialog",
}
# The actions that do what a click does, by preference.
ACTIONS = ["press", "click", "activate", "check", "jump", "open", "toggle", "uncheck", "doDefault"]
# Roles whose children are words on one line rather than lines of their own.
INLINE = {"static", "link", "image", "text", "superscript", "subscript", "mark", "content insertion", "content deletion"}
CLICKABLE = {"push button", "toggle button", "link", "menu item", "check box", "radio button"}


def layout():
    with open(os.environ["LAYOUT"], encoding="utf-8") as f:
        return json.load(f)


class Spec:
    def __init__(self, text=None, role=None, name=None, app=None):
        if text is not None:
            role, sep, name = text.partition(":")
            if not sep or (role not in ROLES and role not in ROLES.values()):
                role, name = None, text
        self.app = app
        self.role = ROLES.get(role, role) if role else None
        self.name = name or ""
        self.pattern = re.compile(self.name[1:]) if self.name.startswith("~") else None

    def matches(self, node):
        try:
            if self.role and node.get_role_name() != self.role:
                return False
            name = node.get_name() or ""
        except Exception:  # noqa: BLE001 - a node can go while we look
            return False
        if self.pattern:
            return bool(self.pattern.search(name))
        return name == self.name

    def root(self):
        """Where to look: the app's main window, or another application's
        windows, such as the folder dialog's portal."""
        if self.app:
            return application(self.app, 0)
        return main_window()

    def __str__(self):
        where = f" in {self.app}" if self.app else ""
        return f"{self.role or 'any'} {self.name!r}{where}"

    @staticmethod
    def of(value):
        if isinstance(value, dict):
            return Spec(role=value.get("role"), name=value.get("name"), app=value.get("app"))
        return Spec(value)


def application(name, timeout):
    deadline = time.time() + timeout
    while True:
        desktop = Atspi.get_desktop(0)
        for i in range(desktop.get_child_count()):
            try:
                node = desktop.get_child_at_index(i)
                if node is not None and node.get_name() == name:
                    return node
            except Exception:  # noqa: BLE001
                pass
        if time.time() >= deadline:
            return None
        time.sleep(1)


def main_window():
    """The window titled Claude; the app keeps a hidden second one."""
    root = application(APP, 60)
    if root is None:
        raise SystemExit(f"{APP} is not on the accessibility bus: was it started with --force-renderer-accessibility?")
    for frame in children(root):
        try:
            if frame.get_name() == WINDOW:
                return frame
        except Exception:  # noqa: BLE001
            pass
    return root


def children(node):
    try:
        count = node.get_child_count()
    except Exception:  # noqa: BLE001
        return []
    out = []
    for i in range(count):
        try:
            child = node.get_child_at_index(i)
        except Exception:  # noqa: BLE001
            continue
        if child is not None:
            out.append(child)
    return out


def walk(node, depth=0):
    yield node, depth
    if depth < 150:
        for child in children(node):
            yield from walk(child, depth + 1)


def role_of(node):
    try:
        return node.get_role_name()
    except Exception:  # noqa: BLE001
        return ""


def find(spec, root=None):
    root = root or spec.root()
    if root is None:
        return None
    found = [node for node, _ in walk(root) if spec.matches(node)]
    return found[-1] if found else None


def wait_for(spec, timeout):
    deadline = time.time() + timeout
    while True:
        node = find(spec)
        if node is not None:
            return node
        if time.time() >= deadline:
            return None
        time.sleep(0.5)


def extents(node):
    box = node.get_extents(Atspi.CoordType.SCREEN)
    return box.x, box.y, box.width, box.height


def centre(node):
    x, y, w, h = extents(node)
    return x + w // 2, y + h // 2


def xdotool(*args):
    subprocess.run(["xdotool", *[str(a) for a in args]], check=False)


def click_at(x, y):
    xdotool("mousemove", x, y, "click", "1")


def actions_of(node):
    try:
        action = node.get_action_iface()
        if action is None:
            return None, []
        return action, [action.get_action_name(i) for i in range(action.get_n_actions())]
    except Exception:  # noqa: BLE001
        return None, []


def act(node):
    """Does the node's own action, the one a click does; without one, clicks
    its centre. Says what it did."""
    action, names = actions_of(node)
    for wanted in ACTIONS:
        if wanted in names and action.do_action(names.index(wanted)):
            return wanted
    try:
        node.get_component_iface().scroll_to(Atspi.ScrollType.ANYWHERE)
    except Exception:  # noqa: BLE001
        pass
    x, y = centre(node)
    click_at(x, y)
    return f"a click at {x},{y}"


def select(node):
    """A tab or radio button: pressed only when it is not already on."""
    try:
        states = node.get_state_set()
        if states.contains(Atspi.StateType.CHECKED) or states.contains(Atspi.StateType.SELECTED):
            return "already on"
    except Exception:  # noqa: BLE001
        pass
    return act(node)


def focus(node):
    """Focuses an input; when it will not take focus, clicks it."""
    try:
        if node.get_component_iface().grab_focus():
            time.sleep(0.3)
            if node.get_state_set().contains(Atspi.StateType.FOCUSED):
                return "focus"
    except Exception:  # noqa: BLE001
        pass
    x, y = centre(node)
    click_at(x, y)
    return f"a click at {x},{y}"


# ---- reading


def node_text(node):
    try:
        text = node.get_text_iface()
        if text is not None:
            return text.get_text(0, text.get_character_count()).replace("￼", "")
    except Exception:  # noqa: BLE001
        pass
    return ""


def inline(node):
    """The words of a node that stands in a line. The app gives a run of
    text as a static node whose name is the text. It gives <strong>, <code>,
    <em>, <mark>, <time> and <abbr> as a static node too, without a name,
    whose text is the static node inside it, so a static node without a
    name is read from its children."""
    # A static node with a name is asked nothing more: every question to the
    # tree is one more that the app answers while it runs a scenario.
    if role_of(node) == "static":
        name = node.get_name() or ""
        if name:
            return name
    kids = children(node)
    if not kids:
        return node.get_name() or ""
    return "".join(inline(k) for k in kids)


def lines_of(node, out):
    """The text a page draws, a line per block, as a screen reader reads it."""
    role = role_of(node)
    try:
        name = node.get_name() or ""
    except Exception:  # noqa: BLE001
        return
    if role == "static":
        out.append(name or inline(node))
        return
    if role == "entry":
        out.append(node_text(node) or name)
        return
    kids = children(node)
    if not kids:
        if role in CLICKABLE and name:
            out.append(name)
        return
    if all(role_of(k) in INLINE for k in kids):
        out.append("".join(inline(k) for k in kids))
        return
    for kid in kids:
        lines_of(kid, out)


def views(root=None):
    """The views in the conversation, in order: each the innermost page inside
    a frame, since the app wraps a view's page in a proxy page of its own."""
    root = root or main_window()
    found = []
    for node, _ in walk(root):
        if role_of(node) != "document web" or not framed(node):
            continue
        if not any(role_of(n) == "document web" for n, d in walk(node) if d > 0):
            found.append(node)
    return found


def framed(node):
    parent = node.get_parent()
    while parent is not None:
        role = role_of(parent)
        if role == "internal frame":
            return True
        if role in ("frame", "application", ""):
            return False
        parent = parent.get_parent()
    return False


def view_text(view):
    out = []
    lines_of(view, out)
    return "\n".join(line.strip() for line in out if line.strip())


def read_views(timeout):
    """The views' text once each has drawn some, or what there is when the
    time is up; with no time, what there is now."""
    start = time.time()
    while True:
        texts = [view_text(v) for v in views()]
        if texts and all(texts):
            return texts
        if time.time() - start >= timeout:
            return texts
        time.sleep(1)


# ---- evidence


def dump_tree(path):
    lines = []
    desktop = Atspi.get_desktop(0)
    for root in children(desktop):
        for node, depth in walk(root):
            try:
                role = node.get_role_name()
                name = node.get_name() or ""
                line = "  " * depth + f"[{role}] {name!r}"
                text = node_text(node)
                if text and text != name and role != "document web":
                    line += f" text={text[:200]!r}"
                _, names = actions_of(node)
                useful = [n for n in names if n not in ("showContextMenu", "clickAncestor", "doDefault")]
                if useful:
                    line += " actions=" + ",".join(useful)
                states = node.get_state_set()
                for state, label in ((Atspi.StateType.CHECKED, "checked"), (Atspi.StateType.FOCUSED, "focused")):
                    if states.contains(state):
                        line += f" {label}"
                x, y, w, h = extents(node)
                line += f" @{x},{y} {w}x{h}"
            except Exception as e:  # noqa: BLE001
                line = "  " * depth + f"<gone: {e}>"
            lines.append(line)
    with open(path, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def screenshot(path):
    """The app's window, or the whole screen before there is one, at CSS
    pixels: the screen has SCALE device pixels to a CSS pixel, and is taller
    than the window, so that the window can grow for the image of a view
    (driver.sh)."""
    crop = []
    window = app_window()
    if window is not None:
        g = window[1]
        crop = ["-crop", f"{g['WIDTH']}x{g['HEIGHT']}+{g['X']}+{g['Y']}", "+repage"]
    subprocess.run(["import", "-window", "root", *crop, "-resize", f"{100 / SCALE:g}%", "-depth", "8", path], check=False, stderr=subprocess.DEVNULL)


# ---- the image of a view

VIEW_MARGIN = 12


def ancestor(node, spec):
    """The node's nearest ancestor that spec matches, inside the app's window."""
    return ancestor_and_child(node, spec)[0]


def ancestor_and_child(node, spec):
    """The node's nearest ancestor that spec matches, inside the app's window,
    and that ancestor's child that holds the node; (None, None) when no
    ancestor matches."""
    child, parent = node, node.get_parent()
    while parent is not None:
        if spec.matches(parent):
            return parent, child
        if role_of(parent) in ("frame", "application", ""):
            return None, None
        child, parent = parent, parent.get_parent()
    return None, None


def screen_pixels(node):
    """How many screen pixels one pixel of the node's extents is: the app's
    window as X sees it, over the app's page, the outermost document above
    the node, as the accessibility tree gives it. The tree gives a page's
    elements in screen pixels, but the window around them in CSS pixels, so
    the page is the one to compare."""
    page = None
    parent = node
    while parent is not None and role_of(parent) not in ("frame", "application", ""):
        if role_of(parent) == "document web":
            page = parent
        parent = parent.get_parent()
    try:
        _, _, width, _ = extents(page)
        shown = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", f"^{WINDOW}$", "getwindowgeometry", "--shell"],
                               capture_output=True, text=True, check=False).stdout
        widths = [int(w) for w in re.findall(r"^WIDTH=(\d+)$", shown, re.M)]
        if width > 0 and widths:
            return max(widths) / width
    except Exception:  # noqa: BLE001 - one pixel each, as without a scale
        pass
    return 1.0


def line_above(view, turn):
    """The line drawn just above the view in its turn, and the branch of the
    turn that holds the view: walking up from the view to the turn, the
    first element before the branch, among its siblings, that has a size,
    ends above the view and has text, such as the tool's name. (None, None) when there is none."""
    _, view_top, _, _ = extents(view)
    node = view
    while node is not None and not turn.matches(node):
        parent = node.get_parent()
        if parent is None or role_of(parent) in ("frame", "application", ""):
            return None, None
        try:
            index = node.get_index_in_parent()
        except Exception:  # noqa: BLE001 - gone while it was read
            return None, None
        for i in range(index - 1, -1, -1):
            try:
                sibling = parent.get_child_at_index(i)
                _, y, w, h = extents(sibling)
            except Exception:  # noqa: BLE001
                continue
            if w > 0 and h > 0 and y + h <= view_top + 1 and view_text(sibling):
                return sibling, node
        node = parent
    return None, None


def wheel_into_sight(boxes, ratio, area, stable, top_of, bottom_of):
    """Scrolls the conversation with the mouse wheel until the top of the
    area is in sight, below what top_of says is the top of the conversation
    in sight, as a person would scroll. The wheel turns
    over the middle of the last bound (the pane), above what bottom_of says is
    drawn over the conversation, and the pointer then leaves the window, so
    that nothing shows only because it is pointed at. Returns the boxes
    measured after, or None when the view kept moving."""
    px, py, pw, ph = boxes[-2]
    cx, cy = round((px + pw / 2) * ratio), round((py + min(ph, bottom_of(boxes) - py) / 2) * ratio)
    for _ in range(40):
        _, y1, _, _ = area(boxes)
        if y1 >= top_of(boxes):
            break
        xdotool("mousemove", cx, cy, "click", "4")
        boxes = stable()
        if boxes is None:
            break
    xdotool("mousemove", 0, 0)
    return stable() if boxes is not None else None


def app_window():
    """The app's main window on the X screen: its id and geometry, the
    largest visible window named Claude."""
    found = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", f"^{WINDOW}$"],
                           capture_output=True, text=True, check=False).stdout.split()
    best = None
    for wid in found:
        shown = subprocess.run(["xdotool", "getwindowgeometry", "--shell", wid], capture_output=True, text=True, check=False).stdout
        geometry = dict(re.findall(r"^(\w+)=(\d+)$", shown, re.M))
        if not all(k in geometry for k in ("X", "Y", "WIDTH", "HEIGHT")):
            continue
        g = {k: int(geometry[k]) for k in ("X", "Y", "WIDTH", "HEIGHT")}
        if best is None or g["WIDTH"] * g["HEIGHT"] > best[1]["WIDTH"] * best[1]["HEIGHT"]:
            best = (wid, g)
    return best


def cover_top(surface, ratio):
    """The top of the composer's card, which the app draws over the bottom
    of the conversation: the highest ancestor of the surface's composer (the
    layout's composer) that is no taller than a card. None when there is no
    composer."""
    spec = layout().get("composer", {}).get(surface)
    node = find(Spec.of(spec)) if spec else None
    if node is None:
        return None
    try:
        _, top, _, height = extents(node)
    except Exception:  # noqa: BLE001 - gone while it was read
        return None
    if height <= 0:
        return None
    card = 300 * SCALE / ratio
    parent = node.get_parent()
    while parent is not None and role_of(parent) not in ("frame", "application", ""):
        try:
            _, y, _, h = extents(parent)
        except Exception:  # noqa: BLE001
            break
        if h > card:
            break
        top = min(top, y)
        parent = parent.get_parent()
    return top


def view_image(path, surface):
    """Writes the image of the conversation's last view as the app drew it:
    from the line of the tool call just above the view down to the view's
    bottom, with a margin, inside the conversation and above the composer,
    which the app draws over the conversation's bottom. The turn and what
    bounds it are the view's ancestors that the layout's view-image names.
    When the conversation is too short for the line and the whole view, the
    window is made taller for the image and put back after. Returns what it
    wrote, or why it wrote no image."""
    conf = layout().get("view-image")
    if not conf:
        return "no image: the layout file has no view-image"
    drawn = [v for v in views() if view_text(v)]
    if not drawn:
        return "no image: no view drew text"
    view = drawn[-1]
    turn, part = ancestor_and_child(view, Spec.of(conf["turn"]))
    if turn is None:
        return f"no image: the view has no ancestor {Spec.of(conf['turn'])} (layout view-image turn)"
    # The line of the call is drawn just before the view's branch of the
    # turn. The turn can hold more before it, such as a notice of the app's,
    # which the image leaves out. Without such a line, the image starts at
    # the top of the part of the turn that holds the view.
    line, branch = line_above(view, Spec.of(conf["turn"]))
    if line is None:
        line, branch = part, part
    found = []
    for within in conf.get("within", []):
        node = ancestor(view, Spec.of(within))
        if node is None:
            return f"no image: the view has no ancestor {Spec.of(within)} (layout view-image within)"
        found.append(node)
    # What bounds the conversation in sight: the first of within and every
    # ancestor up to the last. Its scroller is one of them, below the
    # conversation's header, so the highest top and the lowest bottom among
    # them are what is in sight.
    bounds = found[:1]
    if found:
        parent = found[0].get_parent()
        while parent is not None and role_of(parent) not in ("frame", "application", ""):
            bounds.append(parent)
            if Spec.of(conf["within"][-1]).matches(parent):
                break
            parent = parent.get_parent()
    ratio = screen_pixels(view)
    # The margin is in CSS pixels; an extent's pixel is SCALE / ratio of one.
    margin = VIEW_MARGIN * SCALE / ratio

    def measure():
        cover = cover_top(surface, ratio)
        return [extents(view), extents(line), extents(branch)] + [extents(b) for b in bounds] + [(0, cover if cover is not None else 10 ** 9, 0, 0)]

    def stable():
        """Measures until two measures a moment apart agree, so a view that
        still moves after a scroll or a resize is not cut."""
        last = measure()
        deadline = time.time() + 10
        while time.time() < deadline:
            time.sleep(0.2)
            now = measure()
            if now == last:
                return now
            last = now
        return None

    def area(boxes):
        (vx, vy, vw, vh), (lx, ly, lw, lh), (bx, by, bw, bh) = boxes[:3]
        return min(vx, lx, bx), min(vy, ly) - margin, max(vx + vw, lx + lw, bx + bw), vy + vh + margin

    def top_of(boxes):
        return max([by for _, by, _, bh in boxes[3:-1] if bh > 0] + [0])

    def bottom_of(boxes):
        """The lowest point of the conversation that nothing is drawn over:
        the bottom of every bound, and the top of the composer's card."""
        return min([by + bh for _, by, _, bh in boxes[3:-1] if bh > 0] + [boxes[-1][1] - margin])

    def inside(boxes):
        _, y1, _, y2 = area(boxes)
        return y1 >= top_of(boxes) and y2 <= bottom_of(boxes)

    boxes = stable()
    if boxes is None or boxes[0][2] <= 0 or boxes[0][3] <= 0:
        return "no image: the view has no size, or kept moving"
    grown = None
    try:
        _, y1, _, y2 = area(boxes)
        # Tall enough for the whole conversation, when the screen has room:
        # then nothing below the view is out of sight, and the app draws no
        # button to scroll down over it.
        feed_height = boxes[3][3] if len(boxes) > 4 else 0
        need = max(y2 - y1, feed_height) - (bottom_of(boxes) - top_of(boxes))
        window = app_window() if need > 0 else None
        if window is not None:
            # Made taller for the image, and put back after, so the next
            # scenario runs in the window as before.
            wid, g = window
            screen = subprocess.run(["xdotool", "getdisplaygeometry"], capture_output=True, text=True, check=False).stdout.split()
            screen_height = int(screen[1]) if len(screen) == 2 else g["Y"] + g["HEIGHT"]
            height = min(g["HEIGHT"] + round(need * ratio) + round(300 * SCALE), screen_height)
            top = min(g["Y"], screen_height - height)
            grown = window
            xdotool("windowmove", wid, g["X"], top)
            xdotool("windowsize", wid, g["WIDTH"], height)
            boxes = stable()
            if boxes is None:
                return "no image: the view kept moving when the window grew"
        if not inside(boxes):
            boxes = wheel_into_sight(boxes, ratio, area, stable, top_of, bottom_of)
            if boxes is None:
                return "no image: the view kept moving after it was scrolled to"
        view_box, line_box = boxes[0], boxes[1]
        x1, y1, x2, y2 = area(boxes)
        x1, x2 = x1 - margin, x2 + margin
        for bx, by, bw, bh in boxes[3:-1]:
            if bw > 0:
                x1, x2 = max(x1, bx), min(x2, bx + bw)
        y1, y2 = max(y1, top_of(boxes)), min(y2, bottom_of(boxes))
        if x2 <= x1 or y2 <= y1:
            return "no image: the view is outside the conversation"
        whole = "/tmp/view-window.png"
        subprocess.run(["import", "-window", "root", whole], check=False, stderr=subprocess.DEVNULL)
        x, y, w, h = (round(v * ratio) for v in (x1, y1, x2 - x1, y2 - y1))
        cut = subprocess.run(["convert", whole, "-crop", f"{w}x{h}+{x}+{y}", "+repage", path], capture_output=True, text=True, check=False)
        if cut.returncode != 0:
            return f"no image: ImageMagick could not cut the image: {cut.stderr.strip()[:200]}"
        # What the image leaves out, said as it is, in CSS pixels.
        notes = []
        css = ratio / SCALE
        if y1 > line_box[1] + 1:
            notes.append("cut: the call's line is above the conversation's top")
        if y2 < view_box[1] + view_box[3] - 1:
            notes.append(f"cut: the conversation shows {round(max(0, y2 - view_box[1]) * css)} of the view's {round(view_box[3] * css)} px")
        return "written; " + "; ".join(notes) if notes else "written"
    finally:
        if grown is not None:
            wid, g = grown
            xdotool("windowsize", wid, g["WIDTH"], g["HEIGHT"])
            xdotool("windowmove", wid, g["X"], g["Y"])
            # Back at its size once the app's page is as tall as the window.
            deadline = time.time() + 10
            while time.time() < deadline:
                again = app_window()
                if again is not None and again[1]["HEIGHT"] == g["HEIGHT"]:
                    break
                time.sleep(0.2)
            stable()


def view_fit():
    """Whether the last view's content is in sight to the side, in CSS
    pixels: the width of the view's page, how much of it the app shows, and
    how far the view's content reaches. The accessibility tree gives no
    styles, so a part that reaches past what is shown counts only when every
    box around it in the view does too; a part inside a narrower box may be
    one that the box scrolls, and then it says that it cannot tell. The
    widths are read until two readings a moment apart agree. None when no
    view drew text. The binary judges them (ADR-009)."""
    drawn = [v for v in views() if view_text(v)]
    if not drawn:
        return None
    view = drawn[-1]
    css = screen_pixels(view) / SCALE
    bounds = [Spec.of(within) for within in (layout().get("view-image") or {}).get("within", [])]

    def measure():
        left, _, width, _ = extents(view)
        sight = left + width
        # What cuts a view off: each page that holds it, and what the layout
        # says bounds the conversation. Another element around it may be
        # narrower without cutting anything off.
        parent = view.get_parent()
        while parent is not None and role_of(parent) not in ("frame", "application", ""):
            if role_of(parent) in ("document web", "internal frame") or any(b.matches(parent) for b in bounds):
                x, _, w, _ = extents(parent)
                if w > 0:
                    sight = min(sight, x + w)
            parent = parent.get_parent()
        reach, boxed = left, left

        def follow(node, edge):
            nonlocal reach, boxed
            for child in children(node):
                try:
                    x, _, w, h = extents(child)
                except Exception:  # noqa: BLE001 - gone while it was read
                    continue
                below = list(children(child))
                if not below and w > 1 and h > 1:
                    boxed = max(boxed, x + w)
                    reach = max(reach, min(x + w, edge))
                follow(child, min(edge, x + w) if w > 1 else edge)
        follow(view, float("inf"))
        found = {"frame": round(width * css), "shown": max(0, round((sight - left) * css)), "reach": round((reach - left) * css)}
        if reach <= sight + 1 < boxed - 1:
            return {"why": f"a part of the view reaches {round((boxed - left) * css)} px, past the {found['shown']} px in sight, in a box that may scroll it"}
        return found

    last, deadline = measure(), time.time() + 10
    while time.time() < deadline:
        time.sleep(0.2)
        now = measure()
        if now == last:
            return now
        last = now
    return {"why": "the view's widths kept changing"}


def window_shot(path):
    """The app's window at device pixels, as the screen shows it; False when
    there is no window."""
    window = app_window()
    if window is None:
        return False
    g = window[1]
    done = subprocess.run(["import", "-window", "root", "-crop", f"{g['WIDTH']}x{g['HEIGHT']}+{g['X']}+{g['Y']}", "+repage", path],
                          check=False, stderr=subprocess.DEVNULL)
    return done.returncode == 0 and os.path.exists(path)


def changed(a, b):
    """How many pixels differ between two screenshots of the same size, or
    None when they cannot be compared."""
    done = subprocess.run(["compare", "-metric", "AE", a, b, "null:"], capture_output=True, text=True, check=False)
    try:
        return int(float(done.stderr.split()[0]))
    except (IndexError, ValueError):
        return None


# A caret that blinks in the composer changes about this many pixels; a
# press's effect changes far more.
CARET = 1000


def picture(stem, button, name, step):
    """Keeps a picture of the app's window once a press has had its effect:
    stem.png, the window at device pixels, and stem.json, the press's button
    and what happened. The press has had its effect when the window stops
    changing: five screenshots in a row, three tenths of a second apart,
    differ by no more than a blinking caret. After 15 s it keeps the last one and
    says the window was still changing. Returns what it did."""
    shots = []
    said = "no picture: the app has no window"
    deadline = time.time() + 15
    try:
        while time.time() < deadline:
            shot = f"/tmp/picture-{time.time():.3f}.png"
            if not window_shot(shot):
                break
            for old in shots[:-4]:
                if os.path.exists(old):
                    os.remove(old)
            shots = (shots + [shot])[-5:]
            if len(shots) == 5 and all(changed(shots[0], other) is not None and changed(shots[0], other) <= CARET for other in shots[1:]):
                shutil.copyfile(shots[4], stem + ".png")
                said = "written"
                break
            time.sleep(0.3)
        else:
            if shots:
                shutil.copyfile(shots[-1], stem + ".png")
                said = "written; the window was still changing after 15 s"
    except Exception as error:  # noqa: BLE001 - the picture is for people
        said = "no picture: " + (str(error) or type(error).__name__)
    for shot in shots:
        if os.path.exists(shot):
            os.remove(shot)
    with open(stem + ".json", "w", encoding="utf-8") as f:
        f.write(json.dumps({"step": step, "button": button, "picture": name, "said": said}) + "\n")
    return said


def opened_count():
    """How many addresses the app has handed the system to open: the
    container's xdg-open keeps them (clients/open)."""
    try:
        with open(os.path.join(OUT, "opened.jsonl"), encoding="utf-8") as f:
            return sum(1 for line in f if line.strip())
    except OSError:
        return 0


def follow_link(path, step, pressed_at, before, choice, pictured):
    """After the press of a link: whether the app asks the person first, the
    picture of the press once it has asked or opened the link (pictured is
    picture's arguments, or none), and the choice, open or cancel, made in
    the app's question. Keeps what it saw in path, for the record."""
    question = Spec.of(layout()["link-question"])

    def wait(check, seconds):
        deadline = time.time() + seconds
        while time.time() < deadline:
            if check():
                return True
            time.sleep(0.2)
        return False

    wait(lambda: find(question) is not None or opened_count() > before, 15)
    asked = find(question)
    seen = {"step": step, "time": pressed_at, "asked": asked is not None}
    if pictured:
        print("picture", pictured[2] + ":", picture(*pictured), file=sys.stderr)
    if asked is not None:
        def press(chosen):
            """Presses the choice. The app takes no press of Open link in the
            first moment that it shows the question, so the driver presses
            again while the question stays (docs/assumptions.md). A press
            that the app took closes it, so a link is not opened twice."""
            spec = Spec.of(layout()["link-" + chosen])
            for _ in range(5):
                stays = find(question)
                if stays is None:
                    return True
                button = find(spec, stays)
                if button is None:
                    raise RuntimeError(f"{spec} not found")
                act(button)
                if wait(lambda: find(question) is None, 3):
                    return True
            return False

        try:
            closed = press(choice)
            seen["chose"] = choice
            if not closed:
                seen["why"] = f"the app's question stayed after {choice}"
                # Over the window, it would take every later step with it.
                if choice != "cancel":
                    seen["why"] += ", and the driver " + ("closed it with cancel" if press("cancel") else "could not close it")
            elif choice == "open":
                wait(lambda: opened_count() > before, 10)
        except Exception as error:  # noqa: BLE001 - the record says it was not chosen
            seen["why"] = f"the driver could not choose {choice}: {error}"
    with open(path, "w", encoding="utf-8") as f:
        f.write(json.dumps(seen) + "\n")
    return seen


def asked_question(since):
    """The first question that the server asked since a time, with the
    app's answer once it gave one, or None: the binary reads the traffic."""
    return json.loads(subprocess.run(["clienttests", "question", "-since", since], capture_output=True, text=True, check=True).stdout)


def windows():
    """The windows of the app in sight that the window manager keeps, which
    are the ones a person can close. A tooltip or a menu is a window too, and
    the window manager puts it on no desktop."""
    found = subprocess.run(["xdotool", "search", "--onlyvisible", "--class", "claude"], capture_output=True, text=True, check=False).stdout.split()
    return [w for w in found if subprocess.run(["xdotool", "get_desktop_for_window", w], capture_output=True, check=False).returncode == 0]


def follow_question(path, step, sent_at, question, before, windows_before):
    """After the message that has the model call: when the server asks the
    person a question, whether the app shows it. The app asks in a window of
    the system's, which is not in the accessibility tree, so the driver finds
    no button in it (ADR-007). It can only close the window, as a person
    does with the window's own close button, which the app answers with
    decline. For another answer it says that it could not give it, and closes
    the window all the same, because the app waits two minutes for an answer.
    Keeps what it saw in path, for the record, and a picture beside it."""
    def ended():
        return subprocess.run(["clienttests", "wait", "-log", os.path.join(OUT, "model.jsonl"), "-done", str(before + 1), "-timeout", "0s"],
                              capture_output=True, check=False).returncode == 0

    def wait(check, seconds):
        deadline = time.time() + seconds
        while time.time() < deadline:
            found = check()
            if found:
                return found
            time.sleep(0.3)
        return None

    def asks_or_ends():
        # The Code tab asks before a tool's first call: Always allow.
        approve = find(Spec.of(layout()["approve"]))
        if approve is not None:
            act(approve)
        return asked_question(sent_at) or ended()

    def opened():
        return [w for w in windows() if w not in windows_before]

    seen = {"step": step, "time": sent_at, "shown": False}
    spy = subprocess.Popen(["sh", "/harness/claude-desktop/spy.sh", path.removesuffix(".json")]) if "sign_url" in path else None
    wait(asks_or_ends, 90)
    if asked_question(sent_at):
        wait(lambda: opened() or asked_question(sent_at)["answer"] or ended(), 30)
        asking = opened()
        if not asking and "sign_url" in path:
            subprocess.run(["import", "-window", "root", "-resize", "40%", path.removesuffix(".json") + ".root.png"], check=False)
        if asking:
            seen["shown"] = True
            screenshot(path.removesuffix(".json") + ".png")
            # The window can lose the key while it opens: pressed again while
            # the window stays (docs/assumptions.md).
            closed = False
            for _ in range(5):
                for window in opened():
                    xdotool("windowactivate", window)
                    xdotool("key", "alt+F4")  # the window manager's own way to close a window
                closed = bool(wait(lambda: not opened(), 3))
                if closed:
                    break
            if not closed:
                seen["why"] = "the window in which the app asks stayed, closed five times"
            elif question["answer"] == "decline":
                seen["chose"] = "decline"
            else:
                seen["why"] = "the app asks in a window of the system's, whose buttons are not in the accessibility tree, so the driver closed it"
            wait(lambda: asked_question(sent_at)["answer"] or ended(), 15)
    if spy:
        spy.terminate()
    with open(path, "w", encoding="utf-8") as out:
        out.write(json.dumps(seen) + "\n")
    return seen


def evidence(stem):
    screenshot(stem + ".png")
    try:
        dump_tree(stem + ".atspi.txt")
    except Exception as e:  # noqa: BLE001
        with open(stem + ".atspi.txt", "w", encoding="utf-8") as f:
            f.write(f"no tree: {e}\n")


def note(label, what=""):
    """With DRIVE=calibrate, the screenshot and tree now, numbered across the
    driver's calls, and a line in steps.txt."""
    if not CALIBRATE:
        return
    folder = os.path.join(OUT, "calibrate")
    os.makedirs(folder, exist_ok=True)
    counter = os.path.join(folder, ".count")
    try:
        with open(counter, encoding="utf-8") as f:
            n = int(f.read().strip() or 0)
    except OSError:
        n = 0
    with open(counter, "w", encoding="utf-8") as f:
        f.write(str(n + 1))
    slug = re.sub(r"[^a-z0-9]+", "-", label.lower()).strip("-")[:60]
    stem = f"{n:02d}-{slug}"
    evidence(os.path.join(folder, stem))
    with open(os.path.join(folder, "steps.txt"), "a", encoding="utf-8") as f:
        f.write(f"{stem}\t{label}\t{what}\n")


# ---- layout


class Drift(Exception):
    pass


def checkpoint(then, timeout):
    """Whether what a step promises holds within the time, and what it is."""
    if not then:
        return True, "nothing to check"
    if "visible" in then:
        spec = Spec.of(then["visible"])
        return wait_for(spec, timeout) is not None, f"{spec} is there"
    if "gone" in then:
        spec = Spec.of(then["gone"])
        deadline = time.time() + timeout
        while find(spec) is not None:
            if time.time() >= deadline:
                return False, f"{spec} is gone"
            time.sleep(0.5)
        return True, f"{spec} is gone"
    if "log" in then:
        path, pattern = os.path.expanduser(then["log"]["file"]), re.compile(then["log"]["match"])
        deadline = time.time() + timeout
        while True:
            try:
                with open(path, encoding="utf-8", errors="replace") as f:
                    if pattern.search(f.read()):
                        return True, f"{path} says {pattern.pattern}"
            except OSError:
                pass
            if time.time() >= deadline:
                return False, f"{path} says {pattern.pattern}"
            time.sleep(0.5)
    raise SystemExit(f"unknown checkpoint {then}")


def do_step(step):
    timeout = step.get("timeout", 20)
    deadline = time.time() + timeout
    target = step.get("find")
    done = "nothing"
    if target is not None and "position" in target:
        # A position is on the layout's 1400x900 screen, SCALE times smaller
        # than the screen's pixels.
        x, y = target["position"]
        click_at(round(x * SCALE), round(y * SCALE))
        done = f"a click at {x},{y}, by position"
    elif target is not None:
        spec = Spec.of(target)
        node = wait_for(spec, timeout)
        if node is None:
            if step.get("optional"):
                return f"{spec} not there, optional"
            raise Drift(f"{spec} not found")
        how = {"focus": focus, "select": select}.get(step.get("do", "press"), act)
        done = how(node) + f" on {spec}"
        # A dialog can show its button before the button answers: while the
        # checkpoint does not hold and the button is still there, press again.
        deadline = time.time() + timeout
        presses = 1
        while "then" in step and "type" not in step and "keys" not in step and time.time() < deadline:
            ok, _ = checkpoint(step["then"], 3)
            if ok:
                break
            node = find(spec)
            if node is None:
                break
            how(node)
            presses += 1
        if presses > 1:
            done += f", {presses} times"
    if "type" in step:
        xdotool("type", "--delay", "50", step["type"])
    if "keys" in step:
        xdotool("key", *step["keys"].split())
    ok, what = checkpoint(step.get("then"), max(3, deadline - time.time()))
    if not ok:
        raise Drift(f"after {done}, expected {what}")
    return f"{done}; {what}"


def run_sequence(sequence):
    for step in layout()["sequences"][sequence]:
        label = step["name"]
        try:
            what = do_step(step)
            print(f"{label}: {what}", file=sys.stderr)
            note(label, "ok: " + what)
        except Drift as drift:
            if CALIBRATE:
                note(label, f"DRIFT: {drift}")
                continue
            evidence(os.path.join(OUT, f"drift-{sequence}"))
            print(f"layout drift at: {label} ({drift}); see drift-{sequence}.png and drift-{sequence}.atspi.txt", file=sys.stderr)
            print(f"layout drift at: {label}")
            return 3
    return 0


# ---- the composer and the views


def say(surface, message):
    """Types a message into the surface's composer and sends it with Return."""
    spec = Spec.of(layout()["composer"][surface])
    node = wait_for(spec, 20)
    if node is None:
        if CALIBRATE:
            note(f"{surface} composer", f"DRIFT: {spec} not found")
            return 0
        evidence(os.path.join(OUT, f"drift-composer-{surface}"))
        print(f"layout drift at: the {surface} composer ({spec} not found)")
        return 3
    focus(node)
    held = composer_text(spec)
    if held:
        # A view's ui/message lands here, unsent: the person's message
        # replaces it, as it would if they cleared the box first.
        print(f"the {surface} composer held {held!r}; cleared it for the message", file=sys.stderr)
        note(f"{surface} composer held text", held)
        # For the record: a view's message that waited here was a draft.
        with open(os.path.join(OUT, "composer.jsonl"), "a", encoding="utf-8") as log:
            log.write(json.dumps({"time": datetime.datetime.now(datetime.timezone.utc).isoformat(), "surface": surface, "text": held}) + "\n")
        xdotool("key", "ctrl+a", "BackSpace")
    xdotool("type", "--delay", "40", message)
    time.sleep(0.3)
    typed = composer_text(spec)
    if typed != message:
        # xdotool has dropped characters before: type it once more rather
        # than send another message.
        print(f"the composer holds {typed!r}, not the message; typing it again", file=sys.stderr)
        xdotool("key", "ctrl+a", "BackSpace")
        xdotool("type", "--delay", "80", message)
        time.sleep(0.3)
    xdotool("key", "Return")
    return 0


def composer_text(spec):
    """What the composer holds: its paragraphs' text, since its own text is
    only placeholders for them."""
    node = find(spec)
    if node is None:
        return ""
    parts = [n.get_name() or "" for n, depth in walk(node) if depth > 0 and role_of(n) == "static"]
    return "".join(parts).strip() or node_text(node).strip()


def pressable(node):
    """Whether a press of the node lands on it: it has an action a click does,
    or it is on screen with a size. A view changing display mode leaves a copy
    whose buttons have neither, and a click at their centre lands at 0,0."""
    _, names = actions_of(node)
    if any(wanted in names for wanted in ACTIONS):
        return True
    try:
        showing = node.get_state_set().contains(Atspi.StateType.SHOWING)
        _, _, w, h = extents(node)
    except Exception:  # noqa: BLE001 - gone while it was read
        return False
    return showing and w > 0 and h > 0


def press_in_view(button, text, timeout=20):
    """Presses a button, by its accessible name, inside the latest view that
    shows text (any view when text is empty) and has it pressable, once one
    has."""
    spec = Spec(button)
    deadline = time.time() + timeout
    while True:
        candidates = [v for v in views() if not text or text in view_text(v)]
        for view in reversed(candidates):
            node = find(spec, view)
            if node is not None and pressable(node):
                return act(node)
        if time.time() >= deadline:
            return None
        time.sleep(0.5)


def hold(ready):
    """Stays with the app as an accessibility client until it is killed, and
    writes ready once it is one. The app's accessibility bridge counts as its
    clients the processes that asked it something, and takes its listeners
    away when the last one leaves the bus. The other commands each come and
    go as a client, so without this one the app loses its last client every
    time one ends, and the app's main process crashes when it handles a key
    at that moment. It waits for the app as long as it takes: the driver has
    the deadline."""
    while application(APP, 60) is None:
        pass
    window = main_window()
    window.get_name()
    window.get_child_count()
    with open(ready, "w", encoding="utf-8") as f:
        f.write("held\n")
    # Reads what the bus sends this client, and does nothing with it.
    GLib.MainLoop().run()


def main(argv):
    if len(argv) < 2:
        print(__doc__, file=sys.stderr)
        return 2
    command, args = argv[1], argv[2:]
    if command == "run":
        return run_sequence(args[0])
    if command == "say":
        return say(args[0], args[1])
    if command == "press-target":
        spec = Spec.of(layout()[args[0]])
        node = find(spec)
        if node is None:
            return 1
        print(f"{act(node)} on {spec}")
        return 0
    if command == "press-in-view":
        done = press_in_view(args[0], args[1] if len(args) > 1 else "")
        if done is None:
            return 1
        print(done)
        return 0
    if command == "views":
        texts = read_views(float(args[0]) if args else 20)
        print("\n\n".join(texts))
        return 0 if texts and all(texts) else 1
    if command == "view-image":
        # The image is for people: whatever stops it costs the image, never
        # the run, so this always exits 0 and says what it did.
        try:
            why = view_image(args[0], args[1] if len(args) > 1 else "chat")
        except Exception as error:  # noqa: BLE001
            why = "no image: " + (str(error) or type(error).__name__)
        print(why)
        return 0
    if command == "view-fit":
        try:
            fit = view_fit()
        except Exception as error:  # noqa: BLE001 - the record says it was not measured
            fit = {"why": str(error) or type(error).__name__}
        if fit is not None:
            print(json.dumps(fit))
        return 0
    if command == "note":
        note(args[0], args[1] if len(args) > 1 else "")
        return 0
    if command == "picture":
        print(picture(args[0], args[1], args[2], int(args[3])))
        return 0
    if command == "opened":
        print(opened_count())
        return 0
    if command == "link":
        path, step, pressed_at, before, choice, button, name, stem = args
        pictured = (stem, button, name, int(step)) if name else None
        print(json.dumps(follow_link(path, int(step), pressed_at, int(before), choice, pictured)))
        return 0
    if command == "question":
        path, step, sent_at, wanted, before, windows_before = args
        print(json.dumps(follow_question(path, int(step), sent_at, json.loads(wanted), int(before), set(windows_before.split()))))
        return 0
    if command == "windows":
        print(*windows())
        return 0
    if command == "hold":
        hold(args[0])
        return 0
    if command == "shot":
        screenshot(args[0])
        return 0
    if command == "evidence":
        evidence(args[0])
        return 0
    if command == "dump":
        dump_tree(args[0])
        return 0
    if command == "find":
        node = find(Spec(args[0]))
        if node is None:
            return 1
        print(*centre(node))
        return 0
    if command == "wait":
        return 0 if wait_for(Spec(args[0]), float(args[1]) if len(args) > 1 else 20) is not None else 1
    if command == "press":
        node = find(Spec(args[0]))
        if node is None:
            return 1
        print(act(node))
        return 0
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
