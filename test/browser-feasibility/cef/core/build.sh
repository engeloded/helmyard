#!/bin/bash
# Build one private native helper against the verified official SDK.
set -euo pipefail
umask 077
source_dir=$(cd -- "$(dirname -- "$0")" && pwd)
if (($# != 2)); then
    echo "Usage: $0 SDK_ARCHIVE NEW_OUTPUT_DIRECTORY" >&2
    exit 2
fi
archive=$(realpath -- "$1")
output=$(realpath -m -- "$2")
cmake=$(realpath -- "$(command -v "${CMAKE_BIN:-cmake}")")
ninja=$(realpath -- "$(command -v "${NINJA_BIN:-ninja}")")
jobs=${CEF_BUILD_JOBS:-4}
if [[ ! $jobs =~ ^[1-9][0-9]*$ ]]; then
    echo "CEF_BUILD_JOBS must be a positive integer" >&2
    exit 2
fi

arch=$(python3 -I "$source_dir/verify-sdk.py" "$archive")
if [[ $arch == aarch64 ]]; then
    arch=arm64
fi
mkdir -- "$output"
mkdir -- "$output"/{sdk,home,tmp,config,cache,data,xdg}
# The digest and size were checked before creating the output or extracting.
tar -xJf "$archive" --directory "$output/sdk" --strip-components=1 \
    --no-same-owner --no-same-permissions
clean=(env -i PATH=/usr/bin:/bin LANG=C.UTF-8 "HOME=$output/home" "TMPDIR=$output/tmp"
    "XDG_CONFIG_HOME=$output/config" "XDG_CACHE_HOME=$output/cache"
    "XDG_DATA_HOME=$output/data" "XDG_RUNTIME_DIR=$output/xdg")
"${clean[@]}" "$cmake" -S "$source_dir" -B "$output" -G Ninja \
    -DCEF_ROOT="$output/sdk" -DCMAKE_MAKE_PROGRAM="$ninja" -DCMAKE_BUILD_TYPE=Release \
    -DPROJECT_ARCH="$arch" -DUSE_SANDBOX=ON
"${clean[@]}" "$cmake" --build "$output" --target cef_probe -j "$jobs"
printf 'CEF_HELPER=%s\n' "$output/cef_probe"
