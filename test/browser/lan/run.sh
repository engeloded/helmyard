#!/usr/bin/env bash
# Run only on a disposable Linux runner.
set -euo pipefail
umask 077
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.."

viewer="$PWD/web/node_modules/.bin/playwright"
binary=${SESSIONBAY_E2E_BIN:-"$PWD/bin/sessionbay"}
if [[ ! -x "$viewer" || ! -x "$binary" || $EUID == 0 ]]; then
  echo 'Build SessionBay and install the Playwright viewer first, then run this as a non-root user.' >&2
  exit 1
fi
if ! sudo -n true; then
  echo 'The LAN test needs passwordless sudo for isolated network and PID namespaces.' >&2
  exit 1
fi

scratch=$(mktemp -d /tmp/hy-lan.XXXXXXXX)
tag=${scratch##*.}
guest="hy-lan-$tag"
host_link="hyl$tag"
guest_link="hyg$tag"
# Give each run a /30 of its own. Refuse to create a route over one the runner already uses.
subnet="10.203.$((RANDOM % 256)).$((RANDOM % 64 * 4))"
host_ip="${subnet%.*}.$((${subnet##*.} + 1))"
guest_ip="${subnet%.*}.$((${subnet##*.} + 2))"
target="http://$guest_ip:38171/lan-acceptance"
has_guest=false
has_link=false
fixture_pid=
fixture_input=
cleanup() {
  local status=$?
  trap - EXIT
  set +e
  if [[ -n $fixture_input ]]; then
    exec {fixture_input}>&-
  fi
  if [[ -n $fixture_pid ]]; then
    for _ in {1..30}; do
      kill -0 "$fixture_pid" 2>/dev/null || break
      sleep 0.1
    done
    if kill -0 "$fixture_pid" 2>/dev/null; then
      kill -TERM "$fixture_pid"
      status=1
    fi
  fi
  if [[ $has_link == true ]]; then
    sudo -n ip link delete "$host_link" || status=1
  fi
  if [[ $has_guest == true ]]; then
    sudo -n ip netns delete "$guest" || status=1
  fi
  if [[ $status != 0 && -f "$scratch/fixture.log" ]]; then
    cat "$scratch/fixture.log" >&2
  fi
  rm -rf -- "$scratch"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

routes=$(ip -4 route show table all match "$guest_ip/32")
if [[ -n $(awk '$1 != "default"' <<<"$routes") ]]; then
  echo "The runner already has a route to $guest_ip. Re-run to select a fresh subnet." >&2
  exit 1
fi
sudo -n ip netns add "$guest"
has_guest=true
sudo -n ip link add "$host_link" type veth peer name "$guest_link" netns "$guest"
has_link=true
sudo -n ip address add "$host_ip/30" dev "$host_link"
sudo -n ip link set "$host_link" up
sudo -n ip -n "$guest" address add "$guest_ip/30" dev "$guest_link"
sudo -n ip -n "$guest" link set "$guest_link" up
sudo -n ip -n "$guest" link set lo up

as_runner=(setpriv --reuid "$(id -u)" --regid "$(id -g)" --init-groups)
coproc GUEST {
  exec sudo -n ip netns exec "$guest" "${as_runner[@]}" timeout --kill-after=5s 15m \
    python3 -u test/browser/lan/fixture.py "$guest_ip" >"$scratch/fixture.log" 2>&1
}
fixture_pid=$GUEST_PID
fixture_input=${GUEST[1]}

printf 'Source checkout %s\nLAN fixture %s in %s, daemon source %s via %s\n' \
  "$(git rev-parse HEAD)" "$target" "$guest" "$host_ip" "$host_link"
ip -4 route get "$guest_ip"
# The fixture prints its ready message after bind/listen. The curl is then the sole preflight hit.
for _ in {1..50}; do
  if grep -qx 'ready' "$scratch/fixture.log" 2>/dev/null; then
    break
  fi
  kill -0 "$fixture_pid"
  sleep 0.1
done
curl --noproxy '*' --silent --show-error --fail --max-time 5 \
  --user-agent 'SessionBay LAN preflight' "$target" >"$scratch/preflight.html"
grep -Fq '<title>SessionBay LAN fixture</title>' "$scratch/preflight.html"
echo "Direct HTTP to $target passed"

# A private PID namespace bounds even detached daemon and Chromium children if the test times out.
# Run the viewer and its private daemon as the runner user, in the same network as the direct probe.
sudo -n unshare --pid --fork --kill-child --mount-proc "${as_runner[@]}" env \
  "HOME=$HOME" "PATH=$PATH" "TMPDIR=$scratch" \
  "PLAYWRIGHT_BROWSERS_PATH=${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}" \
  "SESSIONBAY_E2E_BIN=$binary" "SESSIONBAY_LAN_RESULTS=${SESSIONBAY_LAN_RESULTS:-$scratch/results}" \
  "SESSIONBAY_LAN_TARGET=$target" "SESSIONBAY_LAN_SOURCE=$host_ip" \
  "SESSIONBAY_LAN_HITS=$scratch/fixture.log" \
  timeout --signal=INT --kill-after=20s 13m "$viewer" test \
    --config test/browser/lan/playwright.config.ts
