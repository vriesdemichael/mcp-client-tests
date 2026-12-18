#!/usr/bin/env bash
# Writes the summary of a night's rounds (.github/workflows/rounds.yml) to
# standard output, in Markdown: for each folder and client, how many rounds
# ran and passed, why each failed round failed, and what `clienttests
# stability` says of the rounds together. Exits with 1 when a round failed, a
# client left no verdict, or a check did not measure the same in every round,
# apart from a value that the folder's expected files compare by status.
#
#   rounds-summary.sh <dir> "<folders>" "<clients>" ["<folder>=<clients>"...]
#
# A folder that does not run in every client is given its own clients after
# the others, as "<folder>=<clients>".
#
# <dir> holds one folder for each round, round-<folder>-<n>, with
# logs/<client>.exit ("<code> <seconds>"), logs/<client>.log and
# <client>/records.json, as the action leaves them under <folder>/out.
set -uo pipefail
dir=$1
folders=$2
every=$3
shift 3
bad=0

echo "## The rounds"
echo
echo "A round is one run of a folder in every client, from the same source. A round that failed did so without a change to the source."
for folder in $folders; do
  rounds=()
  for round in "$dir/round-$folder-"*; do
    [ -d "$round" ] && rounds+=("$round")
  done
  echo
  echo "### \`$folder\`: ${#rounds[@]} round(s)"
  echo
  if [ "${#rounds[@]}" -eq 0 ]; then
    echo "No round of \`$folder\` left anything."
    bad=1
    continue
  fi
  clients=$every
  for own in "$@"; do
    if [ "${own%%=*}" = "$folder" ]; then clients=${own#*=}; fi
  done
  echo "| Client | Rounds | Passed | Failed |"
  echo "|---|---|---|---|"
  details=""
  for client in $clients; do
    passed=0
    failed=""
    for round in "${rounds[@]}"; do
      number=${round##*-}
      code=none
      if [ -f "$round/logs/$client.exit" ]; then read -r code _ < "$round/logs/$client.exit"; fi
      if [ "$code" = 0 ]; then
        passed=$((passed + 1))
        continue
      fi
      failed="$failed $number"
      bad=1
      # The verdict's lines in the client's log, without Compose's prefix:
      # the differences, a driver that failed, or an error.
      why=$(sed 's/^[^|]*| //' "$round/logs/$client.log" 2>/dev/null \
        | sed -n '/^clienttests verify:/,/^A difference is/p; /^clienttests: /p; /^client: /p; / FAILED /p' | head -40)
      details="$details
<details><summary>$client, round $number: ended with $code</summary>

\`\`\`
${why:-The client left no verdict in its log.}
\`\`\`
</details>
"
    done
    echo "| $client | ${#rounds[@]} | $passed | ${failed:- none} |"
  done
  if [ -n "$details" ]; then
    echo
    echo "$details"
    echo "The folder of each client that failed is in the artifact \`clienttests-$folder-round-<n>\` of this run."
  fi
  echo
  if [ "${#rounds[@]}" -lt 2 ]; then
    echo "One round cannot be compared with another."
    continue
  fi
  echo '```'
  if ! go run . stability -expected "$folder/expected" "${rounds[@]}" 2>&1; then bad=1; fi
  echo '```'
done
exit "$bad"
