#!/usr/bin/env bash
set -euo pipefail

inspector_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo_dir="$(cd -- "$inspector_dir/../../.." && pwd)"
display_dir="$(mktemp -d "${TMPDIR:-/tmp}/sessionbay-x11.XXXXXX")"
display_pid=
cleanup() {
  if [[ -n "$display_pid" ]]; then
    kill "$display_pid" 2>/dev/null || true
    wait "$display_pid" 2>/dev/null || true
  fi
  rm -rf -- "$display_dir"
}
trap cleanup EXIT

export SESSIONBAY_X11_PROBE="$display_dir/probe"
export XAUTHORITY="$display_dir/xauthority"
cc -O2 -Wall -Wextra -Werror "$inspector_dir/display-probe.c" -lX11 -o "$SESSIONBAY_X11_PROBE"
# MIT-MAGIC-COOKIE-1, FamilyWild, for this private Unix display only.
node --input-type=module - "$XAUTHORITY" <<'JS'
import { randomBytes } from 'node:crypto'
import { writeFileSync } from 'node:fs'
const fields = [Buffer.alloc(0), Buffer.alloc(0), Buffer.from('MIT-MAGIC-COOKIE-1'), randomBytes(16)]
const content = [Buffer.from([255, 255])]
for (const field of fields) {
  const length = Buffer.alloc(2)
  length.writeUInt16BE(field.length)
  content.push(length, field)
}
writeFileSync(process.argv[2], Buffer.concat(content), { flag: 'wx', mode: 0o600 })
JS
Xvfb -screen 0 1800x1100x24 -nolisten tcp -auth "$XAUTHORITY" -displayfd 3 3>"$display_dir/display" &
display_pid=$!
# A busy machine can take several seconds to start it.
for ((attempt=0; attempt<600; attempt++)); do
  if [[ -s "$display_dir/display" ]]; then break; fi
  kill -0 "$display_pid"
  sleep 0.05
done
display_number="$(cat "$display_dir/display")"
[[ "$display_number" =~ ^[0-9]+$ ]] || { echo 'The private X11 display did not start' >&2; exit 1; }
export DISPLAY=":$display_number"

cd -- "$repo_dir"
status=0
web/node_modules/.bin/playwright test --config test/browser/inspector/playwright.config.ts \
  --project chromium --grep @browser-motion "$@" || status=$?
printf 'External Browser motion Playwright exit code %s\n' "$status"
if [[ -n "${SESSIONBAY_INSPECTOR_RESULTS:-}" ]]; then
  mkdir -p -- "$SESSIONBAY_INSPECTOR_RESULTS"
  printf 'playwright_exit_code=%s\n' "$status" > "$SESSIONBAY_INSPECTOR_RESULTS/display-result.txt"
fi
exit "$status"
