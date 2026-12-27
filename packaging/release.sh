#!/bin/sh
# Builds dist/helmyard-VERSION-OS-ARCH.tar.gz for Linux x86_64 and for both Macs,
# dist/install.sh, which downloads and installs them, and dist/SHA256SUMS, from a clean tree. The same commit gives the same bytes. It runs with GNU
# and BSD tools. "make release" builds the web pages first.
set -eu

die() {
    echo "release: $1" >&2
    exit 1
}

cd "$(dirname -- "$0")/.."
version=${1:-}
echo "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?' ||
    die "give the version as x.y.z, or x.y.z-rc.n for a prerelease"
[ -z "$(git status --porcelain)" ] || die "the tree is not clean: commit first"
commit=$(git rev-parse HEAD)
pages=internal/webui/dist
[ -f "$pages/index.html" ] || die "the web pages are not built: run make release"
[ -f "$pages/licences/npm-packages.txt" ] || die "the web pages lack the licences of their packages: run make release"

# The files are dated as the commit is.
stamp=$(TZ=UTC git log -1 --format=%cd --date=format-local:%Y%m%d%H%M.%S)

sha256() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p dist

targets="linux-amd64 darwin-arm64 darwin-amd64"

# title names what the licences after it are of.
title() { printf '\n%s\n%s\n\n' "$1" "$(echo "$1" | sed 's/./=/g')"; }

# licences prints the licence files of a folder, and fails without one.
licences() {
    find "$1" -maxdepth 1 -type f \( -iname '*licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) |
        LC_ALL=C sort >"$work/files"
    [ -s "$work/files" ] || die "no licence in $1"
    while read -r file; do
        cat "$file"
        echo
    done <"$work/files"
}

# What the program is made of, for all the systems: Go, its modules, and what the pages bundle.
notices() {
    echo "Helmyard contains the following software. Its own licence is in LICENSE and NOTICE."
    title "The Go programming language, https://go.dev"
    licences "$(go env GOROOT)"
    for target in $targets; do
        CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} GOFLAGS='' go list -deps \
            -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/helmyard
    done >"$work/listed"
    LC_ALL=C sort -u "$work/listed" >"$work/modules"
    while read -r module number dir; do
        title "$module $number"
        licences "$dir"
    done <"$work/modules"
    for file in "$pages"/licences/*.txt; do
        title "In the web pages: $(basename "$file" .txt)"
        cat "$file"
    done
}
# Not in a pipe or a condition, where a failure would not end this script.
notices >"$work/THIRD_PARTY_LICENSES"

sums=
for target in $targets; do
    os=${target%-*}
    arch=${target#*-}
    name=helmyard-$version-$target
    mkdir "$work/$name"

    # Go's linker signs a darwin-arm64 program ad hoc, without which a Mac does not run it.
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOFLAGS='' go build -trimpath -buildvcs=false \
        -ldflags "-s -w -X main.version=$version -X main.commit=$commit" -o "$work/$name/helmyard" ./cmd/helmyard

    # Each page must be part of the program.
    (cd "$pages" && find . -type f ! -name .gitkeep) | while read -r page; do
        grep -qaF -- "dist/${page#./}" "$work/$name/helmyard" || die "the program lacks the web page ${page#./}"
    done

    # And each file of the ticket engine.
    for file in tasks/taskctl.py tasks/requirements.txt tasks/requirements-macos.txt tasks/helmyard_tasks/*.py; do
        grep -qaF -- "${file#tasks/}" "$work/$name/helmyard" || die "the program lacks $file"
    done

    sed -e "s/^os=.*/os=$os/" -e "s/^arch=.*/arch=$arch/" packaging/install.sh >"$work/$name/install.sh"
    cp packaging/INSTALL LICENSE NOTICE "$work/THIRD_PARTY_LICENSES" "$work/$name/"
    chmod 755 "$work/$name" "$work/$name/helmyard" "$work/$name/install.sh"
    chmod 644 "$work/$name/INSTALL" "$work/$name/LICENSE" "$work/$name/NOTICE" "$work/$name/THIRD_PARTY_LICENSES"
    TZ=UTC touch -t "$stamp" "$work/$name"/* "$work/$name"

    # The names are given in order, and the folder alone without what is in it.
    set -- "$name" "$name/INSTALL" "$name/LICENSE" "$name/NOTICE" "$name/THIRD_PARTY_LICENSES" "$name/helmyard" "$name/install.sh"
    if tar --version 2>/dev/null | grep -q 'GNU tar'; then
        tar -C "$work" --format=ustar --owner=0 --group=0 --numeric-owner --no-recursion -cf "$work/$name.tar" "$@"
    else
        COPYFILE_DISABLE=1 tar -C "$work" --format ustar --uid 0 --gid 0 --numeric-owner -n -cf "$work/$name.tar" "$@"
    fi
    gzip -9 -n <"$work/$name.tar" >"dist/$name.tar.gz"
    sums="$sums $name.tar.gz"
    echo "dist/$name.tar.gz"
done
cp install.sh dist/install.sh
chmod 755 dist/install.sh
echo dist/install.sh
# shellcheck disable=SC2086 # one word for each archive
(cd dist && sha256 $sums install.sh >SHA256SUMS)
