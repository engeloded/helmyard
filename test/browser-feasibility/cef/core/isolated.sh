#!/bin/bash
set -euo pipefail
ip link set lo up
if [[ $(ip -brief link show | awk '{print $1}') != lo ]] ||
    [[ -n $(ip -4 route show table main) || -n $(ip -6 route show table main) ]]; then
    echo "Expected only loopback and no main-table routes in the disposable namespace" >&2
    exit 1
fi
ip -brief link show
exec python3 -B "$(dirname -- "$0")/core.py" "$@"
