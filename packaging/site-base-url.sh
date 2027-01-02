#!/bin/sh
# Changes the address of the website in every file of site/, when it moves:
# packaging/site-base-url.sh https://engeloded.github.io/sessionbay/ https://new.example.com/
set -eu
cd "$(dirname "$0")/../site"
grep -rlF --include='*.html' --include='*.xml' --include='*.txt' "$1" . | while read -r f; do sed -i "s|$1|$2|g" "$f"; done
