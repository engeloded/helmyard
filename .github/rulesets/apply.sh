#!/bin/sh
# Protects develop and the release tags on GitHub, and gives the workflows the least rights. Run it
# once by an admin of the repository, after its first push. It can be run again: a ruleset of the
# same name is replaced.
#
#   .github/rulesets/apply.sh OWNER/REPO
set -eu

repo=${1:?give the repository as OWNER/REPO}
cd "$(dirname -- "$0")"

branch=$(gh api "repos/$repo" --jq .default_branch)
[ "$branch" = develop ] || {
    echo "apply.sh: the default branch of $repo is $branch and not develop: change that first. Nothing was changed" >&2
    exit 1
}

for file in develop.json release-tags-create.json release-tags-keep.json; do
    name=$(jq -r .name "$file")
    id=$(gh api "repos/$repo/rulesets" --paginate | jq -r --arg name "$name" '.[] | select(.name == $name) | .id')
    if [ -n "$id" ]; then
        gh api --silent -X PUT "repos/$repo/rulesets/$id" --input "$file"
    else
        gh api --silent -X POST "repos/$repo/rulesets" --input "$file"
    fi
    echo "ruleset: $name"
done

# The jobs that need more than reading ask for it by name.
gh api --silent -X PUT "repos/$repo/actions/permissions/workflow" \
    -f default_workflow_permissions=read -F can_approve_pull_request_reviews=false
echo "workflows: read-only unless a job asks for more"
