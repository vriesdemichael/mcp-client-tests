#!/bin/sh
# Xvfb, the scripted model, then the driver, which starts VS Code itself from
# $CLIENTTESTS_CLIENT_DIR, where clienttests fetch unpacked it.
# VS Code's fonts, as its own image had them (fonts.conf).
export FONTCONFIG_FILE=/harness/vscode/fonts.conf
Xvfb :99 -screen 0 1600x1000x24 -nolisten tcp >/dev/null 2>&1 &
export DISPLAY=:99
for i in $(seq 1 50); do [ -e /tmp/.X11-unix/X99 ] && break; sleep 0.2; done
SERVER=$(node -e 'console.log(require("/opt/clienttests/clienttests.json").server)')
clienttests model -addr 127.0.0.1:18080 -server "$SERVER" -log /out/model.jsonl 2>/out/model.err &
exec node /harness/vscode/driver.mjs
