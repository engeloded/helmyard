#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 3 ]]; then
    echo "Usage: $0 DEVTOOLS_FRONTEND_CHECKOUT CHROMIUM_BINARY SCRATCH [chromium firefox webkit]" >&2
    exit 2
fi

scratch=$(cd "$3" && pwd -P)
short=$(mktemp -d /tmp/hydt.XXXXXXXX)
bundle=$(mktemp -d "$scratch/bundle.XXXXXXXX")
trap 'rm -rf -- "$bundle"; rm -f -- "$short/tmp"; rmdir -- "$short"' EXIT
# Keep Chromium's Unix socket path short and browser profiles off the shared tmpfs.
ln -s -- "$scratch" "$short/tmp"
here=$(cd "$(dirname "$0")" && pwd -P)
"$here/../../../packaging/browser-devtools.sh" "$1" "$bundle/devtools.tar.gz"
tar -xzf "$bundle/devtools.tar.gz" -C "$bundle"
TMPDIR="$short/tmp" BROWSER_DEVTOOLS_BUNDLE="$bundle" node "$here/check.mjs" "$@"
