#!/usr/bin/env bash
# Checks that a run left its folder to the user who started it (owner.go):
# everything under FOLDER/out is owned by this user and group, and no one
# else may write to any of it. Docker shows a mount's owners as they are only
# on a Linux host, so this is checked on the runner.
#
#   check-out-owner.sh FOLDER CLIENT...
#
# It first requires each client's records.json, which the client's container
# writes as root, so it cannot pass because nothing ran. It ends by removing
# FOLDER/out, as a consumer does, without sudo.
set -euo pipefail
folder=$1
shift
out=$folder/out
user=$(id -u)
group=$(id -g)
for client in "$@"; do
  if [ ! -s "$out/$client/records.json" ]; then
    echo "::error::$out/$client holds no records.json, so the owner of what a run writes was not checked."
    exit 1
  fi
done
foreign=$(find "$out" \( ! -user "$user" -o ! -group "$group" \) -printf '%u:%g %p\n')
writable=$(find "$out" ! -type l -perm -002 -printf '%M %p\n')
echo "checked $(find "$out" | wc -l) files and folders under $out for the owner $user:$group"
if [ -n "$foreign" ]; then
  echo "::error::Under $out, $(echo "$foreign" | wc -l) files or folders are not owned by $user:$group."
  echo "$foreign" | head -50
  exit 1
fi
if [ -n "$writable" ]; then
  echo "::error::Under $out, anyone may write to $(echo "$writable" | wc -l) files or folders."
  echo "$writable" | head -50
  exit 1
fi
rm -r "$out"
echo "removed $out as $user:$group"
