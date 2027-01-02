#!/bin/sh
# Installs or upgrades SessionBay for the user who runs it. All of it is in the program:
# "./install.sh --help" lists the answers that can be given as flags.
set -eu

die() {
    echo "install.sh: $1" >&2
    exit 1
}

# What this archive is for. release.sh writes it.
os=linux
arch=amd64

here=$(dirname -- "$0")
machine=$(uname -m)
case $os in
linux)
    [ "$(uname -s)" = Linux ] || die "this archive is for Linux only"
    [ "$machine" = x86_64 ] || die "this archive is for x86_64 only"
    ;;
darwin)
    [ "$(uname -s)" = Darwin ] || die "this archive is for macOS only"
    # A shell under Rosetta says x86_64 on an Apple processor too.
    if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then machine=arm64; fi
    case $arch/$machine in
    arm64/arm64 | amd64/x86_64) ;;
    arm64/*) die "this archive is for Apple processors: take the darwin-amd64 one" ;;
    *) die "this archive is for Intel processors: take the darwin-arm64 one" ;;
    esac
    ;;
esac
[ "$(id -u)" != 0 ] || die "do not run this as root: it installs for the user who runs it"

# The program is not notarized: macOS would not run a copy that is marked as downloaded.
if [ "$os" = darwin ]; then xattr -d com.apple.quarantine "$here/sessionbay" 2>/dev/null || true; fi

exec "$here/sessionbay" install "$@"
