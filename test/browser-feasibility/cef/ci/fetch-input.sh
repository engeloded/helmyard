#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ $# != 2 ]]; then
    echo "Usage: $0 sdk ARCHIVE | ws MODULE_ROOT" >&2
    exit 2
fi

core=$(cd -- "$(dirname -- "$0")/../core" && pwd)
mode=$1
target=$2

download() {
    local url=$1 limit=$2 destination=$3
    # Jammy curl may receive a chunked response without a Content-Length.
    # Bound what can reach scratch independently of the server's headers.
    curl --disable --fail --silent --show-error --location \
        --proto '=https' --proto-redir '=https' --max-redirs 3 \
        --connect-timeout 15 --max-time 240 --max-filesize "$limit" "$url" |
        head -c "$((limit + 1))" > "$destination"
    if (( $(wc -c < "$destination") > limit )); then
        echo "Download exceeded its byte limit" >&2
        return 1
    fi
}

case $mode in
    sdk)
        pinned_input=$(python3 -I - "$core/pins.json" <<'PY'
import json
import platform
import sys

pin = json.load(open(sys.argv[1]))["linux"][platform.machine()]
print(pin["url"], pin["bytes"])
PY
)
        read -r url limit <<< "$pinned_input"
        [[ $url == https://cef-builds.spotifycdn.com/* && $limit =~ ^[1-9][0-9]*$ ]]
        partial=$(mktemp "${target}.XXXXXXXX")
        trap 'rm -f -- "$partial"' EXIT
        download "$url" "$limit" "$partial"
        python3 -I "$core/verify-sdk.py" "$partial"
        mv -- "$partial" "$target"
        ;;
    ws)
        mkdir -- "$target"
        partial=$(mktemp "$target/ws.XXXXXXXX")
        trap 'rm -f -- "$partial"' EXIT
        download https://registry.npmjs.org/ws/-/ws-8.21.0.tgz 1000000 "$partial"
        # The same transport module and SRI used by the existing hosted workflow.
        expected='Vsp28b7DRcimFQvrqu2Wek3z1iYxDCWqHYB8Qsnk/S4RfaCQzPGPyBNuVjJV3cd6UiKtUtp6sNM77gWvzcCH+g=='
        actual=$(openssl dgst -sha512 -binary "$partial" | openssl base64 -A)
        [[ $actual == "$expected" ]]
        mkdir -p -- "$target/node_modules/ws"
        printf '{"private":true}\n' > "$target/package.json"
        tar -xzf "$partial" -C "$target/node_modules/ws" --strip-components=1 \
            --no-same-owner --no-same-permissions
        ;;
    *)
        echo "Unknown download input: $mode" >&2
        exit 2
        ;;
esac
