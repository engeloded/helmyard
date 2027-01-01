#!/bin/sh
# Moves an install of Helmyard, the earlier name of SessionBay, to SessionBay. Run it once, as the user
# who runs Helmyard:
#
#   curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/migrate-from-helmyard.sh | sh
#
# Without a terminal: ... | sh -s -- --yes. With --force it also runs while agents are in the middle of a turn.
#
# It downloads and verifies SessionBay, stops Helmyard but not its sessions, copies the configuration and
# data, and installs SessionBay. Only when that answers does Helmyard's own uninstaller remove the old
# program, which ends the old terminals, and the sessions are reopened. Before that, every failure puts
# Helmyard back. The old configuration and data stay: they are the backup.
set -eu

# All of it is in functions that the last line calls, so that a download which is cut off runs nothing.

say() { printf '%s\n' "$*"; }

die() {
    say "migrate: $*" >&2
    exit 1
}

unchanged() { die "$* Nothing was changed."; }

places() {
    case ${HOME:-} in /?*) ;; *) unchanged "HOME is not set to your home folder." ;; esac
    case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=mac ;;
    *) unchanged "Helmyard runs on Linux and macOS only." ;;
    esac
    data_base=$HOME/.local/share config_base=$HOME/.config
    case ${XDG_DATA_HOME:-} in /*) data_base=$XDG_DATA_HOME ;; esac
    case ${XDG_CONFIG_HOME:-} in /*) config_base=$XDG_CONFIG_HOME ;; esac
    old_data=$data_base/helmyard new_data=$data_base/sessionbay
    old_config=$config_base/helmyard new_config=$config_base/sessionbay
    old_bin=$HOME/.local/bin/helmyard new_bin=$HOME/.local/bin/sessionbay
    if [ "$os" = mac ]; then
        units=$HOME/Library/LaunchAgents
        old_units="local.helmyard local.helmyard.editor local.helmyard.tunnel"
        new_units="local.sessionbay local.sessionbay.editor local.sessionbay.tunnel"
        old_socket=$old_data/run/tmux.sock new_socket=$new_data/run/tmux.sock
        suffix=.plist
    else
        units=$HOME/.config/systemd/user
        old_units="helmyard helmyard-editor helmyard-tunnel"
        new_units="sessionbay sessionbay-editor sessionbay-tunnel"
        runtime=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}
        old_socket=$runtime/helmyard/tmux.sock new_socket=$runtime/sessionbay/tmux.sock
        suffix=.service
    fi
    old_unit=$units/${old_units%% *}$suffix
    mark=$new_data/.migrating
    keys=$HOME/.ssh/authorized_keys
    claude_hooks=${CLAUDE_CONFIG_DIR:-$HOME/.claude}/settings.json
    codex_hooks=${CODEX_HOME:-$HOME/.codex}/hooks.json
}

# ---- the services ----

active() {
    if [ "$os" = mac ]; then
        launchctl print "gui/$(id -u)/$1" >/dev/null 2>&1
    else
        systemctl --user is-active "$1.service" >/dev/null 2>&1
    fi
}

stop_unit() {
    if [ "$os" = mac ]; then
        launchctl bootout "gui/$(id -u)/$1" >/dev/null 2>&1 || ! active "$1"
    else
        systemctl --user stop "$1.service"
    fi
}

start_unit() {
    if [ "$os" = mac ]; then
        launchctl bootstrap "gui/$(id -u)" "$units/$1.plist"
    else
        systemctl --user start "$1.service"
    fi
}

# answers waits until the program $1 reaches its daemon.
answers() {
    tries=0
    until "$1" list >/dev/null 2>&1; do
        tries=$((tries + 1))
        [ "$tries" -lt 30 ] || return 1
        sleep 1
    done
}

# ---- what speaks against it ----

# variables prints the names, never the values, of the HELMYARD_ settings in use.
variables() {
    {
        awk 'BEGIN { for (name in ENVIRON) if (name ~ /^HELMYARD_/) print name }'
        for file in "$units"/*helmyard*"$suffix" "$units"/helmyard*.service.d/*.conf "$HOME/.local/share/helmyard/elsewhere.json"; do
            if [ -f "$file" ]; then grep -o 'HELMYARD_[A-Z0-9_]*' "$file" || true; fi
        done
    } | grep -vx HELMYARD_SESSION_ID | sort -u | tr '\n' ' '
}

# made_for_remote_access says what Helmyard set up outside this machine, which its uninstaller takes down.
made_for_remote_access() {
    if [ -s "$old_data/remote-undo.json" ] || grep -Eq '"made": *true' "$old_data/remote.json" 2>/dev/null; then
        say "a Tailscale Serve entry"
    elif [ -e "$old_data/tunnel/tunnel.json" ] || grep -Eq '"cloudflare": *\{' "$old_data/remote.json" 2>/dev/null; then
        say "a Cloudflare tunnel"
    fi
}

# busy prints how many agents work or wait for an answer.
busy() {
    address=$(sed -n 's/.*"address": *"\([^"]*\)".*/\1/p' "$old_data/daemon.json" | sed 's/^0\.0\.0\.0:/127.0.0.1:/; s/^\[::\]:/[::1]:/')
    said=$(printf 'header = "X-Helmyard-Token: %s"\n' "$(cat "$old_data/token")" |
        curl -fsS -g --noproxy '*' --max-time 30 -K - "http://$address/api/sessions/derived") || return 1
    printf '%s' "$said" | grep -Eo '"activity": *"(working|needs_you)"' | wc -l | tr -d ' '
}

check_busy() {
    [ "$force" = no ] || return 0
    count=$(busy) || unchanged "Helmyard does not say what its agents do. Is it running? --force migrates anyway."
    [ "$count" = 0 ] || unchanged "$count agents are in the middle of a turn or wait for an answer." \
        "Run this again when they are done, or with --force, which cuts the work off."
}

# The variable is for tests, which may themselves run in a session.
check() {
    [ "$(id -u)" != 0 ] || unchanged "Do not run this as root: run it as the user who runs Helmyard."
    if [ -n "${HELMYARD_SESSION_ID:-}${SESSIONBAY_SESSION_ID:-}" ] ||
        case ${TMUX:-} in */helmyard/*) true ;; *) false ;; esac ||
        grep -Eq 'helmyard(-sessions)?\.slice|helmyard(-editor)?\.service' "${SESSIONBAY_CGROUP_FILE:-/proc/self/cgroup}" 2>/dev/null; then
        unchanged "This runs inside Helmyard (a session or its editor), which it would end halfway: use another terminal."
    fi
    if [ ! -x "$old_bin" ]; then
        say "There is no Helmyard at $old_bin: nothing to migrate."
        exit 0
    fi
    for program in curl tmux awk sed; do
        command -v "$program" >/dev/null 2>&1 || unchanged "$program is needed."
    done
    names=$(variables)
    [ -z "$names" ] || unchanged "These settings are in use and cannot be taken along: $names" \
        "Remove them from your shell, the service and its drop-ins, then run this again."
    for name in XDG_DATA_HOME XDG_CONFIG_HOME; do
        value=$(sed -n "s/^Environment=\"$name=\(.*\)\"\$/\1/p" "$old_unit" 2>/dev/null || true)
        if [ "$name" = XDG_DATA_HOME ]; then here=$data_base; else here=$config_base; fi
        [ -z "$value" ] || [ "$value" = "$here" ] || unchanged "Helmyard's service uses another $name than this shell: set it here too."
    done
    [ -f "$old_data/install.json" ] || unchanged "There is no $old_data/install.json: this is no install that can be migrated."
    if [ ! -f "$mark" ]; then
        for path in "$new_data" "$new_config" "$new_bin" "$units/${new_units%% *}$suffix"; do
            if [ -e "$path" ] && { [ ! -d "$path" ] || [ -n "$(ls -A "$path")" ]; }; then
                unchanged "SessionBay is here already: $path. If it works and you only want Helmyard gone, run: $old_bin uninstall --stop-sessions."
            fi
        done
    fi
    made=$(made_for_remote_access)
    [ -z "$made" ] || unchanged "Helmyard made $made for reaching it from elsewhere, and removing Helmyard would take it down." \
        "Turn it off first with: $old_bin remote off. Then run this again, and set it up again with: sessionbay remote."
    need=$(du -skc "$old_data" "$old_config" 2>/dev/null | awk 'END { print $1 }')
    free=$(df -Pk "$HOME" | awk 'END { print $4 }')
    [ "$free" -gt "$((need + 204800))" ] || unchanged "Not enough free disk space for a copy of the data ($need KB)."
}

explain() {
    say "Helmyard is installed here. This moves it to SessionBay:"
    say "  1. downloads SessionBay and verifies it"
    say "  2. stops Helmyard's service; the sessions stay open"
    say "  3. copies $old_config and $old_data to the sessionbay folders; the old ones stay as the backup"
    say "  4. installs SessionBay: service, hooks, and the SSH key lines of linked servers"
    say "  5. removes Helmyard with its own uninstaller, which ends the old terminals"
    say "  6. reopens the sessions that were open, each in its conversation"
    say "Agents are stopped in step 5 and start again in step 6. Until step 5 every failure puts Helmyard back."
    [ "$yes" = yes ] && return 0
    (: </dev/tty) 2>/dev/null || unchanged "Nobody can be asked here: give --yes to go on."
    printf 'Go on? [y/N] ' >/dev/tty
    read -r answer </dev/tty || answer=
    case $answer in
    y | Y | yes) ;;
    *) unchanged "Cancelled." ;;
    esac
}

download() {
    say "Downloading SessionBay ..."
    # For tests: a server on this machine, and no other. install.sh checks the address again.
    releases=https://github.com/engeloded/sessionbay/releases scheme=https
    case ${SESSIONBAY_RELEASES_URL:-} in
    http://127.0.0.1:*) releases=$SESSIONBAY_RELEASES_URL/releases scheme=http ;;
    esac
    curl -fsSL --proto "=$scheme" --proto-redir "=$scheme" --retry 2 -o "$work/install.sh" "$releases/latest/download/install.sh" ||
        unchanged "Cannot download the installer."
    SESSIONBAY_UNPACK_TO=$work/release sh "$work/install.sh" </dev/null || unchanged "The download did not work."
    "$work/release/sessionbay" version >/dev/null || unchanged "The downloaded program does not run here."
}

# ---- copying ----

literal() { printf '%s' "$1" | sed 's/[][\\.^$*+?(){}|#]/\\&/g'; }

# one_path prints the sed command that changes the path $1 to $2.
one_path() {
    printf 's#%s($|[^A-Za-z0-9_.-])#%s\\1#g\n' "$(literal "$1")" "$(printf '%s' "$2" | sed 's/[\\&#]/\\&/g')"
}

# path_changes also covers the ways in which a path below the home can be written.
path_changes() {
    one_path "$1" "$2"
    case $1 in
    "$HOME"/*)
        tilde='~'
        one_path "$tilde/${1#"$HOME"/}" "$tilde/${2#"$HOME"/}"
        one_path "\$HOME/${1#"$HOME"/}" "\$HOME/${2#"$HOME"/}"
        ;;
    esac
}

rewrite() {
    while IFS= read -r file; do
        if [ -s "$file" ] && grep -Iq . "$file"; then
            sed -E -f "$work/paths.sed" "$file" >"$work/rewritten"
            cmp -s "$file" "$work/rewritten" || cat "$work/rewritten" >"$file"
        fi
    done
}

copy() {
    say "Copying the configuration and the data ..."
    {
        path_changes "$old_data" "$new_data"
        path_changes "$old_config" "$new_config"
        path_changes "$old_bin" "$new_bin"
        if [ "$os" = linux ]; then
            path_changes "$runtime/helmyard" "$runtime/sessionbay"
            path_changes "$runtime/helmyard-editor" "$runtime/sessionbay-editor"
        fi
    } >"$work/paths.sed"

    mkdir -p "$new_data" "$new_config"
    chmod 700 "$new_data"
    : >"$mark"
    if [ -d "$old_config" ]; then cp -Rp "$old_config/." "$new_config/"; fi
    for entry in "$old_data"/* "$old_data"/.[!.]*; do
        case ${entry##*/} in
        # Of the running daemon, or made anew by the installer.
        run | update | daemon.json | token | processes.json | elsewhere.json | install.json) continue ;;
        esac
        if [ -e "$entry" ] || [ -L "$entry" ]; then cp -Rp "$entry" "$new_data/"; fi
    done
    rm -rf "${new_data:?}/tasks/engine" "${new_data:?}/tasks/mcp"

    # Paths in settings are corrected. What sessions and agents wrote stays as it is.
    find "$new_config" -type f -size -2048 >"$work/files"
    find "$new_data" \( -path "$new_data/chat-results" -o -path "$new_data/photos" -o -path "$new_data/tasks/boards" \
        -o -path "$new_data/browser" \) -prune -o -type f -size -2048 \( -name '*.json' -o -name '*.yaml' -o -name '*.yml' \
        -o -name '*.toml' \) -print >>"$work/files"
    rewrite <"$work/files"
    find "$new_config" "$new_data" -type l >"$work/links"
    while IFS= read -r link; do
        target=$(readlink "$link")
        changed=$(printf '%s\n' "$target" | sed -E -f "$work/paths.sed")
        if [ "$changed" != "$target" ]; then
            rm -f "${link:?}"
            ln -s "$changed" "$link"
        fi
    done <"$work/links"
    # The name under which browsers reach it has no end of line, and must not get one.
    if [ -f "$new_data/browser-host" ]; then
        name=$(sed 's/\.helmyard\.localhost$/.sessionbay.localhost/' "$new_data/browser-host")
        printf '%s' "$name" >"$new_data/browser-host"
    fi
}

install_new() {
    set --
    if grep -qs '# helmyard-hook' "$claude_hooks" "$codex_hooks"; then set -- "$@" --hooks; else set -- "$@" --no-hooks; fi
    if [ -f "$old_data/editor/installed.json" ] && [ -f "$units/$(echo "$old_units" | cut -d ' ' -f 2)$suffix" ]; then
        set -- "$@" --vscode --accept-vscode-license
    else
        set -- "$@" --no-vscode
    fi
    "$work/release/install.sh" "$@" </dev/null
    answers "$new_bin"
}

# adopt_keys has the key lines of linked servers run the new program.
adopt_keys() {
    grep -q ' helmyard-peer ' "$keys" 2>/dev/null || return 0
    cp -p "$keys" "$new_data/.keys-before"
    OLD=$old_bin NEW=$new_bin awk '/ helmyard-peer [^ ]+ [^ ]+$/ {
        sub(/ helmyard-peer /, " sessionbay-peer ")
        at = index($0, ENVIRON["OLD"])
        if (at) $0 = substr($0, 1, at - 1) ENVIRON["NEW"] substr($0, at + length(ENVIRON["OLD"]))
    } { print }' "$keys" >"$work/keys"
    cat "$work/keys" >"$keys"
}

# ---- going back ----

# keep_hooks copies the agents' hook files as they are before the installer adds its hooks.
keep_hooks() {
    if [ -f "$claude_hooks" ]; then cp -p "$claude_hooks" "$new_data/.claude-before"; fi
    if [ -f "$codex_hooks" ]; then cp -p "$codex_hooks" "$new_data/.codex-before"; fi
    : >"$new_data/.hooks-kept"
}

# put_back_hooks $1 $2 makes the file $1 what it was when its copy $2 was taken.
put_back_hooks() {
    if [ -f "$2" ]; then
        cmp -s "$2" "$1" || cat "$2" >"$1"
    else
        rm -f "${1:?}"
    fi
}

# drop_new takes away what this script made. "sessionbay uninstall" is not used for it: it would take
# down what the copied settings name, such as a Tailscale entry.
drop_new() {
    for unit in $new_units; do
        if [ -f "$units/$unit$suffix" ]; then
            stop_unit "$unit"
            [ "$os" = mac ] || systemctl --user disable "$unit.service" >/dev/null 2>&1
            rm -f "${units:?}/${unit:?}${suffix:?}"
        fi
    done
    if [ -f "$new_data/.hooks-kept" ]; then
        put_back_hooks "$claude_hooks" "$new_data/.claude-before"
        put_back_hooks "$codex_hooks" "$new_data/.codex-before"
    fi
    if [ -f "$new_data/.keys-before" ]; then cat "$new_data/.keys-before" >"$keys"; fi
    tmux -S "$new_socket" kill-server >/dev/null 2>&1
    rm -f "${new_bin:?}" "${new_bin:?}.previous"
    rm -rf "${new_data:?}" "${new_config:?}"
    [ "$os" = mac ] || systemctl --user daemon-reload
}

go_back() {
    set +e
    say "The move did not work. Putting Helmyard back ..." >&2
    drop_new
    for unit in $stopped; do start_unit "$unit"; done
    if answers "$old_bin"; then
        say "Helmyard runs again, with its hooks, settings, data and sessions as they were." >&2
    else
        say "Helmyard's service was started but does not answer yet. Look with: $old_bin doctor" >&2
    fi
}

leave() {
    status=$?
    trap '' INT TERM HUP PIPE
    [ "$phase" != moving ] || go_back
    rm -rf "${work:?}"
    exit "$status"
}

# ---- the whole ----

finish() {
    # From here on SessionBay is the install, and nothing ends this halfway.
    phase=moved
    set +e
    trap '' INT TERM HUP PIPE
    rm -f "${mark:?}" "${new_data:?}/.keys-before" "${new_data:?}/.hooks-kept" "${new_data:?}/.claude-before" "${new_data:?}/.codex-before"
    say "SessionBay answers. Removing Helmyard ..."
    if ! "$old_bin" uninstall --stop-sessions </dev/null >"$work/uninstall" 2>&1; then
        cat "$work/uninstall" >&2
        say "warning: Helmyard was not removed completely. Run: $old_bin uninstall --stop-sessions" >&2
    fi
    tmux -S "$old_socket" kill-server >/dev/null 2>&1

    say "Reopening the sessions ..."
    reopened=0 failed=
    for id in $open; do
        if "$new_bin" resume "$id" >/dev/null 2>"$work/resume"; then
            reopened=$((reopened + 1))
        else
            failed="$failed $id"
            say "  not reopened: $id: $(cat "$work/resume")" >&2
        fi
    done
    say ""
    say "Moved to SessionBay. Sessions reopened: $reopened.${failed:+ Not reopened, resume them from History:$failed}"
    say "  - Log your browsers in again: sessionbay login"
    say "  - Codex: approve the hooks again with: sessionbay hooks approve. A Codex session that asks about them waits for you."
    say "  - Update SessionBay on linked servers too: the old and the new version do not talk to each other."
    say "  - Change scripts and MCP entries of your own that run helmyard to run sessionbay."
    if [ -d "$old_data/tasks/mcp" ]; then say "  - For the MCP server of the tasks: sessionbay tasks install --mcp"; fi
    say "  - The backup is $old_config and $old_data. Delete it when all is well."
}

main() {
    yes=no force=no phase=checking stopped='' open=''
    for argument in "$@"; do
        case $argument in
        --yes) yes=yes ;;
        --force) force=yes ;;
        *) die "usage: migrate-from-helmyard.sh [--yes] [--force]" ;;
        esac
    done
    places
    check
    work=$(mktemp -d)
    trap leave EXIT
    trap 'exit 1' INT TERM HUP
    if [ -f "$mark" ]; then
        say "An earlier run was cut off. Removing what it made first."
        drop_new
        for unit in $old_units; do
            if [ -f "$units/$unit$suffix" ] && ! active "$unit"; then start_unit "$unit"; fi
        done
        answers "$old_bin" || true
    fi
    check_busy
    explain
    download

    # Looked at again: the download and the question took a while.
    check_busy
    if "$old_bin" list >"$work/list"; then
        open=$(awk 'NR > 1 && ($2 == "running" || $2 == "pending") { print $1 }' "$work/list")
    else
        [ "$force" = yes ] || unchanged "Helmyard does not list its sessions. Is it running?"
        say "warning: Helmyard does not list its sessions: resume them from History afterwards."
    fi

    phase=moving
    for unit in $old_units; do
        if active "$unit"; then
            stopped="$stopped $unit"
            stop_unit "$unit"
        fi
    done
    copy
    keep_hooks
    say "Installing SessionBay ..."
    install_new
    adopt_keys
    finish
}

main "$@"
