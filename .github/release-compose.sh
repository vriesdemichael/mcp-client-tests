#!/usr/bin/env bash
# Writes a release's Compose file, compose.yaml with the image named by its
# digest, and checks it with Docker Compose. The release workflow runs it with
# the digest the registry gave; the image workflow runs it on pull requests
# with a stand-in, and so can anyone, from the repository's root:
#
#   .github/release-compose.sh <name>:<tag>@sha256:<hex> <out file>
#
# It fails when the file does not name the image wherever a run uses one.
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <name>:<tag>@sha256:<hex> <out file>" >&2
  exit 2
fi
image=$1
out=$2

go run . release compose -image "$image" > "$out"

# The consumer's own file gives the server's image; a stand-in takes its
# place. Every other image the project names must be the released one, and
# CLIENTTESTS_IMAGE must not be set, so the file's default is what is checked.
stand_in='{"services": {"server": {"image": "consumer-server"}}}'
images=$(echo "$stand_in" | env -u CLIENTTESTS_IMAGE docker compose -f "$out" -f - config --images | grep -vx consumer-server | sort -u)
if [ "$images" != "$image" ]; then
  echo "$out names these images, and should name $image alone:" >&2
  echo "$images" >&2
  exit 1
fi
# The server's container mounts the harness from the image, by the same name.
mounted=$(echo "$stand_in" | env -u CLIENTTESTS_IMAGE docker compose -f "$out" -f - config --format json | grep -c "\"source\": \"$image\"" || true)
if [ "$mounted" -lt 1 ]; then
  echo "$out does not mount the harness from $image in the server's container" >&2
  exit 1
fi
echo "$out names $image for every client and the server's mount"
