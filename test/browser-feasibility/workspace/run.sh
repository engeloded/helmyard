#!/usr/bin/env bash
# Run the test-only viewer with the pinned native-checkpoint Chromium executable.
set -euo pipefail

if (( $# != 1 )) || [[ ! -x $1 ]]; then
    echo 'Usage: workspace/run.sh /absolute/path/to/pinned/chromium' >&2
    exit 2
fi
chrome=$(cd "$(dirname "$1")" && pwd -P)/$(basename "$1")
root=$(git rev-parse --show-toplevel)
checkpoint=00f524d1b59a2735b145bb45e0b040bf2d90b85c
fixture="$root/test/browser-feasibility/workspace"
scratch="$root/.browser-feasibility/workspace-worker"
mkdir -p "$scratch"
umask 077
run=$(mktemp -d "$scratch/run.XXXXXXXX")
# AF_UNIX paths must fit on both hosts. Only these short symlinks live under /tmp.
alias_dir=$(mktemp -d /tmp/hy-split.XXXXXXXX)
trap 'rm -f -- "$alias_dir/t" "$alias_dir/p"; rmdir -- "$alias_dir"' EXIT
mkdir "$run/src" "$run/tmp" "$run/tmux" "$run/profiles"
ln -s "$run/tmux" "$alias_dir/t"
ln -s "$run/profiles" "$alias_dir/p"
export TMPDIR="$run/tmp"
export GOCACHE="$scratch/go-cache"
export PYTHONDONTWRITEBYTECODE=1
export SPLIT_PYTHON
SPLIT_PYTHON=$(command -v python3)

printf 'Helmyard checkpoint %s\n' "$checkpoint"
uname -smr
node --version
go version
"$SPLIT_PYTHON" --version
tmux -V
if [[ $(uname -s) == Darwin ]]; then
    sw_vers
    app="${chrome%/Contents/MacOS/Chromium}"
    [[ $app != "$chrome" && $app == *.app ]]
    codesign --verify --strict --deep "$app"
    assessment=$(spctl --assess --type execute --verbose=4 "$app" 2>&1)
    grep -Fx 'source=Notarized Developer ID' <<< "$assessment"
    identity=$(codesign --display --verbose=4 "$app" 2>&1)
    grep -Fx 'TeamIdentifier=B9A88FL5XJ' <<< "$identity"
    grep -Fx 'Authority=Developer ID Application: Qian Qian (B9A88FL5XJ)' <<< "$identity"
    [[ $(lipo -archs "$chrome") == "$(uname -m)" ]]
fi

git -C "$root" archive "$checkpoint" | tar -x -C "$run/src"
cd "$run/src"
"$SPLIT_PYTHON" "$fixture/stage-daemon.py" web/e2e/daemon.ts
mkdir web/.browser-split
cp "$fixture"/*.ts "$fixture/tsconfig.json" "$fixture/bridge.py" "$fixture/renderer_sandbox.py" web/.browser-split/
if [[ -d $root/web/node_modules ]]; then
    ln -s "$root/web/node_modules" web/node_modules
else
    (cd web && npm ci --ignore-scripts --cache "$scratch/npm-cache")
fi
(cd web && node ./node_modules/@typescript/native/bin/tsc -p .browser-split && npm run build)
cp -R web/dist/. internal/webui/dist/
go build -p 4 -buildvcs=false -trimpath -o bin/helmyard ./cmd/helmyard

export HELMYARD_E2E_BIN="$run/src/bin/helmyard"
export SPLIT_CHROME="$chrome"
export SPLIT_PRIVATE_TMP="$alias_dir/p"
export SPLIT_TMUX_DIR="$alias_dir/t"
export SPLIT_CHECKPOINT="$run/src/test/browser-feasibility"
export SPLIT_BRIDGE="$run/src/web/.browser-split/bridge.py"
export SPLIT_TEST_OUTPUT="$run/results"
export SPLIT_TEST_PATH
SPLIT_TEST_PATH="$(dirname "$(command -v tmux)"):/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin"
# Playwright keeps its own client profile, on another short path below the same private run folder.
export TMPDIR="$alias_dir/p"
cd web
node ./node_modules/@playwright/test/cli.js test -c .browser-split/playwright.config.ts
