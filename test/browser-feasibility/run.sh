#!/usr/bin/env bash
set -euo pipefail

mode=probe
archive=
hosted_artifact=
case "${1:-}" in
    --split)
        mode="split"
        shift
        ;;
    --hosted)
        if [[ -d ${2:-} ]]; then
            mode=hosted
            hosted_artifact=$(cd -- "$2" && pwd -P)
            shift 2
        fi
        ;;
esac
if [[ ${1:-} == --archive && $# == 2 && -f ${2:-} ]]; then
    archive=$2
    shift 2
fi
if (( $# )); then
    echo 'Usage: test/browser-feasibility/run.sh [--split | --hosted ARTIFACT_DIR] [--archive FILE]' >&2
    exit 2
fi

scratch_root=$(cd -- "${HELMYARD_BROWSER_FEASIBILITY_TMP:-/tmp}" && pwd -P)
scratch=$(mktemp -d "$scratch_root/hy-b.XXXXXXXX")
mount="$scratch/mount"
needs_detach=0
hosted_short=
cleanup() {
    local status=$1 cleanup_failed=0
    if [[ -n $hosted_short ]]; then
        rm -f -- "$hosted_short/scratch" || cleanup_failed=1
        rmdir -- "$hosted_short" || cleanup_failed=1
    fi
    if (( needs_detach )) && ! hdiutil detach "$mount"; then
        printf 'Could not detach Chromium disk image. Staging retained at %s\n' "$scratch" >&2
        cleanup_failed=1
    else
        rm -rf -- "$scratch" || cleanup_failed=1
    fi
    if (( status == 0 )); then
        status=$cleanup_failed
    fi
    exit "$status"
}
trap 'cleanup "$?"' EXIT
printf 'Probe checkout %s\n' "$(git rev-parse HEAD)"
uname -smr

case "$(uname -s)/$(uname -m)" in
    Linux/x86_64)
        kind=linux
        arch=x86_64
        digest=d80a20197637712e6d93d28803e7dc24fff72e567571284d6c6c5a5f3bceff1c
        ;;
    Linux/aarch64)
        kind=linux
        arch=arm64
        digest=e9f0e5a44392b911ab0a09c5d495cc36f937665fc0351cfdb438ed379b609b6c
        ;;
    Darwin/x86_64)
        kind=macos
        arch=x86_64
        digest=20404585203e09d88fe4244db1ce05dfbfce523b6adfae7454ad0e83b55302e8
        ;;
    Darwin/arm64)
        kind=macos
        arch=arm64
        digest=fa9340288e7609d1d345ac5a35482aef088353e3fd5845c9fc708f92ffda7ee8
        ;;
    *)
        echo 'No approved native Chromium candidate for this host' >&2
        exit 1
        ;;
esac

if [[ $kind == linux ]]; then
    cat /etc/os-release
    release=159.0.8154.112-1
    package="ungoogled-chromium-$release-${arch}_linux"
    url="https://github.com/ungoogled-software/ungoogled-chromium-portablelinux/releases/download/$release/$package.tar.xz"
else
    sw_vers
    release=159.0.8154.112-1.1
    url="https://github.com/ungoogled-software/ungoogled-chromium-macos/releases/download/$release/ungoogled-chromium_${release}_${arch}-macos.dmg"
fi

printf 'Chromium artifact %s (expected sha256 %s)\n' "$url" "$digest"
if [[ -n $archive ]]; then
    cat < "$archive" > "$scratch/archive"
else
    curl --fail --silent --show-error --location --max-redirs 4 --max-time 180 \
        --proto '=https' --proto-redir '=https' --max-filesize 250000000 \
        --output "$scratch/archive" "$url"
fi
printf '%s  %s\n' "$digest" "$scratch/archive" | shasum -a 256 -c
if [[ $kind == linux ]]; then
    tar --no-same-owner --no-same-permissions -xJf "$scratch/archive" -C "$scratch"
    chrome="$scratch/$package/chrome"
    ldd "$chrome" > "$scratch/libs"
    if grep -F 'not found' "$scratch/libs"; then
        exit 1
    fi
else
    mkdir "$mount"
    mv "$scratch/archive" "$scratch/chromium.dmg"
    needs_detach=1
    hdiutil attach "$scratch/chromium.dmg" -readonly -nobrowse -mountpoint "$mount"
    app="$scratch/Chromium.app"
    # Strip Finder metadata from the copy while retaining the embedded code signature.
    ditto --norsrc "$mount/Chromium.app" "$app"
    codesign --verify --strict --deep --verbose=2 "$app"
    assessment=$(spctl --assess --type execute --verbose=4 "$app" 2>&1)
    printf '%s\n' "$assessment"
    grep -Fx 'source=Notarized Developer ID' <<< "$assessment"
    identity=$(codesign --display --verbose=4 "$app" 2>&1)
    grep -Fx 'TeamIdentifier=B9A88FL5XJ' <<< "$identity"
    grep -Fx 'Authority=Developer ID Application: Qian Qian (B9A88FL5XJ)' <<< "$identity"
    /usr/libexec/PlistBuddy -c 'Print :LSMinimumSystemVersion' "$app/Contents/Info.plist"
    chrome="$app/Contents/MacOS/Chromium"
fi

case "$mode" in
    split)
        bash test/browser-feasibility/workspace/run.sh "$chrome"
        ;;
    hosted)
        # Keep Chromium's profile path short even when staging uses a long root.
        hosted_short=$(mktemp -d /tmp/hy-h.XXXXXXXX)
        mkdir -m 700 "$scratch/hosted"
        ln -s -- "$scratch/hosted" "$hosted_short/scratch"
        bash test/browser-feasibility/hosted-devtools/run.sh \
            --prebuilt "$hosted_artifact" "$chrome" "$hosted_short/scratch" chromium
        ;;
    probe)
        PYTHONDONTWRITEBYTECODE=1 python3 test/browser-feasibility/probe.py "$chrome" --scratch "$scratch" --document-policy --private-proxy
        ;;
esac
