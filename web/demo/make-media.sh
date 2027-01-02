#!/usr/bin/env bash
# Makes the pictures and the clips of the website anew, into site/img and site/video, and the clip of the
# README, which has captions. That one is uploaded to GitHub by hand: a README plays no committed video.
# site/img/share.png is not among them. Look at every picture and clip before you commit it.
#
# Needs Linux with bubblewrap, tmux, git, python3, ffmpeg, a built program ("make build") and
# Playwright's Chromium ("cd web && npx playwright install chromium").
#
# To record the desktop tour, set DEMO_CHROMIUM to the unpacked, pinned Linux
# Chromium distribution. The tour uses a labeled stand-in for VS Code.
#
# The app runs in a sandbox of bubblewrap: a home folder /home/demo of its own, another host name and
# no network but its own loopback. It cannot reach an installed SessionBay, your files or a model.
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

runtime=()
if [ -n "${DEMO_CHROMIUM:-}" ]; then
  runtime=(--ro-bind "$DEMO_CHROMIUM" /opt/chromium)
fi

bwrap --unshare-all --die-with-parent --new-session --clearenv --hostname devbox \
  --ro-bind /usr /usr --symlink usr/bin /bin --symlink usr/lib /lib --symlink usr/lib64 /lib64 \
  --proc /proc --dev /dev --tmpfs /tmp --tmpfs /home --dir /home/demo \
  --ro-bind "$work/etc/passwd" /etc/passwd --ro-bind "$work/etc/group" /etc/group \
  --ro-bind "$work/etc/hosts" /etc/hosts --ro-bind /etc/fonts /etc/fonts \
  --ro-bind-try /etc/ld.so.cache /etc/ld.so.cache --ro-bind-try /etc/alternatives /etc/alternatives \
  --ro-bind "$repo" /opt/sessionbay --ro-bind "$node" /opt/node --ro-bind "$browsers" /opt/browsers \
  "${runtime[@]}" --bind "$work/out" /out --chdir /opt/sessionbay/web \
  --setenv DEMO_SANDBOX 1 --setenv HOME /home/demo --setenv PATH /opt/node/bin:/usr/bin:/bin --setenv LANG C.UTF-8 \
  --setenv TZ "${DEMO_TZ:-UTC}" --setenv PLAYWRIGHT_BROWSERS_PATH /opt/browsers \
  -- /opt/node/bin/node node_modules/@playwright/test/cli.js test -c demo/playwright.config.ts "$@"

img=$repo/site/img
# A picture that the website has, in the size it has there. The first picture of a clip is its poster.
for png in "$work/out"/*.png; do
  [ -e "$png" ] || continue
  name=$(basename "${png%.png}")
  webp=$img/$name.webp
  case $name in
    look-phone-*) size=780x1520 ;;
    look-*) size=1000x640 ;;
    *)
      reference=$webp
      if [ ! -e "$reference" ]; then reference=$img/${name%%-*}-home.webp; fi
      size=$(ffprobe -v error -show_entries stream=width,height -of csv=p=0:s=x "$reference")
      ;;
  esac
  ffmpeg -v error -y -i "$png" -vf "scale=$size:flags=lanczos" -c:v libwebp -quality 82 "$webp"
done

# A clip of the parts of one shape, with or without the caption of each part above its pictures.
clip() { # the file, kind, width of a picture, its height, caption's height or nothing
  local file=$1 kind=$2 parts=$work/$2$5.txt part out at=0
  [ -d "$work/out/frames/$kind" ] || return 0
  if [ "$kind" = desk ] && [ -z "$5" ]; then
    printf 'WEBVTT\n' >"${file%.mp4}.vtt"
  fi
  for part in "$work/out/frames/$kind"/*/; do
    out=$work/$kind$5-$(basename "$part").mp4
    if [ -n "$5" ]; then
      ffmpeg -v error -y -f concat -safe 0 -i "$part/list.txt" -loop 1 -i "$part/caption.png" -filter_complex \
        "[0:v]fps=15,scale=$3:$4:flags=lanczos,setsar=1[picture];[1:v]fps=15,scale=$3:$5,setsar=1[caption];[caption][picture]vstack=shortest=1,format=yuv420p" \
        -c:v libx264 -crf 14 -preset fast "$out"
    else
      ffmpeg -v error -y -f concat -safe 0 -i "$part/list.txt" -vf "fps=15,scale=$3:$4:flags=lanczos,setsar=1,format=yuv420p" \
        -c:v libx264 -crf 14 -preset fast "$out"
      local duration next
      duration=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$out")
      next=$(python3 -c 'import sys; print(round(float(sys.argv[1]) + float(sys.argv[2]), 3))' "$at" "$duration")
      if [ "$kind" = phone ]; then
        echo "$kind: a part starts at $at seconds (data-at in site/index.html)"
      else
        python3 - "$at" "$next" "$part/caption.txt" >>"${file%.mp4}.vtt" <<'PYTHON'
import sys
from pathlib import Path

def stamp(seconds):
    minutes, milliseconds = divmod(round(float(seconds) * 1000), 60000)
    hours, minutes = divmod(minutes, 60)
    seconds, milliseconds = divmod(milliseconds, 1000)
    return f"{hours:02}:{minutes:02}:{seconds:02}.{milliseconds:03}"

print(f"\n{stamp(sys.argv[1])} --> {stamp(sys.argv[2])}")
print(Path(sys.argv[3]).read_text().rstrip())
PYTHON
      fi
      at=$next
    fi
    echo "file $out" >>"$parts"
  done
  ffmpeg -v error -y -f concat -safe 0 -i "$parts" \
    -c:v libx264 -crf 24 -preset veryslow -pix_fmt yuv420p -movflags +faststart -an "$file"
}
for kind in phone desk; do
  [ -d "$work/out/frames/$kind" ] || continue
  if [ "$kind" = phone ]; then size='780 1520'; else size='1400 874'; fi
  # shellcheck disable=SC2086 # two numbers
  clip "$repo/site/video/$kind.mp4" "$kind" $size ''
  [ -e "$repo/site/video/$kind.mp4" ] && ffmpeg -v error -y -i "$repo/site/video/$kind.mp4" -frames:v 1 -c:v libwebp -quality 82 "$img/$kind-poster.webp"
done
clip "$repo/web/demo/readme-clip.mp4" desk 1280 800 80
