#!/bin/sh
# Installs the newest release of SessionBay for the user who runs it, or upgrades to it:
#
#   curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/install.sh | sh
#
# With answers for the installer (sessionbay install):  ... | sh -s -- --no-service
# It needs no root. It downloads one archive, verifies the signature of the release and the archive's
# checksum, and runs the installer in it.
set -eu

# The public keys that may sign a release, one on each line. release.sh writes them here, from
# internal/update/release-keys. When it wrote none, releases are not signed yet.
release_keys='@RELEASE_KEYS@'

# All of it is in functions that the last line calls, so that a download which is cut off runs nothing.

die() {
    echo "install.sh: $1" >&2
    exit 1
}

# get downloads $1 to the file $2.
get() {
    # No wget: it cannot be kept from following a redirect to http.
    command -v curl >/dev/null 2>&1 || die "curl is needed: install it, then run this again"
    curl -fsSL --proto "=$scheme" --proto-redir "=$scheme" --retry 2 -o "$2" "$1" || die "cannot download $1"
}

checksum() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1
}

# verify ends the script unless one of the keys signed the checksums.
verify() {
    command -v ssh-keygen >/dev/null 2>&1 ||
        die "ssh-keygen is needed to verify the release: install OpenSSH (openssh-client), then run this again"
    echo "$release_keys" | while read -r key; do
        echo "release namespaces=\"sessionbay-release\" $key"
    done >"$work/signers"
    get "$releases/latest/download/SHA256SUMS.sig" "$work/SHA256SUMS.sig"
    ssh-keygen -Y verify -f "$work/signers" -I release -n sessionbay-release -s "$work/SHA256SUMS.sig" \
        <"$work/SHA256SUMS" >"$work/said" 2>&1 || {
        cat "$work/said" >&2
        die "the signature of the release is not valid, or ssh-keygen is older than 8.1: nothing was installed"
    }
}

# not_older ends the script when a newer SessionBay than $1 is installed: an old release has a valid
# signature too, and must not be passed off as the newest. A prerelease counts as the release that it leads to.
not_older() {
    installed=$("$HOME/.local/bin/sessionbay" version 2>/dev/null </dev/null | sed -n 's/^sessionbay \([0-9]*\.[0-9]*\.[0-9]*\)\(-[a-z]*\.[0-9]*\)\{0,1\} .*/\1/p') || return 0
    [ -n "$installed" ] || return 0
    newest=$(printf '%s\n%s\n' "$1" "$installed" | sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1)
    [ "$newest" = "$1" ] || die "SessionBay $installed is installed, and the release $1 is older: nothing was installed"
}

# target prints the system as the archives name it.
target() {
    machine=$(uname -m)
    case $(uname -s) in
    Linux)
        case $machine in
        x86_64 | amd64) echo linux-amd64 ;;
        *) die "there is no SessionBay for Linux on $machine, only on x86_64" ;;
        esac
        ;;
    Darwin)
        # A shell under Rosetta says x86_64 on an Apple processor too.
        if [ "$machine" = arm64 ] || [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
            echo darwin-arm64
        else
            echo darwin-amd64
        fi
        ;;
    *) die "SessionBay runs on Linux and macOS only" ;;
    esac
}

main() {
    releases=https://github.com/engeloded/sessionbay/releases
    scheme=https
    # For tests: a server on this machine, and no other.
    only_tests="SESSIONBAY_RELEASES_URL is for tests: it needs an address such as http://127.0.0.1:8000"
    port=${SESSIONBAY_RELEASES_URL:-}
    port=${port#http://127.0.0.1:}
    case ${SESSIONBAY_RELEASES_URL:-} in
    '') ;;
    "http://127.0.0.1:$port")
        case $port in
        '' | *[!0-9]*) die "$only_tests" ;;
        esac
        releases=$SESSIONBAY_RELEASES_URL/releases
        scheme=http
        ;;
    *) die "$only_tests" ;;
    esac

    case $release_keys in
    @*) die "this is the source of the installer: take the one of the releases page, $releases" ;;
    esac
    [ "$(id -u)" != 0 ] || die "do not run this as root: it installs for the user who runs it"
    system=$(target)

    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    trap 'exit 1' HUP INT TERM

    # The checksums name the archive, and so the newest version.
    get "$releases/latest/download/SHA256SUMS" "$work/SHA256SUMS"
    if [ -n "$release_keys" ]; then verify; fi
    line=$(grep -E "^[0-9a-f]{64} [ *]sessionbay-[0-9]+\.[0-9]+\.[0-9]+-$system\.tar\.gz\$" "$work/SHA256SUMS" | head -n 1)
    [ -n "$line" ] || die "the newest release has nothing for $system"
    want=${line%% *}
    archive=${line##*[ *]}
    name=${archive%.tar.gz}
    version=${name#sessionbay-}
    version=${version%-"$system"}
    if [ -n "$release_keys" ]; then not_older "$version"; fi

    echo "Downloading SessionBay $version for $system ..."
    get "$releases/download/v$version/$archive" "$work/$archive"
    got=$(checksum "$work/$archive")
    [ "$got" = "$want" ] || die "the checksum of $archive is $got and not $want: nothing was installed"
    tar -xzf "$work/$archive" -C "$work"
    # Only the download was asked for: the verified release is left in that folder, and nothing is installed.
    if [ -n "${SESSIONBAY_UNPACK_TO:-}" ]; then
        mv "$work/$name" "$SESSIONBAY_UNPACK_TO"
        return
    fi

    # The script itself comes through the standard input, so the answers come from the terminal. Without
    # one nothing is asked.
    status=0
    if [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
        sh "$work/$name/install.sh" "$@" </dev/tty || status=$?
    else
        sh "$work/$name/install.sh" "$@" </dev/null || status=$?
    fi
    # 5 is sessionbay's status for an address of --listen that did not work out. All else is done then.
    if [ "$status" = 5 ]; then
        exit 5
    fi
    if [ "$status" != 0 ]; then
        echo "SessionBay was not installed. Mend what is said above, then run this again." >&2
        exit "$status"
    fi
}

main "$@"
