# Diagnosis only: the X window tree, the focus and new windows' properties.
out=$1.spy; old=""; known=" "; n=0
while [ $n -lt 160 ]; do
  tree=$(xwininfo -root -tree 2>&1 | grep 0x | sed 's/^ *//')
  now="$(xprop -root _NET_ACTIVE_WINDOW _NET_CLIENT_LIST_STACKING 2>&1) focus=$(xdotool getwindowfocus 2>&1) class=[$(xdotool search --onlyvisible --class claude 2>&1 | tr '\n' ' ')] mouse=$(xdotool getmouselocation 2>&1)
$tree"
  if [ "$now" != "$old" ]; then
    { echo "#### $(date -u +%H:%M:%S.%N)"; echo "$now"; } >> "$out"
    for w in $(echo "$tree" | grep -o '^0x[0-9a-f]*'); do
      case "$known" in *" $w "*) ;; *) known="$known$w "; { echo "-- $w"; xwininfo -id $w 2>&1 | grep -E 'Map State|Override|geometry'; xprop -id $w WM_CLASS WM_STATE _NET_WM_DESKTOP _NET_WM_WINDOW_TYPE WM_TRANSIENT_FOR _NET_WM_STATE _NET_WM_PID WM_HINTS 2>&1; } >> "$out" ;; esac
    done
    old=$now
  fi
  n=$((n+1)); sleep 0.25
done
