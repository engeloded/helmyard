#!/bin/sh
# Builds dist/sessionbay-VERSION-OS-ARCH.tar.gz for Linux x86_64 and for both Macs,
# dist/install.sh, which downloads and installs them, the migration script and dist/SHA256SUMS, from a clean tree. The same
# commit gives the same bytes, on Linux and on a Mac: sign-release.sh compares them before it signs.
# It runs with GNU and BSD tools. "make release" builds the web pages first.
set -eu
export LC_ALL=C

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

# What the program would refuse, or what would end the quotes in install.sh, is no key.
keys=internal/update/release-keys
if grep -Eqv '^(#.*|[[:space:]]*|ssh-ed25519 [A-Za-z0-9+/=]+( [A-Za-z0-9@._-]+)?)$' "$keys"; then
    die "$keys has a line that is no ed25519 public key"
fi

# The files are dated as the commit is.
stamp=$(git log -1 --format=%ct)

# Exactly the Go that go.mod names, and none of this machine's settings that change a program.
GOTOOLCHAIN=$(awk '$1 == "toolchain" { print $2 }' go.mod)
[ -n "$GOTOOLCHAIN" ] || die "go.mod names no toolchain"
export GOTOOLCHAIN GOENV=off GOWORK=off GOFLAGS='' GOEXPERIMENT='' GOFIPS140=off GOAMD64=v1 GOARM64=v8.0

sha256() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p dist

targets="linux-amd64 darwin-arm64 darwin-amd64"

# No release is built with a known hole that the program can reach, in the Go library or in a
# module. The scanner is installed first and then told the toolchain of the build: "go run" of
# its latest version can switch to a newer Go, and scan that library instead.
toolchain=$(go env GOVERSION)
scanner=${SESSIONBAY_GOVULNCHECK:-}
if [ -z "$scanner" ]; then
    GOBIN=$work GOOS='' GOARCH='' GOFLAGS='' go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
    scanner=$work/govulncheck
fi
for target in $targets; do
    echo "release: govulncheck, $toolchain, $target" >&2
    CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} GOFLAGS='' GOTOOLCHAIN=$toolchain "$scanner" ./... >&2 ||
        die "govulncheck failed or found vulnerabilities for $target"
done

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
    echo "SessionBay contains the following software. Its own licence is in LICENSE and NOTICE."
    title "The Go programming language, https://go.dev"
    licences "$(go env GOROOT)"
    for target in $targets; do
        CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} GOFLAGS='' go list -deps \
            -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/sessionbay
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
    title "Chromium DevTools frontend and dependencies, see source links in NOTICE"
    tar -xOzf internal/browser/assets/devtools.tar.gz licenses
}
# Not in a pipe or a condition, where a failure would not end this script.
notices >"$work/THIRD_PARTY_LICENSES"

go build -o "$work/pack" ./packaging/pack
sums=
for target in $targets; do
    os=${target%-*}
    arch=${target#*-}
    name=sessionbay-$version-$target
    mkdir "$work/$name"

    # Go's linker signs a darwin-arm64 program ad hoc, without which a Mac does not run it.
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOFLAGS='' go build -trimpath -buildvcs=false \
        -ldflags "-s -w -X main.version=$version -X main.commit=$commit" -o "$work/$name/sessionbay" ./cmd/sessionbay

    # Each page must be part of the program.
    (cd "$pages" && find . -type f ! -name .gitkeep) | while read -r page; do
        grep -qaF -- "dist/${page#./}" "$work/$name/sessionbay" || die "the program lacks the web page ${page#./}"
    done

    # And each file of the ticket engine.
    for file in tasks/taskctl.py tasks/requirements.txt tasks/requirements-macos.txt tasks/sessionbay_tasks/*.py; do
        grep -qaF -- "${file#tasks/}" "$work/$name/sessionbay" || die "the program lacks $file"
    done

    sed -e "s/^os=.*/os=$os/" -e "s/^arch=.*/arch=$arch/" packaging/install.sh >"$work/$name/install.sh"
    cp packaging/INSTALL LICENSE NOTICE "$work/THIRD_PARTY_LICENSES" "$work/$name/"
    chmod 755 "$work/$name" "$work/$name/sessionbay" "$work/$name/install.sh"
    chmod 644 "$work/$name/INSTALL" "$work/$name/LICENSE" "$work/$name/NOTICE" "$work/$name/THIRD_PARTY_LICENSES"

    # The names are given in order, and the folder alone without what is in it.
    set -- "$name" "$name/INSTALL" "$name/LICENSE" "$name/NOTICE" "$name/THIRD_PARTY_LICENSES" "$name/sessionbay" "$name/install.sh"
    "$work/pack" "dist/$name.tar.gz" "$stamp" "$work" "$@"
    sums="$sums $name.tar.gz"
    echo "dist/$name.tar.gz"
done
# install.sh gets the keys that the program has.
trusted=$(awk '$1 == "ssh-ed25519" { print $1, $2 }' "$keys")
while IFS= read -r line; do
    if [ "$line" = "release_keys='@RELEASE_KEYS@'" ]; then line="release_keys='$trusted'"; fi
    printf '%s\n' "$line"
done <install.sh >dist/install.sh
if grep -q '@RELEASE_KEYS@' dist/install.sh; then die "install.sh did not get the release keys"; fi
chmod 755 dist/install.sh
echo dist/install.sh
# The scripts that move an install of an earlier kind are published beside it.
scripts=
for script in packaging/migrate-*.sh; do
    cp "$script" dist/
    chmod 755 "dist/${script##*/}"
    scripts="$scripts ${script##*/}"
    echo "dist/${script##*/}"
done
# shellcheck disable=SC2086 # one word for each file
(cd dist && sha256 $sums install.sh $scripts >SHA256SUMS)
