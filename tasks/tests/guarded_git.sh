#!/bin/sh
# The real Git, in front of an engine that runs in processes of its own. It refuses each push but
# the one that the engine makes: one commit to one branch, on the commit that the lease names, to
# an address below ALLOWED. Whoever writes this file fills in REAL, ALLOWED and
# REFUSED. Beside the last is a file of the pushes that passed.
real='@REAL@' allowed='@ALLOWED@' refused='@REFUSED@'
all="$*" dir='' command='' skip='' remote='' pair='' lease='' leases=0

no() { echo "$1: $all" >> "$refused"; exit 97; }

for word in "$@"; do
  if [ "$skip" = dir ]; then dir="--git-dir=$word"; fi
  if [ -n "$skip" ]; then skip=; continue; fi
  if [ -z "$command" ]; then
    case "$word" in
      -c|-C) skip=other ;; --git-dir) skip=dir ;; --git-dir=*) dir=$word ;;
      --version|--exec-path|--exec-path=*) ;;
      -*) no "global option $word" ;;
      *) command=$word ;;
    esac
    [ -z "$command" ] || [ "$command" = push ] || exec "$real" "$@"
    continue
  fi
  case "$word" in
    --porcelain|--no-verify|--no-follow-tags) ;;
    --force-with-lease=*:*) lease=${word#*=} leases=$((leases + 1)) ;;
    -*) no "option $word" ;;
    *) if [ -z "$remote" ]; then remote=$word; elif [ -z "$pair" ]; then pair=$word; else no "more than one branch"; fi ;;
  esac
done
[ -n "$command" ] || exec "$real" "$@"

case "$remote" in pass-*) ;; *) no "no remote of a pass" ;; esac
[ "$leases" = 1 ] || no "not one lease"
tip=${pair%%:*} ref=${pair#*:} base=${lease#*:}
echo "$tip" | grep -Eqx '[0-9a-f]{40}' || no "no commit"
case "$ref" in refs/heads/?*) ;; *) no "no branch" ;; esac
[ "${lease%%:*}" = "$ref" ] || no "a lease of another branch"
if [ -n "$base" ]; then
  echo "$base" | grep -Eqx '[0-9a-f]{40}' || no "a lease of no commit"
  "$real" "$dir" merge-base --is-ancestor "$base" "$tip" || no "not on its base"
fi

urls=$("$real" "$dir" remote get-url --push --all "$remote") || no "no address"
[ -n "$urls" ] || no "no address"
IFS='
'
for url in $urls; do
  path=${url#file://}
  case "$path" in /*) ;; *) no "no folder" ;; esac
  # As it really is: a repository that is away has a parent.
  if [ -d "$path" ]; then path=$(cd "$path" && pwd -P); else path=$(cd "$(dirname "$path")" && pwd -P)/$(basename "$path"); fi
  case "$path" in "$allowed"/*) ;; *) no "outside" ;; esac
done
unset IFS
echo "$all" >> "$refused.passed"
exec "$real" "$@"
