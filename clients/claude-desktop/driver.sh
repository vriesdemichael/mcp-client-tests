#!/bin/sh
# Drives Claude Desktop for the client tests, as tester: starts the scripted
# model, a display, an accessibility bus and the app, then runs each scenario
# in Chat and then in the Code tab, a conversation each.
#
# The app refuses a debugging port, but started with
# --force-renderer-accessibility it hands every element, the views' frames
# included, to the accessibility tree (AT-SPI), as it would to a screen
# reader. ui.py finds and presses elements there by role and name, presses
# buttons inside views, and reads the text each view drew. What to press in
# this release, and what must hold after each press, is in
# layout-<release>.json; a checkpoint that fails stops the run with "layout
# drift at: <step>", its screenshot and tree. Every wait for an answer is on
# the scripted model's log or the tap's, never on pixels.
#
# It decides nothing: it writes /out/driver.json (the account of what ran
# when), <scenario>-<surface>.view.txt (what the views drew), .png (the
# screen) and .view.png (the last view with its tool call, as drawn), and
# runtime.json (what the app downloaded as it ran). With DRIVE=calibrate it
# walks the same steps without failing and leaves a screenshot and the tree of
# each in /out/calibrate/, from which the layout file can be repaired.
set -u
CT=/usr/local/bin/clienttests
HERE=/harness/claude-desktop
SERVER=$(node -e 'console.log(require("/opt/clienttests/clienttests.json").server)')
# The app, where clienttests fetch unpacked its .deb, and the version fetched.
APP=$CLIENTTESTS_CLIENT_DIR/usr/lib/claude-desktop/claude-desktop
VERSION=$CLIENTTESTS_CLIENT_VERSION
# What divides a step's fields: no white space, so that read keeps an empty one.
SEPARATOR=$(printf '\037')
# SCALE device pixels to a CSS pixel, on a screen SCALE times 1400x2400, so
# the window keeps its size in CSS pixels and a view's image is sharp. The
# screen is taller than the window, so that the window can grow for the image
# of a view (ui.py view-image). Screenshots are of the window, at CSS pixels.
export DISPLAY=:99 OUT=/out SCALE=2
LAYOUT=$HERE/layout-$VERSION.json
if [ ! -f "$LAYOUT" ]; then
  LAYOUT=$(ls $HERE/layout-*.json | sort -V | tail -1)
  echo "no layout for $VERSION: trying $(basename "$LAYOUT"); run with DRIVE=calibrate to make one" >&2
fi
export LAYOUT

$CT model -addr 127.0.0.1:18080 -server "$SERVER" -config /opt/clienttests/clienttests.json -log /out/model.jsonl 2>/out/model.err &
Xvfb :99 -screen 0 $((1400 * SCALE))x$((2400 * SCALE))x24 -nolisten tcp -noreset >/dev/null 2>&1 &
# The window manager, which the app's question in a window of the system's
# needs: it places the window, and closes it at a key. openbox ends at once
# when it cannot reach the display, whose socket is there before the display
# answers, so it starts once the display does, and the run goes on once it
# manages the display. -noreset: the display does not start anew when the
# program that asked leaves it.
i=0; until xdotool getdisplaygeometry >/dev/null 2>&1 || [ $i -ge 100 ]; do sleep 0.2; i=$((i+1)); done
managed() { xdotool get_desktop >/dev/null 2>&1; }
for start in 1 2 3; do
  openbox >>/out/openbox.log 2>&1 &
  wm=$!
  i=0; until managed || ! kill -0 $wm 2>/dev/null || [ $i -ge 50 ]; do sleep 0.2; i=$((i+1)); done
  managed && break
  echo "openbox did not manage the display, start $start (see openbox.log)" >&2
  kill $wm 2>/dev/null
done
# One session bus for the app, the keyring, the accessibility bus and ui.py.
eval "$(dbus-launch --sh-syntax)"
echo pw | gnome-keyring-daemon --unlock --components=secrets >/dev/null 2>&1
/usr/libexec/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
export ACCESSIBILITY_ENABLED=1
# The app, and how it ended when it ends before the run does: app.exit says
# its exit status and the time. The app's own crash handler leaves a
# minidump in its profile, which runtime copies to the run's folder.
(
  "$APP" --force-renderer-accessibility --force-device-scale-factor=$SCALE >/out/app.out 2>&1
  echo "Claude Desktop ended with status $? at $(date -u +%Y-%m-%dT%H:%M:%SZ); a status above 128 is 128 and the number of the signal that ended it" > /out/app.exit
) &

$CT account init -client claude-desktop -version "$VERSION" -mode "3P gateway mode, scripted Anthropic Messages"
$CT scenarios > /tmp/scenarios.tsv

ui() { python3 -W ignore $HERE/ui.py "$@" </dev/null; }
shot() { ui shot "/out/$1.png"; }
# How many turns the model ended (Done, or no tool offered): the binary reads its log
# (ADR-009).
done_count() { $CT wait -log /out/model.jsonl -done 0 -timeout 0s; }
now() { date -u +%Y-%m-%dT%H:%M:%S.%NZ; }

# runtime: what the app downloaded as it ran, which its pin does not fix.
runtime() {
  engine=$(ls "$HOME/.config/Claude-3p/claude-code" 2>/dev/null | sort -V | tail -1)
  printf '{\n  "claude-code-engine": "%s"\n}\n' "$engine" > /out/runtime.json
  cp "$HOME/.config/Claude-3p/logs/main.log" /out/app-main.log 2>/dev/null
  for dump in "$HOME"/.config/Claude-3p/Crashpad-log/*/*.dmp; do
    if [ -f "$dump" ]; then cp "$dump" "/out/app-crash-$(basename "$dump")"; fi
  done
}

# ended: how the app ended, when it has; 1 while it runs.
ended() { [ -s /out/app.exit ] && cat /out/app.exit; }

# abandon SURFACE NOTE: the run cannot go on; every scenario not yet run, in
# this surface and the ones after it, fails with the note.
abandon() {
  echo "$2" >&2
  started=$(now)
  case $1 in chat) left=chat,code ;; *) left=$1 ;; esac
  $CT account rest -surface "$left" -start "$started" -status failed -note "$2"
  runtime
  exit 1
}

# sequence NAME SURFACE: a sequence of the layout, or the end of the run.
sequence() {
  drift=$(ui run "$1") || abandon "$2" "$drift (see /out/drift-$1.png)"
}

# send SURFACE MESSAGE QUESTION: types the message, approves the call if the
# app asks, answers the server's question when the call gives one, and waits
# for the model to end its turn. 1 when the answer does not come.
send() {
  before=$(done_count)
  shown=$(ui windows)
  drift=$(ui say "$1" "$2") || abandon "$1" "$drift (see /out/drift-composer-$1.png)"
  if [ -n "$3" ]; then
    followed=$(ui question "/out/$scenario-$1.question-$step.json" "$step" "$since" "$3" "$before" "$shown")
    echo "question: $followed" >&2
  fi
  begun=$(date +%s)
  until $CT wait -log /out/model.jsonl -done $((before + 1)) -timeout 2s >/dev/null 2>&1; do
    # The Code tab asks before a tool's first call: Always allow.
    approved=$(ui press-target approve) && echo "approved: $approved" >&2
    # Without the app there is no answer to wait for.
    gone=$(ended) && abandon "$1" "$gone (see app.out, app-main.log and app-crash-*.dmp)"
    [ $(($(date +%s) - begun)) -ge 90 ] && return 1
  done
  return 0
}

# finish: the scenario's views, screenshot and account, once the server's
# traffic pauses, so the view's own calls belong to the scenario.
finish() {
  if ! $CT wait -quiet 2s -timeout 30s >/dev/null 2>&1 && [ "$status" = answered ]; then
    status=timeout; note="the server's traffic did not pause"
  fi
  # A view is drawn from the page the app read for it (ADR-006): the driver
  # waits for the views' text when the app read a page in this scenario, and
  # reads what there is when it read none.
  if $CT wait -method resources/read -since "$started" -timeout 0s >/dev/null 2>&1; then drawing=20; else drawing=0; fi
  ui views "$drawing" > "/out/$scenario-$surface.view.txt"
  shot "$scenario-$surface"
  ui note "$surface $scenario: done" "$status $note"
  $CT account add -name "$scenario" -surface "$surface" -start "$started" -status "$status" -note "$note"
  # Whether the last view fits the width in sight, before its image makes the
  # window taller.
  fit=$(ui view-fit)
  [ -z "$fit" ] || echo "$fit" > "/out/$scenario-$surface.view-fit.json"
  echo "$surface $scenario view fit: $fit" >&2
  # The image of the last view, with its tool call, as the app drew it: once
  # the scenario has ended, so nothing that taking it sets off counts in the
  # record. ui.py writes no image, and says why, when it cannot find the area.
  imaged=$(ui view-image "/out/$scenario-$surface.view.png" "$surface")
  echo "$imaged" > "/out/$scenario-$surface.view-image.txt"
  echo "$surface $scenario view image: $imaged" >&2
}

# run_surface SURFACE: each scenario in a conversation of its own.
run_surface() {
  surface=$1
  sequence "$surface" "$surface"
  shot "02-$surface-ready"
  scenario=""
  step=0
  while IFS="$SEPARATOR" read -r name kind first second third fourth; do
    if [ "$name" != "$scenario" ]; then
      if [ -n "$scenario" ]; then
        finish
        sequence "new-$surface" "$surface"
      fi
      scenario=$name; started=$(now); since=$started; status=answered; note=""; step=0
    fi
    step=$((step + 1))
    [ "$status" = answered ] || continue
    case $kind in
      say)
        since=$(now)
        send "$surface" "$first" "$second" || { status=timeout; note="no answer to $first"; }
        ui note "$surface $scenario: say" "$first"
        ;;
      prompt)
        # Neither Chat nor the Code tab has a way to run a server's prompt.
        printf '{"step":%d,"time":"%s","ran":false}\n' "$step" "$(now)" > "/out/$scenario-$surface.prompt-$step.json"
        ui note "$surface $scenario: prompt $first" "no way to run it"
        ;;
      attach)
        # Neither offers a person a server's resources.
        printf '{"step":%d,"time":"%s","ran":false}\n' "$step" "$(now)" > "/out/$scenario-$surface.attach-$step.json"
        ui note "$surface $scenario: attach $first" "no way to attach it"
        ;;
      press)
        # The app draws no view of a call that the server answered with an error.
        none=$($CT no-view -since "$started")
        if [ -n "$none" ]; then
          status=failed; note="${note:+$note; }cannot press $first: $none"
          continue
        fi
        since=$(now); opened=$(ui opened)
        if pressed=$(ui press-in-view "$first" "$second"); then
          echo "pressed $first: $pressed" >&2
          # A picture of the window once the press has had its effect.
          if [ -n "$fourth" ]; then
            followed=$(ui link "/out/$scenario-$surface.link-$step.json" "$step" "$since" "$opened" "$fourth" "$first" "$third" "/out/$scenario-$surface.picture-$third")
            echo "link $first: $followed" >&2
          elif [ -n "$third" ]; then
            pictured=$(ui picture "/out/$scenario-$surface.picture-$third" "$first" "$third" "$step")
            echo "picture $third: $pictured" >&2
          fi
        else
          status=failed; note="no button $first in a view showing \"$second\""
        fi
        ui note "$surface $scenario: press $first" "$status"
        ;;
      await)
        none=$($CT no-view -since "$started")
        if [ -n "$none" ]; then
          note="${note:+$note; }did not wait for the view's $first call: $none"
          continue
        fi
        said=$($CT wait -view-call "$first" -argument "$second" -since "$since" -timeout 90s 2>&1 >/dev/null) \
          || { status=timeout; note=${said#clienttests: }; }
        ;;
    esac
  done < /tmp/scenarios.tsv
  [ -z "$scenario" ] || finish
}

managed || abandon chat "no window manager for Claude Desktop's windows: openbox did not start in three tries (see openbox.log)"
# One accessibility client stays for the whole run, as a screen reader does.
# Each ui.py is a client of its own, and when the last client leaves, the
# app's accessibility bridge takes its key listener away. The app's main
# process crashes when it handles a key at that moment, such as the Return
# that sends a message as ui.py say ends (docs/assumptions.md). No key is
# pressed before this client is there.
ui hold /tmp/held &
i=0; while [ ! -e /tmp/held ] && [ $i -lt 600 ]; do sleep 0.2; i=$((i+1)); done
[ -e /tmp/held ] || abandon chat "no accessibility client stayed with the app within 120 s (see app.out)"
# The welcome of 3P mode: "No Claude.ai account needed. [Continue]".
ui wait button:Continue 120; shot 00-welcome
sequence start chat
shot 01-home
run_surface chat
run_surface code
runtime
