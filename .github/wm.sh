# wm.sh MODE: one start of the display as driver.sh does it, in a container
sudo_cmd=:
cat > /tmp/in.sh <<'I'
export DISPLAY=:99
Xvfb :99 -screen 0 2800x4800x24 -nolisten tcp >/tmp/xvfb.err 2>&1 & X=$!
i=0; while [ ! -e /tmp/.X11-unix/X99 ] && [ $i -lt 50 ]; do sleep 0.2; i=$((i+1)); done
if [ "$MODE" = wait ]; then i=0; while ! xdotool getdisplaygeometry >/dev/null 2>>/tmp/geo.err && [ $i -lt 50 ]; do sleep 0.2; i=$((i+1)); done; fi
waited=$i
sh -c 'openbox >/tmp/ob.err 2>&1; echo "exit $?" >> /tmp/ob.err' &
eval "$(dbus-launch --sh-syntax)"
echo pw | gnome-keyring-daemon --unlock --components=secrets >/dev/null 2>&1
/usr/libexec/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
sleep 6
if xdotool get_desktop >/dev/null 2>&1; then echo "$MODE ok waited=$waited"; else echo "$MODE NOWM waited=$waited :: openbox: $(tr '\n' ' ' </tmp/ob.err) :: xvfb: $(tr '\n' ' ' </tmp/xvfb.err | tail -c 300) :: alive=$(kill -0 $X 2>/dev/null && echo yes) geo=$(xdotool getdisplaygeometry 2>&1)"; fi
I
export MODE; exec su tester -s /bin/sh -c "sh /tmp/in.sh"
