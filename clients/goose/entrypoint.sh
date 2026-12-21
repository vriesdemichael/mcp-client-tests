#!/bin/sh
# Xvfb, the scripted model, then the driver, which starts Goose itself from
# $CLIENTTESTS_CLIENT_DIR, where clienttests fetch unpacked its .deb.
# Twice 1400x900, for the device scale factor of 2 that driver.mjs gives
# Goose: the window lays itself out in CSS pixels as on a screen of 1400x900.
Xvfb :99 -screen 0 2800x1800x24 -nolisten tcp >/dev/null 2>&1 &
export DISPLAY=:99
for i in $(seq 1 50); do [ -e /tmp/.X11-unix/X99 ] && break; sleep 0.2; done
SERVER=$(node -e 'console.log(require("/opt/clienttests/clienttests.json").server)')
clienttests model -addr 127.0.0.1:18080 -server "$SERVER" -config /opt/clienttests/clienttests.json -log /out/model.jsonl 2>/out/model.err &
exec node /harness/goose/driver.mjs
