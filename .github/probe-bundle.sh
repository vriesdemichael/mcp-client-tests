#!/usr/bin/env bash
# Builds and packs the probe's bundles for a release's tag, and checks them.
# The release workflow runs it with the tag that was pushed; the image
# workflow runs it on pull requests with a stand-in, and so can anyone, from
# the repository's root:
#
#   .github/probe-bundle.sh <tag> <out folder> [owner/repository]
#
# It fails when a bundle's checksum is not the one written beside it, when a
# bundle holds anything but its manifest and its server, or when the server
# packed for this machine does not start over stdio as the manifest starts it
# and name the tag as its version. It needs Go and unzip.
set -euo pipefail

if [ "$#" -lt 2 ] || [ "$#" -gt 3 ]; then
  echo "usage: $0 <tag> <out folder> [owner/repository]" >&2
  exit 2
fi
tag=$1
out=$2
repository=${3:-vriesdemichael/mcp-client-tests}

go run . release bundle -tag "$tag" -out "$out" -repository "$repository"

(cd "$out" && sha256sum --check --strict mcp-client-tests-probe.sha256)

for bundle in "$out"/*.mcpb; do
  held=$(unzip -Z1 "$bundle" | sort | tr '\n' ' ')
  case "$held" in
    "manifest.json server/probe-server " | "manifest.json server/probe-server.exe ") ;;
    *)
      echo "$bundle holds: $held" >&2
      echo "A bundle holds manifest.json and its server, and nothing else." >&2
      exit 1
      ;;
  esac
done

# The bundle for this machine, unpacked and started as its manifest starts it.
os=$(go env GOOS)
arch=$(go env GOARCH)
server=server/probe-server
case "$os" in
  darwin) os=macos ;;
  windows) server=$server.exe ;;
esac
unpacked=$(mktemp -d)
trap 'rm -rf "$unpacked"' EXIT
unzip -q "$out/mcp-client-tests-probe-$os-$arch.mcpb" -d "$unpacked"
if [ "$os" != windows ] && [ ! -x "$unpacked/$server" ]; then
  echo "$server in the bundle for $os-$arch may not be run: the archive lost its mode" >&2
  exit 1
fi
# Standard input ends at once, so the server starts, says what it is and ends.
started=$("$unpacked/$server" -guided -reports "$unpacked/reports" </dev/null 2>&1 >/dev/null | head -n 1)
if [ "$started" != "probe-server $tag: stdio" ]; then
  echo "The server in the bundle for $os-$arch started with: $started" >&2
  echo "want: probe-server $tag: stdio" >&2
  exit 1
fi
echo "$out holds the probe's bundles of $tag; the one for $os-$arch starts over stdio"
