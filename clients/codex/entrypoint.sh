#!/bin/sh
# The driver, which starts the scripted model, a display and the app from
# $CLIENTTESTS_CLIENT_DIR, where clienttests fetch unpacked its .deb.
exec python3 /harness/codex/driver.py
