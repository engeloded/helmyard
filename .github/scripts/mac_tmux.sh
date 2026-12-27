#!/bin/bash
# Installs tmux on a Mac of CI. Homebrew has no built packages for Intel any more, and compiles tmux
# there together with all that it needs to compile, for longer than a job may take. So on Intel only
# tmux and libevent are compiled, from their own releases.
set -euo pipefail

tmux_version=3.8a
tmux_sum=fabf29af2d69e2760f3d07aed912f281907290a25ec4459e31e4b8cff154d0c9
libevent_version=2.1.13-stable
libevent_sum=f7e9383b8c0baa81b687e5b5eecc01beefaf1b19b64151d95ed61647fe7a315c

if [ "$(uname -m)" != x86_64 ]; then
    brew install --quiet tmux
    tmux -V
    exit
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"

fetch() { # URL SHA256
    curl -fsSL --retry 5 --retry-all-errors -o source.tar.gz "$1"
    echo "$2  source.tar.gz" | shasum -a 256 -c -
    tar -xzf source.tar.gz
}

fetch "https://github.com/libevent/libevent/releases/download/release-$libevent_version/libevent-$libevent_version.tar.gz" "$libevent_sum"
(
    cd "libevent-$libevent_version"
    ./configure --quiet --prefix="$work/libevent" --disable-shared --disable-openssl --disable-samples \
        --disable-libevent-regress
    make -s -j4
    make -s install
)

fetch "https://github.com/tmux/tmux/releases/download/$tmux_version/tmux-$tmux_version.tar.gz" "$tmux_sum"
(
    cd "tmux-$tmux_version"
    LIBEVENT_CORE_CFLAGS="-I$work/libevent/include" LIBEVENT_CORE_LIBS="$work/libevent/lib/libevent_core.a" \
        ./configure --quiet --prefix=/usr/local --disable-utf8proc --disable-jemalloc
    make -s -j4
    sudo mkdir -p /usr/local/bin
    sudo install -m 755 tmux /usr/local/bin/tmux
)
tmux -V
