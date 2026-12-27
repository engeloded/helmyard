#!/usr/bin/env bash
# Makes the screenshots and the clip of the README anew, into docs/media.
#
# Needs Linux with bubblewrap, tmux, git, python3, ffmpeg, a built program ("make build") and
# Playwright's Chromium ("cd web && npx playwright install chromium").
#
# The app runs in a sandbox of bubblewrap: a home folder /home/demo of its own, another host name and
# no network but its own loopback. It cannot reach an installed Helmyard, your files or a model.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
node=$(dirname "$(dirname "$(readlink -f "$(command -v node)")")")
browsers=${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/out" "$work/etc"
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
  -- /opt/node/bin/node node_modules/@playwright/test/cli.js test -c demo/playwright.config.ts "$@"

media=$repo/docs/media
mkdir -p "$media"
# Only PNG, JPEG and GIF: GitHub's app for phones shows nothing else of a README.
for png in "$work"/out/*.png; do
  [ -e "$png" ] || continue
  ffmpeg -v error -y -i "$png" -q:v 3 -pix_fmt yuvj420p "$media/$(basename "${png%.png}").jpg"
done

frames=$work/out/frames
[ -d "$frames" ] || exit 0
# Each part is its caption above its pictures.
for part in "$frames"/*/; do
  name=$(basename "$part")
  ffmpeg -v error -y -f concat -safe 0 -i "$part/list.txt" -loop 1 -i "$part/caption.png" -filter_complex \
    '[0:v]fps=15,scale=780:1240:flags=lanczos,setsar=1[picture];[1:v]fps=15,scale=780:140,setsar=1[caption];[caption][picture]vstack=shortest=1,format=yuv420p' \
    -c:v libx264 -crf 14 -preset fast "$work/$name.mp4"
  echo "file $work/$name.mp4" >>"$work/parts.txt"
done
ffmpeg -v error -y -f concat -safe 0 -i "$work/parts.txt" \
  -c:v libx264 -crf 24 -preset veryslow -pix_fmt yuv420p -movflags +faststart -an "$media/demo.mp4"
# GitHub does not show a committed video inside a README, but it does a GIF.
ffmpeg -v error -y -i "$media/demo.mp4" -filter_complex \
  'fps=8,scale=480:-2:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle' \
  -loop 0 "$media/demo.gif"
du -h "$media"/*
