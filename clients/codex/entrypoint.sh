#!/bin/sh
# The driver, which starts the scripted model, a display and the app from
# $CLIENTTESTS_CLIENT_DIR, where clienttests fetch unpacked its .deb.
#
# The app runs without a keyring, as on a desktop that has none. The image
# carries gnome-keyring for Claude Desktop, whose driver starts it unlocked;
# left to the session bus, it would start on the app's first request for a
# secret and ask for a password no one gives, and every request of the app's
# own network waits on that: no view's frame loads.
rm -f /usr/share/dbus-1/services/org.freedesktop.secrets.service \
  /usr/share/dbus-1/services/org.gnome.keyring.service \
  /usr/share/dbus-1/services/org.freedesktop.impl.portal.Secret.service
exec python3 /harness/codex/driver.py
