#!/usr/bin/env bash
set -euo pipefail

mode=probe
archive=
if [[ ${1:-} == --split ]]; then
    mode="split"
    shift
fi
if [[ ${1:-} == --archive && $# == 2 && -f ${2:-} ]]; then
    archive=$2
    shift 2
fi
if (( $# )); then
    echo 'Usage: test/browser-feasibility/run.sh [--split] [--archive FILE]' >&2
    exit 2
fi

scratch=$(mktemp -d "${HELMYARD_BROWSER_FEASIBILITY_TMP:-/tmp}/hy-b.XXXXXXXX")
mount="$scratch/mount"
mounted=0
cleanup() {
    if (( mounted )); then
        hdiutil detach "$mount" || return
    fi
    rm -rf -- "$scratch"
}
trap cleanup EXIT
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
    hdiutil attach "$scratch/chromium.dmg" -readonly -nobrowse -mountpoint "$mount"
    mounted=1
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

if [[ $mode == split ]]; then
    bash test/browser-feasibility/workspace/run.sh "$chrome"
else
    PYTHONDONTWRITEBYTECODE=1 python3 test/browser-feasibility/probe.py "$chrome" --scratch "$scratch" --document-policy --private-proxy
fi
