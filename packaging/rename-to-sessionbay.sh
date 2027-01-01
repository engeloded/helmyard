#!/bin/sh
# Renames Helmyard to SessionBay in a git tree: the contents of tracked text files, and their paths. It
# can be run again, and on another branch, where it brings work written under the old name along. It
# stages nothing but the moves of files, makes no commit and never rewrites history.
#
#   packaging/rename-to-sessionbay.sh [TREE]
#
# What keeps the old name: released database migrations, licence texts, the package that finds an old
# installation (internal/legacy), this script, and what stands between the two marker lines
# "legacy-names:begin" and "legacy-names:end" in a document.
set -eu
cd "${1:-.}"
cd "$(git rev-parse --show-toplevel)"
export LC_ALL=C

kept() {
    case $1 in
        packaging/rename-to-sessionbay.sh | internal/legacy/* | internal/store/schema*.go) return 0 ;;
        LICENSE | NOTICE | */licences/*) return 0 ;;
    esac
    return 1
}

# Contents. Binary files are left out by git grep -I.
git grep -I -i -l -e helmyard -e hy-chromium | while IFS= read -r file; do
    kept "$file" && continue
    [ -L "$file" ] && continue
    perl -i -pe '
        $old = 1 if /legacy-names:begin/;
        unless ($old) {
            s/HELMYARD/SESSIONBAY/g;
            s/Helmyard/SessionBay/g;
            s/helmyard/sessionbay/g;
            s/hy-chromium/sb-chromium/g;
        }
        $old = 0 if /legacy-names:end/;
        $old = 0 if eof;
    ' "$file"
done

# Paths, the deepest part of each first, so that a folder moves only once.
git ls-files | grep -i helmyard | while IFS= read -r file; do
    kept "$file" && continue
    new=$(printf '%s' "$file" | sed 's/HELMYARD/SESSIONBAY/g; s/Helmyard/SessionBay/g; s/helmyard/sessionbay/g')
    mkdir -p "$(dirname "$new")"
    git mv -- "$file" "$new"
    # What is left of the old folder is rubbish such as caches; only an empty one is removed.
    rmdir -p "$(dirname "$file")" 2>/dev/null || true
done

# One list is compared in sorted order, and the new name sorts after "install.sh" where the old one
# sorted before it.
if [ -f packaging/sign-release.sh ]; then
    perl -0 -i -pe 's/"SHA256SUMS\n\$archives\ninstall\.sh"/"SHA256SUMS\ninstall.sh\n\$archives"/;
        s/= "\$archives\ninstall\.sh"/= "install.sh\n\$archives"/' packaging/sign-release.sh
fi

# The new name is longer, which moves the columns that gofmt aligns.
gofmt=$(command -v gofmt) || { command -v go >/dev/null 2>&1 && gofmt=$(go env GOROOT)/bin/gofmt; } || gofmt=
if [ -n "$gofmt" ]; then
    git ls-files '*.go' | while IFS= read -r file; do
        kept "$file" || printf '%s\n' "$file"
    done | xargs "$gofmt" -w
fi
