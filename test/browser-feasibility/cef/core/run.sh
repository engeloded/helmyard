#!/bin/bash
# Build and qualify the pinned CEF mechanism on disposable, loopback-only Linux.
set -euo pipefail
umask 077
source_dir=$(cd -- "$(dirname -- "$0")" && pwd)
if (($# < 1 || $# > 2)) || ((EUID == 0)); then
    echo "Usage (unprivileged Linux): $0 SDK_ARCHIVE [OUTPUT_PARENT]" >&2
    exit 2
fi
parent=$(realpath -- "${2:-${TMPDIR:-/tmp}}")
result=$(mktemp -d "$parent/cef-core.XXXXXXXX")
echo "CEF_RESULT_DIR=$result"
"$source_dir/build.sh" "$1" "$result/build" 2>&1 | tee "$result/build.log"

# A short private path leaves room for UNIX socket names on deeply nested checkouts.
scratch=$(mktemp -d /tmp/hcef.XXXXXXXX)
trap 'rm -rf -- "$scratch"' EXIT
mkdir -- "$scratch"/{home,tmp,config,cache,data,xdg}
env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin LANG=C.UTF-8 \
    HOME="$scratch/home" TMPDIR="$scratch/tmp" \
    XDG_CONFIG_HOME="$scratch/config" XDG_CACHE_HOME="$scratch/cache" \
    XDG_DATA_HOME="$scratch/data" XDG_RUNTIME_DIR="$scratch/xdg" \
    timeout --kill-after=5s 120s \
    unshare --map-current-user --keep-caps --net --pid --fork --kill-child --mount-proc \
    /bin/bash "$source_dir/isolated.sh" "$result/build/cef_probe" "$scratch" "$result" \
    2>&1 | tee "$result/core.log"
