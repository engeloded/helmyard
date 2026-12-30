#!/bin/bash
# Use only the candidate Linux CEF helper and independently verified M150 archive.
set -euo pipefail
umask 077
if (($# != 5 || EUID == 0)); then
    echo "Usage (unprivileged Linux): $0 CEF_PROBE ARCHIVE ARCHIVE_SHA256 MANIFEST_SHA256 WS_MODULE_ROOT" >&2
    exit 2
fi
policy_dir=$(cd -- "$(dirname -- "$0")" && pwd -P)
cef=$(realpath -- "$1")
archive=$(realpath -- "$2")
modules=$(realpath -- "$5")
node=$(realpath -- "$(command -v "${NODE_BIN:-node}")")
python=$(realpath -- "$(command -v "${PYTHON_BIN:-python3}")")
pw=$(realpath -- "${PLAYWRIGHT_BROWSERS_PATH:?set the private or provisioned Playwright browser cache path}")
test -x "$cef"
test -r "$modules/node_modules/ws/package.json"
# Keep Chromium's private socket paths short even when the checkout is deeply nested.
scratch=$(mktemp -d /tmp/hcp.XXXXXXXX)
trap 'rm -rf -- "$scratch"' EXIT
mkdir -- "$scratch"/{home,tmp,config,cache,data,xdg}
"$python" -I "$policy_dir/verify-bundle.py" "$archive" "$scratch/bundle" "$3" "$4"
env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin LANG=C.UTF-8 \
    HOME="$scratch/home" TMPDIR="$scratch/tmp" \
    CEF_POLICY_PYTHON="$python" \
    DBUS_SYSTEM_BUS_ADDRESS="unix:path=$scratch/xdg/no-system-bus" \
    DBUS_SESSION_BUS_ADDRESS="unix:path=$scratch/xdg/no-session-bus" \
    XDG_CONFIG_HOME="$scratch/config" XDG_CACHE_HOME="$scratch/cache" \
    XDG_DATA_HOME="$scratch/data" XDG_RUNTIME_DIR="$scratch/xdg" \
    timeout --kill-after=5s 95s \
    unshare --map-current-user --keep-caps --net --pid --fork --kill-child --mount-proc \
    /bin/bash "$policy_dir/isolated.sh" "$node" "$pw" \
    "$policy_dir/check.mjs" "$cef" "$scratch/bundle" "$3" "$modules" "$scratch"
