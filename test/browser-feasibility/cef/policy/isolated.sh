#!/bin/bash
set -euo pipefail
umask 077
node=$1
pw=$2
shift 2
test "$(/usr/sbin/ip -brief link | cut -d ' ' -f 1)" = lo
/usr/sbin/ip link set lo up
test -z "$(/usr/sbin/ip -4 route show)"
if /usr/sbin/ip -6 route show | grep -v '^::1 ' | grep -q .; then
    echo 'Unexpected route in the parent fixture network namespace' >&2
    exit 1
fi
export PLAYWRIGHT_BROWSERS_PATH=$pw
exec "$node" "$@"
