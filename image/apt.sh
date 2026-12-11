#!/bin/sh
# Runs apt-get with the arguments given, after apt-get update, and tries both
# again when either fails: an Ubuntu mirror that is out of step with its
# index answers 404 or a wrong size for a while, and the index must be read
# anew before the next try. A build that still fails after the last try
# fails with apt's own message.
#
#   apt.sh install -y --no-install-recommends ca-certificates
#
# APT_TRIES is how many tries (3), APT_PAUSE the seconds before the second
# try (15); the pause doubles for each try after.
tries=${APT_TRIES:-3}
pause=${APT_PAUSE:-15}
try=1
while :; do
  # Acquire::Retries has apt fetch a file again when the connection fails.
  apt-get -o Acquire::Retries=3 update && apt-get -o Acquire::Retries=3 "$@"
  status=$?
  if [ "$status" -eq 0 ]; then
    rm -rf /var/lib/apt/lists/*
    exit 0
  fi
  if [ "$try" -ge "$tries" ]; then
    echo "apt.sh: apt-get $1 failed in each of $tries tries" >&2
    exit "$status"
  fi
  echo "apt.sh: apt-get $1 failed (try $try of $tries); reading the index anew in $pause s" >&2
  rm -rf /var/lib/apt/lists/*
  sleep "$pause"
  try=$((try + 1))
  pause=$((pause * 2))
done
