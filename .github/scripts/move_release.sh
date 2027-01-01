#!/usr/bin/env bash
# Moves the branch release to a release that was just published, if that is the latest one. Never
# with force: what is no fast-forward fails. release.yml runs it.
#
# usage: GH_REPO=OWNER/REPO move_release.sh TAG
set -euo pipefail

fail() {
    echo "::error::$1"
    exit 1
}

tag=${1:-}
number='(0|[1-9][0-9]*)'
[[ $tag =~ ^v$number\.$number\.$number$ ]] || fail "'$tag' is no release vX.Y.Z"

# GitHub's latest release: never a draft or a prerelease.
latest=$(gh api "repos/$GH_REPO/releases/latest" --jq .tag_name)
if [[ $latest != "$tag" ]]; then
    echo "The latest release is $latest and not $tag: release stays where it is"
    exit 0
fi

commit=$(gh api "repos/$GH_REPO/commits/tags/$tag" --jq .sha)
status=$(gh api "repos/$GH_REPO/compare/release...$commit" --jq .status)
case $status in
identical)
    echo "release is at $tag already"
    exit 0
    ;;
ahead) ;;
*) fail "release cannot be fast-forwarded to $tag, which is '$status' of it. Look at what release has that $tag has not" ;;
esac

# GITHUB_TOKEN cannot be given the permission "workflows", without which GitHub may refuse to bring
# changes of .github/workflows to a branch.
gh api --silent --method PATCH "repos/$GH_REPO/git/refs/heads/release" -f sha="$commit" -F force=false ||
    fail "GitHub did not let this workflow move release to $tag, likely because the release changes .github/workflows. Move it yourself: git fetch origin && git push origin $commit:refs/heads/release"
echo "release is at $tag ($commit)"
