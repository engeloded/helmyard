#!/bin/sh
# Installs the newest release of Helmyard for the user who runs it, or upgrades to it:
#
#   curl -fsSL https://github.com/engeloded/helmyard/releases/latest/download/install.sh | sh
#
# With answers for the installer (helmyard install):  ... | sh -s -- --no-service
# It needs no root. It downloads one archive, compares its checksum and runs the installer in it.
set -eu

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

# target prints the system as the archives name it.
target() {
    machine=$(uname -m)
    case $(uname -s) in
    Linux)
        case $machine in
        x86_64 | amd64) echo linux-amd64 ;;
        *) die "there is no Helmyard for Linux on $machine, only on x86_64" ;;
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
    *) die "Helmyard runs on Linux and macOS only" ;;
    esac
}

# asks says that the user gave no answer about VS Code.
asks() {
    for answer in "$@"; do
        case $answer in --vscode | --no-vscode) return 1 ;; esac
    done
}

main() {
    releases=https://github.com/engeloded/helmyard/releases
    scheme=https
    # For tests: a server on this machine, and no other.
    only_tests="HELMYARD_RELEASES_URL is for tests: it needs an address such as http://127.0.0.1:8000"
    port=${HELMYARD_RELEASES_URL:-}
    port=${port#http://127.0.0.1:}
    case ${HELMYARD_RELEASES_URL:-} in
    '') ;;
    "http://127.0.0.1:$port")
        case $port in
        '' | *[!0-9]*) die "$only_tests" ;;
        esac
        releases=$HELMYARD_RELEASES_URL/releases
        scheme=http
        ;;
    *) die "$only_tests" ;;
    esac

    [ "$(id -u)" != 0 ] || die "do not run this as root: it installs for the user who runs it"
    system=$(target)

    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    trap 'exit 1' HUP INT TERM

    # The checksums name the archive, and so the newest version.
    get "$releases/latest/download/SHA256SUMS" "$work/SHA256SUMS"
    line=$(grep -E "^[0-9a-f]{64} [ *]helmyard-[0-9]+\.[0-9]+\.[0-9]+-$system\.tar\.gz\$" "$work/SHA256SUMS" | head -n 1)
    [ -n "$line" ] || die "the newest release has nothing for $system"
    want=${line%% *}
    archive=${line##*[ *]}
    name=${archive%.tar.gz}
    version=${name#helmyard-}
    version=${version%-"$system"}

    echo "Downloading Helmyard $version for $system ..."
    get "$releases/download/v$version/$archive" "$work/$archive"
    got=$(checksum "$work/$archive")
    [ "$got" = "$want" ] || die "the checksum of $archive is $got and not $want: nothing was installed"
    tar -xzf "$work/$archive" -C "$work"

    # The script itself comes through the standard input, so the answers come from the terminal.
    status=0
    if [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
        sh "$work/$name/install.sh" "$@" </dev/tty || status=$?
    else
        if asks "$@"; then set -- "$@" --no-vscode; fi
        sh "$work/$name/install.sh" "$@" </dev/null || status=$?
    fi
    if [ "$status" != 0 ]; then
        echo "Helmyard was not installed. Mend what is said above, then run this again." >&2
        exit "$status"
    fi
    case ":$PATH:" in
    *":$HOME/.local/bin:"*) ;;
    *)
        # shellcheck disable=SC2088 # it is shown, not used
        case ${SHELL:-} in
        */zsh) profile='~/.zshrc' ;;
        *) profile='~/.profile' ;;
        esac
        echo "To run helmyard by its name, add its folder to your PATH and open a new terminal:"
        echo "  echo 'export PATH=\"\$HOME/.local/bin:\$PATH\"' >> $profile"
        ;;
    esac
}

main "$@"
