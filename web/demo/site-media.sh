#!/usr/bin/env bash
# Takes the pictures of the website anew, and the frames of its clips: SITE_WORK=DIR web/demo/site-media.sh
#
# They stay in DIR/out as PNG and JPEG. Look at them, then convert by hand what site/ needs: pictures to
# WebP of the same name and size as the one they replace, frames to site/video (make-media.sh shows how).
#
# Needs Linux with bubblewrap, tmux, git, python3, a built program ("make build") and
# Playwright's Chromium ("cd web && npx playwright install chromium").
#
# The app runs in a sandbox of bubblewrap: a home folder /home/demo of its own, another host name and
# no network but its own loopback. It cannot reach an installed Helmyard, your files or a model.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
node=$(dirname "$(dirname "$(readlink -f "$(command -v node)")")")
browsers=${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}
work=${SITE_WORK:?set it to a folder for the pictures}
mkdir -p "$work/out" "$work/etc"
printf 'demo:x:%s:%s::/home/demo:/bin/bash\n' "$(id -u)" "$(id -g)" >"$work/etc/passwd"
printf 'demo:x:%s:\n' "$(id -g)" >"$work/etc/group"
printf '127.0.0.1 localhost devbox\n' >"$work/etc/hosts"

bwrap --unshare-all --die-with-parent --new-session --clearenv --hostname devbox \
  --ro-bind /usr /usr --symlink usr/bin /bin --symlink usr/lib /lib --symlink usr/lib64 /lib64 \
  --proc /proc --dev /dev --tmpfs /tmp --tmpfs /home --dir /home/demo \
  --ro-bind "$work/etc/passwd" /etc/passwd --ro-bind "$work/etc/group" /etc/group \
  --ro-bind "$work/etc/hosts" /etc/hosts --ro-bind /etc/fonts /etc/fonts \
  --ro-bind-try /etc/ld.so.cache /etc/ld.so.cache --ro-bind-try /etc/alternatives /etc/alternatives \
  --ro-bind "$repo" /opt/helmyard --ro-bind "$node" /opt/node --ro-bind "$browsers" /opt/browsers \
  --bind "$work/out" /out --chdir /opt/helmyard/web \
  --setenv DEMO_SANDBOX 1 --setenv HOME /home/demo --setenv PATH /opt/node/bin:/usr/bin:/bin --setenv LANG C.UTF-8 \
  --setenv TZ "${DEMO_TZ:-UTC}" --setenv PLAYWRIGHT_BROWSERS_PATH /opt/browsers \
  -- /opt/node/bin/node node_modules/@playwright/test/cli.js test -c demo/site.config.ts "$@"

