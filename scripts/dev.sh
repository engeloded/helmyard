#!/usr/bin/env bash
# Worktrees and scratch folders in .dev/ of the main checkout. docs/agents.md says what goes where.
set -euo pipefail

usage() {
    cat >&2 <<'TEXT'
usage: scripts/dev.sh new BRANCH [BASE]   make a worktree; BASE is origin/develop unless given
       scripts/dev.sh rm NAME             remove a worktree without changes; its branch stays
       scripts/dev.sh tmp NAME            make a folder for scratch files
       scripts/dev.sh status              list the worktrees and the sizes
TEXT
    exit 2
}

fail() {
    echo "dev.sh: $*" >&2
    exit 1
}

# A name becomes one folder in .dev/, never a path.
check_name() {
    [[ $1 =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]] || fail "not a name: $1"
}

# The first worktree that git lists is the main checkout.
main=$(git worktree list --porcelain | sed -n '1s/^worktree //p')
dev=$main/.dev

prepare() {
    mkdir -p "$dev/worktrees" "$dev/tmp" "$dev/out" "$dev/notes"
    # Hides .dev/ also from branches whose .gitignore does not have it yet.
    [[ -e $dev/.gitignore ]] || echo '*' >"$dev/.gitignore"
}

new() {
    local branch=$1 base=${2:-origin/develop}
    git check-ref-format --branch "$branch" >/dev/null 2>&1 || fail "not a branch name: $branch"
    local name=${branch//\//-}
    check_name "$name"
    local path=$dev/worktrees/$name
    [[ ! -e $path ]] || fail "$path exists"
    prepare
    if git show-ref --verify --quiet "refs/heads/$branch"; then
        [[ $# -eq 1 ]] || fail "the branch $branch exists, so it cannot start from $base"
        git worktree add --quiet "$path" "$branch" >&2
    else
        [[ $base != origin/* ]] || git fetch --quiet origin "${base#origin/}" >&2
        git worktree add --quiet --no-track -b "$branch" "$path" "$base" >&2
    fi
    echo "$path"
}

remove() {
    check_name "$1"
    # Git refuses when files were changed or added.
    git -C "$main" worktree remove "$dev/worktrees/$1"
}

scratch() {
    check_name "$1"
    prepare
    mktemp -d "$dev/tmp/$1.XXXXXX"
}

status() {
    prepare
    local path branch changes merged
    while IFS= read -r path; do
        if [[ ! -d $path ]]; then
            printf '%s\tfolder is missing\n' "$path"
            continue
        fi
        branch=$(git -C "$path" branch --show-current)
        changes=$(git -C "$path" status --porcelain | wc -l | tr -d ' ')
        merged=
        ! git -C "$path" merge-base --is-ancestor HEAD origin/develop 2>/dev/null || merged=', in develop'
        printf '%s\t%s\t%s changed%s\n' "$path" "${branch:-(no branch)}" "$changes" "$merged"
    done < <(git worktree list --porcelain | sed -n 's/^worktree //p')
    echo
    du -sh "$dev"/*
}

case "${1:-}:$#" in
new:2 | new:3) new "${@:2}" ;;
rm:2) remove "$2" ;;
tmp:2) scratch "$2" ;;
status:1) status ;;
*) usage ;;
esac
