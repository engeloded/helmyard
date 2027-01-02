#!/bin/sh
# Signs the draft that the release workflow made, publishes it, and moves the branch release to the latest
# release:
#
#   packaging/sign-release.sh [--no-rebuild] v1.2.0 [KEYFILE]
#
# It is for the maintainer's own Linux or Mac, which has the private key. It builds the tagged commit of
# this clone again, and signs only when that gives the very files of the draft. That needs git, make, Go,
# Node 22 and the network. Without them, or with --no-rebuild, it needs only gh (logged in) and
# ssh-keygen, and asks first. KEYFILE is ~/.ssh/sessionbay-release-main if not given. See
# docs/releasing.md.
set -eu

die() {
    echo "sign-release: $1" >&2
    exit 1
}

export GH_REPO=engeloded/sessionbay
namespace=sessionbay-release

sha256() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

# keys_at writes the keys that a version trusts to the file $2, as ssh-keygen verifies with them.
keys_at() {
    if ! gh api -H 'Accept: application/vnd.github.raw' \
        "repos/$GH_REPO/contents/internal/update/release-keys?ref=$1" >"$work/raw" 2>"$work/error"; then
        # A version from before there were keys lacks the file.
        grep -q 'HTTP 404' "$work/error" || die "cannot read the keys of $1: $(cat "$work/error")"
        : >"$work/raw"
    fi
    awk -v use="release namespaces=\"$namespace\"" '$1 == "ssh-ed25519" { print use, $1, $2 }' "$work/raw" >"$2"
}

# fits says whether the new signature is by one of the keys in the file $1.
fits() {
    ssh-keygen -Y verify -f "$1" -I release -n "$namespace" -s "$work/files/SHA256SUMS.sig" \
        <"$work/files/SHA256SUMS" >/dev/null 2>&1
}

show_keys() {
    [ -s "$1" ] || echo "  (none)"
    cut -d ' ' -f 3- "$1" | while read -r key; do
        echo "$key" >"$work/key.pub"
        echo "  $(ssh-keygen -l -f "$work/key.pub")"
    done
}

# rebuild builds the tagged commit in a clone of its own, and compares.
rebuild() {
    echo "Building $tag again to compare it. This takes some minutes ..."
    git clone -q --no-checkout "$clone" "$work/source"
    git -C "$work/source" checkout -q --detach "$commit"
    make -C "$work/source" release VERSION="$version" >"$work/log" 2>&1 || {
        tail -n 30 "$work/log" >&2
        die "the build of $tag failed: nothing was signed"
    }
    diff "$work/source/dist/SHA256SUMS" "$work/files/SHA256SUMS" ||
        die "the draft (>) is not what $commit gives here (<): nothing was signed. Is Node 22 used? If so, do not trust the draft"
    echo "The draft is exactly what $commit gives."
}

# why_not prints why it cannot be built again here, if so.
why_not() {
    if [ "$build" = no ]; then
        echo "--no-rebuild was given"
        return
    fi
    for program in git make go node npm; do
        command -v "$program" >/dev/null 2>&1 || {
            echo "there is no $program"
            return
        }
    done
    [ -n "$clone" ] || echo "this script is not in a clone of the repository"
}

build=yes
if [ "${1:-}" = --no-rebuild ]; then
    build=no
    shift
fi
tag=${1:-}
key=${2:-$HOME/.ssh/sessionbay-release-main}
number='(0|[1-9][0-9]*)'
stable="v$number\\.$number\\.$number"
if echo "$tag" | grep -Eqx "$stable"; then
    prerelease=false
elif echo "$tag" | grep -Eqx "$stable-(alpha|beta|rc)\\.$number"; then
    prerelease=true
else
    die "give the tag, such as v1.2.0"
fi
version=${tag#v}
for program in gh ssh-keygen; do
    command -v "$program" >/dev/null 2>&1 || die "$program is needed"
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$work/files"

draft=$(gh release view "$tag" --json isDraft --jq .isDraft) || die "there is no release $tag: did its workflow end well?"
[ "$draft" = true ] || die "$tag is published already, and a published release is not changed"
commit=$(gh api "repos/$GH_REPO/commits/$tag" --jq .sha)
echo "$tag is the commit $commit"
clone=$(git -C "$(dirname -- "$0")" rev-parse --show-toplevel 2>/dev/null || true)
reason=$(why_not)
if [ -z "$reason" ]; then
    # The tag of this clone, and not that of GitHub, says what is to be released.
    own=$(git -C "$clone" rev-parse -q --verify "refs/tags/$tag^{commit}") ||
        die "this clone has no tag $tag: run it where you made the tag, or fetch the tag and look at its commit"
    [ "$own" = "$commit" ] || die "$tag is $own in this clone: somebody moved the tag, or you did"
fi

gh release download "$tag" --dir "$work/files"
rm -f "$work/files/SHA256SUMS.sig" # of a run that did not get to the end
archives=$(for system in darwin-amd64 darwin-arm64 linux-amd64; do echo "sessionbay-$version-$system.tar.gz"; done)
scripts=$(cd "$(dirname -- "$0")" && ls migrate-*.sh)
[ "$(cd "$work/files" && find . -type f | sed 's,^\./,,' | LC_ALL=C sort)" = "SHA256SUMS
install.sh
$scripts
$archives" ] || die "the draft has not just the files of $version"
[ "$(cut -c 67- "$work/files/SHA256SUMS" | LC_ALL=C sort)" = "install.sh
$scripts
$archives" ] || die "SHA256SUMS does not name just the files of $version"
(cd "$work/files" && sha256 -c SHA256SUMS) || die "a file does not have its checksum: nothing was signed"

if [ -z "$reason" ]; then
    rebuild
else
    echo "WARNING: $reason, so nobody checks that these files were made from the source of $tag."
    echo "You would sign whatever GitHub holds. Somebody who controls the repository there can have changed it."
    printf 'Type unchecked to sign it all the same: '
    read -r answer || answer=
    [ "$answer" = unchecked ] || die "nothing was signed"
fi

# The newest release is what most people update from, so it has to trust this signature.
newest=$(gh release list --exclude-drafts --exclude-pre-releases --limit 1000 --json tagName --jq '.[].tagName')
newest=$(echo "$newest" | grep -Ex "$stable" | sed 's/^v//' | sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1)
keys_at "$tag" "$work/signers"
[ -s "$work/signers" ] || die "$tag has no key in internal/update/release-keys"
: >"$work/before"
if [ -n "$newest" ]; then keys_at "v$newest" "$work/before"; fi
if ! cmp -s "$work/before" "$work/signers"; then
    echo "This release changes the keys that SessionBay trusts, from"
    show_keys "$work/before"
    echo "to"
    show_keys "$work/signers"
    printf 'Did you change them? Type yes to go on: '
    read -r answer || answer=
    [ "$answer" = yes ] || die "nothing was signed"
fi

# Only now, so that a stick with the key need not be there while the build runs code of others.
if [ ! -f "$key" ]; then
    printf 'There is no key %s. If it is on a stick, plug it in now, and press Enter: ' "$key"
    read -r answer || echo
fi
[ -f "$key" ] || die "there is no key $key: give its file after the tag. Nothing was signed"
ssh-keygen -Y sign -f "$key" -n "$namespace" "$work/files/SHA256SUMS" || die "nothing was signed"
fits "$work/signers" || die "$tag itself does not trust this key: nothing was published"
if [ -s "$work/before" ]; then
    fits "$work/before" || die "v$newest does not trust this key and could not update: sign with a key that it has. Nothing was published"
fi

# A fix for an older version must not become the latest release.
latest=false
if [ "$prerelease" = false ] &&
    [ "$(printf '%s\n%s\n' "$newest" "$version" | sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1)" = "$version" ]; then
    latest=true
fi
gh release upload "$tag" "$work/files/SHA256SUMS.sig" --clobber
gh release edit "$tag" --draft=false --prerelease="$prerelease" --latest="$latest"
echo "$tag is signed and published."

# The branch release is the latest release. This login moves it, since the token of a workflow may not
# bring changes of .github/workflows to a branch. Never with force. The release is out by now, so a
# failure here is only told.
if [ "$latest" = true ]; then
    if gh api --silent --method PATCH "repos/$GH_REPO/git/refs/heads/release" -f sha="$commit" -F force=false; then
        echo "The branch release is at $tag."
    else
        echo "sign-release: WARNING: the branch release did not move to $tag. Move it yourself, in a clone:" >&2
        echo "  git fetch origin && git push origin $commit:refs/heads/release" >&2
    fi
fi
