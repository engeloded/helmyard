#!/usr/bin/env bash
set -euo pipefail
umask 077

prebuilt=false
if [[ ${1:-} == --prebuilt ]]; then
    prebuilt=true
    shift
fi
if [[ $# -lt 3 ]]; then
    echo "Usage: $0 [--prebuilt] FRONTEND_CHECKOUT_OR_ARTIFACT_DIR CHROMIUM_BINARY SCRATCH [chromium firefox webkit]" >&2
    exit 2
fi

input=$(cd "$1" && pwd -P)
chrome=$2
scratch=$(cd "$3" && pwd -P)
shift 3
here=$(cd "$(dirname "$0")" && pwd -P)
short=$(mktemp -d /tmp/hydt.XXXXXXXX)
work=
cleanup() {
    if [[ -n $work ]]; then
        rm -rf -- "$work"
    fi
    rm -f -- "$short/tmp"
    rmdir -- "$short"
}
trap cleanup EXIT
work=$(mktemp -d "$scratch/hosted.XXXXXXXX")
bundle="$work/bundle"
mkdir "$bundle"
# Keep Chromium's Unix socket path short and browser profiles off the shared tmpfs.
ln -s -- "$work" "$short/tmp"

if [[ $prebuilt == true ]]; then
    canonical=578a821855ce7f1d3f6f3bace58d23c36aa1de5d164aaab89f321b5f50ba244f
    cp "$input/devtools.tar.gz" "$input/ws.tgz" "$work/"
    python3 "$here/verify-artifact.py" "$work" "${BROWSER_DEVTOOLS_ARCHIVE_SHA256:-$canonical}"
    mv "$work/devtools.tar.gz" "$bundle/devtools.tar.gz"
    modules="$work/modules"
    mkdir -p "$modules/node_modules/ws"
    printf '{"private":true}\n' > "$modules/package.json"
    tar --no-same-owner --no-same-permissions --strip-components 1 \
        -xzf "$work/ws.tgz" -C "$modules/node_modules/ws"
else
    modules=$input
    "$here/../../../packaging/browser-devtools.sh" "$input" "$bundle/devtools.tar.gz"
fi

tar --no-same-owner --no-same-permissions -xzf "$bundle/devtools.tar.gz" -C "$bundle"
TMPDIR="$short/tmp" BROWSER_DEVTOOLS_BUNDLE="$bundle" node "$here/check.mjs" "$modules" "$chrome" "$scratch" "$@"
