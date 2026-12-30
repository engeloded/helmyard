#!/usr/bin/env bash
# Produce the exact hosted frontend paired with the core CEF/Chromium pin.
set -euo pipefail
umask 077

if [[ $# != 1 ]]; then
    echo "Usage: $0 OUTPUT.tar.gz" >&2
    exit 2
fi

ci_dir=$(cd -- "$(dirname -- "$0")" && pwd)
output=$(realpath -m -- "$1")
python_bin=$(dirname -- "$(command -v python3)")
python_lib=$(python3 -I -c 'import sys; print(sys.base_prefix + "/lib")')
work=$(mktemp -d /tmp/hy-cfb.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
mkdir "$work"/{home,tmp,config,cache}

# Keep the selected Python and system tools while dropping ambient credentials.
env -i "HOME=$work/home" "PATH=$python_bin:/usr/bin:/bin" "LD_LIBRARY_PATH=$python_lib" \
    LC_ALL=C.UTF-8 TZ=UTC /bin/bash -euo pipefail -s -- "$work" "$ci_dir" "$output" <<'BUILD'
umask 077
work=$1
ci_dir=$2
output=$3
pins="$ci_dir/../core/pins.json"
frontend=$(python3 -I -c 'import json, sys; print(json.load(open(sys.argv[1]))["devtools_frontend"]["revision"])' "$pins")
# Use the hosted workflow's stdlib gclient while preserving the older tool
# revision pinned by the M150 frontend's DEPS and the reviewed manifest.
bootstrap=5155865cca5e79641f6f1c731279a428e2aa1b63
frontend_depot_tools=f3f28514e02fcf7bb9a7062e287758ee821741eb
[[ $frontend =~ ^[0-9a-f]{40}$ ]]

export TMPDIR="$work/tmp" XDG_CONFIG_HOME="$work/config" XDG_CACHE_HOME="$work/cache"
export CIPD_CACHE_DIR="$work/cache/cipd" VPYTHON_VIRTUALENV_ROOT="$work/cache/vpython"
export npm_config_cache="$work/cache/npm" npm_config_userconfig=/dev/null
export PIP_CACHE_DIR="$work/cache/pip" PIP_CONFIG_FILE=/dev/null
export DEPOT_TOOLS_UPDATE=0 DEPOT_TOOLS_METRICS=0
export VPYTHON_BYPASS='manually managed python not supported by chrome operations'
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0

export PYTHONNOUSERSITE=1
python3 -I -m venv --without-pip "$work/python"
export PATH="$work/python/bin:$PATH"

cd "$work"
git init -q depot_tools
timeout --kill-after=10s 3m git -C depot_tools fetch --depth=1 \
    https://chromium.googlesource.com/chromium/tools/depot_tools.git "$bootstrap"
git -C depot_tools checkout --detach FETCH_HEAD
test "$(git -C depot_tools rev-parse HEAD)" = "$bootstrap"
export PATH="$work/depot_tools:$PATH"

cat > .gclient <<'GCLIENT'
solutions = [{
    "name": "devtools-frontend",
    "url": "https://chromium.googlesource.com/devtools/devtools-frontend.git",
    "deps_file": "DEPS",
    "managed": False,
    "custom_deps": {},
    "custom_vars": {},
}]
GCLIENT

timeout --kill-after=10s 20m gclient sync --no-history --nohooks --jobs 2 \
    --revision "devtools-frontend@$frontend"
cd devtools-frontend
test "$(git rev-parse HEAD)" = "$frontend"
test "$(git -C third_party/depot_tools rev-parse HEAD)" = "$frontend_depot_tools"
sha256sum -c - <<'CHECKSUMS'
974dd93d6a5c27424be36b5b653f95af6708b25f5a2f1316acfce2fae8a67f08  DEPS
2de89422646f199fac842679bc593e207cc19843e9375f78a5aee7eecb39a5b8  package-lock.json
b57b07b452e2e68ee07fde47c22134d82dfe919b7e3eb77ea3c78f7eb0759812  buildtools/linux64/gn
09f0e5a8a2cf762b24b4d3ed464ffb2529e650d2efc36bab31da36aa93791efc  third_party/ninja/ninja
16143bdaa79716e871d3d9b2f50ce680bca293eba7f0c3fc1d004ed2258fc839  third_party/node/linux/node-linux-x64/bin/node
CHECKSUMS

timeout --kill-after=10s 8m gclient runhooks
buildtools/linux64/gn gen out/Hosted \
    --args='is_debug=false devtools_bundle=true use_remoteexec=false use_siso=false'
third_party/ninja/ninja -C out/Hosted -j 3 devtools_frontend_resources
third_party/ninja/ninja -C out/Hosted -j 2 generate_devtools_grd
python3 -I "$ci_dir/pack_frontend.py" "$PWD" "$output"
BUILD
