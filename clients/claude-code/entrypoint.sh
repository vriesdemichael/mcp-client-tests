#!/bin/sh
# As tester, as a person runs the CLI: the driver, which starts the scripted
# model and runs `claude -p` from $CLIENTTESTS_CLIENT_DIR, where clienttests
# fetch laid the CLI out as `npm install -g` does. setpriv keeps the
# environment but HOME.
chmod 777 /out
exec setpriv --reuid=tester --regid=tester --init-groups env HOME=/home/tester node /harness/claude-code/driver.mjs
