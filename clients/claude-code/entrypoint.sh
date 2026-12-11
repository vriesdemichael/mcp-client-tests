#!/bin/sh
# As tester, as a person runs the CLI: the driver, which starts the scripted
# model and runs `claude -p` from $CLIENTTESTS_CLIENT_DIR, where clienttests
# fetch laid the CLI out as `npm install -g` does. setpriv keeps the
# environment, and with it $HOME, the home that clienttests made new for this
# run.
# The home and the run's folder are tester's for the run, so that the driver
# can write there and no one else. clienttests gives the run's folder to the
# consumer's user when the run ends.
chown tester "$HOME" /out
exec setpriv --reuid=tester --regid=tester --init-groups node /harness/claude-code/driver.mjs
