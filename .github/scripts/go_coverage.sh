#!/bin/sh
# Prints the coverage of a Go profile and fails below the floor.
set -eu

# What passes today, rounded down. Raise it as the number grows, never lower it.
floor=83

total=$(go tool cover -func="$1" | awk '$1 == "total:" { sub("%", "", $3); print $3 }')
echo "Go statements covered: $total% (floor $floor%)"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    echo "Go statements covered: **$total%** (floor $floor%)" >>"$GITHUB_STEP_SUMMARY"
fi
awk -v total="$total" -v floor="$floor" 'BEGIN { exit !(total != "" && total + 0 >= floor + 0) }' || {
    echo "the coverage fell below the floor" >&2
    exit 1
}
