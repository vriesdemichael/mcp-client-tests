#!/bin/sh
# Drives Claude Desktop for the client tests, as tester: starts the scripted
# model, a display and the app, then runs each scenario in Chat and then in the
# Code tab, a conversation each. The app refuses a debugging port, so this
# presses with xdotool at the coordinates of this release's layout on a
# 1400x900 screen; every wait is on the scripted model's log, never on pixels.
# It decides nothing: it writes /out/driver.json, the account of what ran when.
set -u
CT=/opt/clienttests/clienttests
SERVER=$(node -e 'console.log(require("/opt/clienttests/clienttests.json").server)')
export DISPLAY=:99

$CT model -addr 127.0.0.1:18080 -server "$SERVER" -log /out/model.jsonl 2>/out/model.err &
Xvfb :99 -screen 0 1400x900x24 -nolisten tcp >/dev/null 2>&1 &
i=0; while [ ! -e /tmp/.X11-unix/X99 ] && [ $i -lt 50 ]; do sleep 0.2; i=$((i+1)); done
openbox >/dev/null 2>&1 &
dbus-run-session -- sh -c 'echo pw | gnome-keyring-daemon --unlock --components=secrets >/dev/null; claude-desktop >/out/app.out 2>&1' &

$CT account init -client claude-desktop -version "$(cat /etc/claude-desktop-version)" -mode "3P gateway mode, scripted Anthropic Messages"

shot() { import -window root "/out/$1.png" 2>/dev/null; }
done_count() { n=$(grep -c '"text":"Done."' /out/model.jsonl 2>/dev/null); echo "${n:-0}"; }
now() { date -u +%Y-%m-%dT%H:%M:%S.%NZ; }
type_at() { xdotool mousemove "$1" "$2" click 1; sleep 1; xdotool type --delay 50 "$3"; sleep 0.5; xdotool key Return; }

# send X Y MESSAGE AWAIT_TOOL AWAIT_ARGUMENT: types the message, approves the
# call if the app asks, and waits for the model's Done, then for the view's
# call where one is awaited. Fails when the answer does not come.
send() {
  before=$(done_count)
  sent=$(now)
  type_at "$1" "$2" "$3"
  if ! $CT wait -log /out/model.jsonl -done $((before + 1)) -timeout 15s >/dev/null 2>&1; then
    # The Code tab asks before a tool's first call: Always allow.
    xdotool key ctrl+shift+Return
    $CT wait -log /out/model.jsonl -done $((before + 1)) -timeout 75s >/dev/null 2>&1 || return 1
  fi
  if [ -n "$4" ]; then
    $CT wait -view-call "$4" -argument "$5" -since "$sent" -timeout 90s >/dev/null 2>&1 || return 1
  fi
  return 0
}

# run_surface SURFACE FIRST_X FIRST_Y NEXT_X NEXT_Y NEW_X NEW_Y: each scenario
# in a conversation of its own, its first message at FIRST, the rest at NEXT.
run_surface() {
  surface=$1
  scenario=""
  started=""
  status=answered
  note=""
  index=0
  $CT scenarios > /tmp/scenarios.tsv
  while IFS="$(printf '\t')" read -r name kind first second; do
    if [ "$name" != "$scenario" ]; then
      if [ -n "$scenario" ]; then
        sleep 4; shot "$scenario-$surface"
        $CT account add -name "$scenario" -surface "$surface" -start "$started" -status "$status" -note "$note"
        xdotool mousemove "$6" "$7" click 1; sleep 4
      fi
      scenario=$name; started=$(now); status=answered; note=""; index=0
    fi
    if [ "$status" = answered ]; then
      case $kind in
        say)
          if [ $index -eq 0 ]; then x=$2; y=$3; else x=$4; y=$5; fi
          send "$x" "$y" "$first" "" "" || { status=timeout; note="no answer to $first"; }
          index=$((index + 1))
          ;;
        await)
          $CT wait -view-call "$first" -argument "$second" -since "$sent" -timeout 90s >/dev/null 2>&1 || { status=timeout; note="the view never called $first"; }
          ;;
        press)
          status=failed; note="this driver cannot press $first yet"
          ;;
      esac
    fi
  done < /tmp/scenarios.tsv
  sleep 4; shot "$scenario-$surface"
  $CT account add -name "$scenario" -surface "$surface" -start "$started" -status "$status" -note "$note"
}

# The window, then the 3P welcome: "No Claude.ai account needed. [Continue]".
i=0; until xdotool search --name Claude >/dev/null 2>&1 || [ $i -ge 90 ]; do sleep 1; i=$((i+1)); done
sleep 15; shot 00-welcome
xdotool mousemove 700 540 click 1; sleep 8
xdotool mousemove 1259 692 click 1   # the keyring toast
shot 01-home

# Chat: the home composer, then the reply box; New in the sidebar between.
run_surface chat 840 480 840 762 145 118

# Code: a new session in /home/tester, trusted; New in the sidebar between.
xdotool mousemove 362 72 click 1; sleep 6
xdotool mousemove 843 456 click 1; sleep 4
xdotool mousemove 1198 845 click 1; sleep 4
xdotool mousemove 817 518 click 1; sleep 3
shot 02-code-ready
run_surface code 840 788 680 788 145 118
