#!/usr/bin/env bash
# Makes the skills in .agents/skills/ known to Claude Code too. docs/agents.md says more.
#
# Codex reads .agents/skills/ by itself. Claude Code reads .claude/skills/, so each skill gets a link
# there. The links are committed: run this after you add, rename or remove a skill.
set -euo pipefail

check=false
case "$#:${1:-}" in
0:) ;;
1:--check) check=true ;;
*)
    echo "usage: scripts/skills.sh [--check]   --check changes nothing, and fails when a link is missing or left over" >&2
    exit 2
    ;;
esac

unset CDPATH # it could lead to another folder
cd "$(dirname -- "$0")/.."
source=.agents/skills
links=.claude/skills
problems=0

problem() {
    echo "skills.sh: $*" >&2
    problems=1
}

for dir in .claude "$links"; do
    if [[ -L $dir ]]; then
        problem "$dir is a link, so what is in it belongs to something else. Nothing was changed"
        exit 1
    fi
done

for text in "$source"/*/SKILL.md; do
    [[ -e $text ]] || continue
    name=$(basename "$(dirname "$text")")
    link=$links/$name
    target=../../$source/$name
    if [[ -L $link && $(readlink "$link") == "$target" ]]; then
        continue
    elif [[ -e $link || -L $link ]]; then
        problem "$link is not from this script, and was left as it is: $name is not installed for Claude Code"
    elif $check; then
        problem "$link is missing"
    else
        mkdir -p "$links"
        ln -s "$target" "$link"
        echo "added $link. Commit it with: git add -f $link"
    fi
done

# Only links that this script made, to skills that are gone.
for link in "$links"/*; do
    [[ -L $link && ! -e $link/SKILL.md && $(readlink "$link") == "../../$source/$(basename "$link")" ]] || continue
    if $check; then
        problem "$link leads to a skill that is gone"
    else
        rm "$link"
        echo "removed $link, whose skill is gone"
    fi
done

exit "$problems"
