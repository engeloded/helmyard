#!/bin/sh
# Moves an install of Helmyard, the earlier name of SessionBay, to SessionBay. Run it once, as the user
# who runs Helmyard:
#
#   curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/migrate-from-helmyard.sh | sh
#
# Without a terminal: ... | sh -s -- --yes. With --force it also runs while agents are in the middle of a turn.
#
# It downloads and verifies SessionBay, notes the open sessions, stops Helmyard but not its sessions, copies
# the configuration and data, and installs SessionBay on a trial copy without the sessions. When that
# answers, the sessions are copied, the old terminals are closed and every session is reopened. Then
# Helmyard's own uninstaller removes the old program. Every failure before the terminals are closed puts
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
            if [ -f "$file" ]; then grep -o 'HELMYARD_[A-Z0-9][A-Z0-9_]*' "$file" || true; fi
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

# ask calls the path $3 of the daemon whose data is in $1, with its token in the header $2. Further
# arguments go to curl. The token is not on curl's command line.
ask() {
    address=$(sed -n 's/.*"address": *"\([^"]*\)".*/\1/p' "$1/daemon.json" | sed 's/^0\.0\.0\.0:/127.0.0.1:/; s/^\[::\]:/[::1]:/')
    header=$2 token=$1/token path=$3
    shift 3
    printf 'header = "%s: %s"\n' "$header" "$(cat "$token")" |
        curl -fsS -g --noproxy '*' --max-time 30 -K - "$@" "http://$address$path"
}

# busy prints how many agents work or wait for an answer.
busy() {
    said=$(ask "$old_data" X-Helmyard-Token /api/sessions/derived) || return 1
    printf '%s' "$said" | grep -Eo '"activity": *"(working|needs_you)"' | wc -l | tr -d ' '
}

check_busy() {
    [ "$force" = no ] || return 0
    count=$(busy) || unchanged "Helmyard does not say what its agents do. Is it running?"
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
    for program in curl tmux awk sed ps; do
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
    [ -f "$old_unit" ] || unchanged "Helmyard runs without its service here, which this script does not handle."
    [ -f "$old_data/install.json" ] || unchanged "There is no $old_data/install.json: this is no install that can be migrated."
    if [ ! -f "$mark" ]; then
        for path in "$new_data" "$new_config" "$new_bin" "$units/${new_units%% *}$suffix" "$units"/sessionbay*.service.d; do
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

# ---- the sessions ----

# note_sessions writes the open sessions to $work/sessions: id, state, agent, terminal, whether it is
# temporary, and name.
note_sessions() {
    "$old_bin" list >"$work/list" || return 1
    : >"$work/sessions"
    awk 'NR > 1 && ($2 == "running" || $2 == "pending" || $2 == "exited") { print $1, $2 }' "$work/list" >"$work/open"
    while read -r id state; do
        "$old_bin" show "$id" >"$work/show" </dev/null || return 1
        agent=$(sed -n 's/^agent: *//p' "$work/show")
        terminal=$(sed -n "s/^attach: .*-t '=\(.*\)'.*/\1/p" "$work/show")
        temporary=$(sed -n 's/^temporary: *//p' "$work/show")
        name=$(sed -n 's/^name: *//p' "$work/show")
        printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$id" "$state" "${agent:--}" "${terminal:--}" "${temporary:--}" "${name:-$id}" >>"$work/sessions"
    done <"$work/open"
}

# programs prints each session that has programs running inside, which closing its terminal stops. What an
# agent started counts, also its own helpers such as MCP servers, and in a shell session all that runs.
# shellcheck disable=SC2016 # the program is awk's
programs() {
    tmux -S "$old_socket" list-panes -a -F '#{session_name} #{pane_pid}' >"$work/panes" 2>/dev/null || return 0
    ps -A -o pid=,ppid=,comm= >"$work/processes"
    while IFS="$tab" read -r id state agent terminal temporary name; do
        inside=$(awk -v terminal="$terminal" -v agent="$agent" '
            FNR == NR { if ($1 == terminal) root[$2] = 1; next }
            { pid = $1; parent = $2; $1 = $2 = ""; sub(/^ +/, ""); sub(/.*\//, ""); sub(/^-/, "")
              comm[pid] = $0; child[parent] = child[parent] " " pid }
            function walk(pid, deeper,    list, n, i, own) {
                own = comm[pid] ~ /^(sh|bash|zsh|dash|fish|helmyard|claude|codex)$/
                if (!own && deeper) found[comm[pid]] = 1
                if (!own) deeper = 1
                n = split(child[pid], list, " ")
                for (i = 1; i <= n; i++) walk(list[i], deeper)
            }
            END { for (pid in root) walk(pid, agent == "shell")
                  for (name in found) printf "%s%s", (some++ ? ", " : ""), name }
        ' "$work/panes" "$work/processes")
        if [ -n "$inside" ]; then say "    $name: $inside"; fi
    done <"$work/sessions"
}

# shellcheck disable=SC2016 # the conditions are awk's
count() { awk -F '\t' "$1 { n++ } END { print n + 0 }" "$2"; }

# running says that the session $2 of the program $1 runs, with its agent.
running() { "$1" list 2>/dev/null | awk -v id="$2" '$1 == id && $2 == "running" { found = 1 } END { exit !found }'; }

# keep_temporary has the session $2 of the program $1 be temporary again: a resume by hand makes it one
# that stays.
keep_temporary() {
    if [ "$1" = "$new_bin" ]; then data=$new_data name_of_header=X-SessionBay-Token; else data=$old_data name_of_header=X-Helmyard-Token; fi
    ask "$data" "$name_of_header" "/api/sessions/$2" -X PATCH -H 'Content-Type: application/json' -d '{"temporary":true}' >/dev/null
}

# reopen resumes with the program $1 every session of the file $2 that was open and does not run, and says
# how many are back. It sends no prompt and changes no setting. A few are started at a time.
reopen() {
    program=$1 list=$2 total=0 back=0 batch=0
    while IFS="$tab" read -r id state agent terminal temporary name; do
        [ "$state" != exited ] || continue
        running "$program" "$id" && continue
        "$program" resume "$id" </dev/null >/dev/null 2>"$work/resume.$id" &
        batch=$((batch + 1))
        if [ "$batch" -ge 5 ]; then
            wait
            batch=0
        fi
    done <"$list"
    wait
    sleep 5 # an agent that cannot continue its conversation ends at once
    while IFS="$tab" read -r id state agent terminal temporary name; do
        [ "$state" != exited ] || continue
        total=$((total + 1))
        if running "$program" "$id"; then
            back=$((back + 1))
            [ "$temporary" = - ] || keep_temporary "$program" "$id" ||
                say "  $name is no longer temporary: it stays until you end it."

        else
            say "  not back: $name: $(cat "$work/resume.$id" 2>/dev/null)"
            say "    resume it with: ${program##*/} resume $id"
        fi
    done <"$list"
    say "$back of $total sessions are back."
    # shellcheck disable=SC2016
    exited=$(count '$2 == "exited"' "$list")
    [ "$exited" = 0 ] || say "$exited more had an agent that had ended already: not restarted, resume them from History."
}

# ---- asking ----

explain() {
    say "Helmyard is installed here. This moves it to SessionBay:"
    say "  1. downloads SessionBay and verifies it"
    say "  2. stops Helmyard's service; the sessions stay open"
    say "  3. copies $old_config and $old_data to the sessionbay folders; the old ones stay as the backup"
    say "  4. installs SessionBay: service, hooks, and the SSH key lines of linked servers"
    say "  5. closes the old terminals and reopens every open session, each in its conversation"
    say "  6. removes Helmyard with its own uninstaller"
    say "Until step 5 every failure puts Helmyard back, with the sessions still running."
    say ""
    # shellcheck disable=SC2016
    say "Open sessions: $(count '$2 != "exited"' "$work/sessions"). In step 5 every agent RESTARTS and every program that runs"
    say "inside a session, such as a dev server or a build, STOPS (one that detached itself may run on)."
    say "What the terminals show is lost."
    inside=$(programs)
    if [ -n "$inside" ]; then
        say "  These sessions have programs running now:"
        say "$inside"
    fi
    say "Browsers log in again, and forget what only they hold: tabs and splits, unsent drafts and the look."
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

path_script() {
    {
        path_changes "$old_data" "$new_data"
        path_changes "$old_config" "$new_config"
        path_changes "$old_bin" "$new_bin"
        if [ "$os" = linux ]; then
            path_changes "$runtime/helmyard" "$runtime/sessionbay"
            path_changes "$runtime/helmyard-editor" "$runtime/sessionbay-editor"
        fi
    } >"$work/paths.sed"
}

# wait_published waits until no process of the old ticket engine sends a board to its repository: a copy made
# meanwhile would not know what was sent. Such a process is no part of the service, so it goes on when that has
# stopped, and ends itself after 31 minutes.
wait_published() {
    tries=0
    while :; do
        processes=$(ps -A -ww -o command=) || { say "The processes cannot be listed, so a ticket board may be in use." >&2; return 1; }
        printf '%s\n' "$processes" | ENGINE="$old_data/tasks/engine/" REAL="$(cd "$old_data" && pwd -P)/tasks/engine/" awk '
            (index($0, ENVIRON["ENGINE"]) || index($0, ENVIRON["REAL"])) && / publish --background/ { found = 1 }
            END { exit !found }' || return 0
        [ "$tries" != 0 ] || say "Waiting until a ticket board is published. This can take as long as its push does ..."
        tries=$((tries + 1))
        [ "$tries" -lt 1920 ] || { say "A ticket board is still being published." >&2; return 1; }
        sleep 1
    done
}

# copy_data takes the data to the new folder, in place of what is there under the same names. With "trial"
# it leaves out the ledger, which has the sessions.
copy_data() {
    wait_published
    for entry in "$old_data"/* "$old_data"/.[!.]*; do
        name=${entry##*/}
        case $name in
        # Of the running daemon, or written by the installer.
        run | update | daemon.json | processes.json | elsewhere.json | install.json | ledger.db.lock) continue ;;
        # The plugin that has Claude tell its settings: the new program writes its own when a Claude starts.
        claude-mod) continue ;;
        ledger.db*) [ "$1" != trial ] || continue ;;
        esac
        if [ -e "$entry" ] || [ -L "$entry" ]; then
            rm -rf "${new_data:?}/${name:?}"
            cp -Rp "$entry" "$new_data/"
        fi
    done
    # Made for the old paths, and installed anew.
    rm -rf "${new_data:?}/tasks/engine" "${new_data:?}/tasks/mcp" "${new_data:?}/tasks/installed"
}

# correct_paths changes the old paths in settings. What sessions and agents wrote stays as it is.
correct_paths() {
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

copy() {
    say "Copying the configuration and the data ..."
    path_script
    mkdir -p "$new_data" "$new_config"
    chmod 700 "$new_data"
    : >"$mark"
    cp "$work/sessions" "$new_data/.sessions"
    if [ -d "$old_config" ]; then cp -Rp "$old_config/." "$new_config/"; fi
    copy_data trial
    correct_paths
}

# copy_dropins takes along what the user added to the units with systemctl edit.
copy_dropins() {
    [ "$os" = linux ] || return 0
    for dir in "$units"/helmyard*.service.d; do
        [ -d "$dir" ] || continue
        unit=${dir##*/}
        to=$units/sessionbay${unit#helmyard}
        mkdir -p "$to"
        cp -Rp "$dir/." "$to/"
        find "$to" -type f >"$work/dropins"
        rewrite <"$work/dropins"
        say "  ${dir##*/} was copied to ${to##*/}" >>"$work/notes"
    done
}

# unit_changes names what the old units set that the new ones do not, never a value.
unit_changes() {
    for unit in $old_units; do
        new=$units/$(printf '%s' "$unit" | sed 's/helmyard/sessionbay/')$suffix
        if [ "$os" != linux ] || [ ! -f "$units/$unit$suffix" ] || [ ! -f "$new" ]; then continue; fi
        sed -E -f "$work/paths.sed" "$units/$unit$suffix" | sed 's/helmyard/sessionbay/g; s/Helmyard/SessionBay/g; s/HELMYARD/SESSIONBAY/g' >"$work/unit"
        grep -Fvx -f "$new" "$work/unit" | grep -v '^#' | grep '=' |
            sed 's/^Environment="\{0,1\}\([A-Za-z0-9_]*\)=.*/Environment \1/; s/^\([A-Za-z]*\)=.*/\1/' |
            while IFS= read -r what; do say "  $unit$suffix set $what otherwise: check it with systemctl --user edit" >>"$work/notes"; done
    done
}

# old_mentions names the places in the settings that still say the old name, never what they hold.
old_mentions() {
    find "$new_config" -type f -size -2048 -exec grep -Iin helmyard /dev/null {} + 2>/dev/null | cut -d : -f 1,2 |
        while IFS= read -r where; do say "  still says helmyard, change it if it names a program or path: $where" >>"$work/notes"; done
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

# take_sessions gives the installed SessionBay the data as it is now, with the sessions.
take_sessions() {
    running_new=
    for unit in $new_units; do
        if active "$unit"; then
            running_new="$running_new $unit"
            stop_unit "$unit"
        fi
    done
    rm -f "${new_data:?}"/ledger.db*
    copy_data all
    correct_paths
    for unit in $running_new; do start_unit "$unit"; done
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
    if [ "$os" = linux ]; then
        rm -rf "${units:?}/sessionbay.service.d" "${units:?}/sessionbay-editor.service.d" "${units:?}/sessionbay-tunnel.service.d"
    fi
    rm -f "${new_bin:?}" "${new_bin:?}.previous"
    rm -rf "${new_data:?}" "${new_config:?}"
    [ "$os" = mac ] || systemctl --user daemon-reload
}

go_back() {
    set +e
    say "The move did not work. Putting Helmyard back ..." >&2
    if [ -f "$new_data/.sessions" ]; then cp "$new_data/.sessions" "$work/sessions"; fi
    drop_new
    for unit in $stopped; do start_unit "$unit"; done
    if answers "$old_bin"; then
        say "Helmyard runs again, with its hooks, settings and data as they were." >&2
        reopen "$old_bin" "$work/sessions" >&2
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

remove_old() {
    [ -x "$old_bin" ] || return 0
    say "Removing Helmyard ..."
    if ! "$old_bin" uninstall --stop-sessions </dev/null >"$work/uninstall" 2>&1; then
        cat "$work/uninstall" >&2
        say "warning: Helmyard was not removed completely. Run: $old_bin uninstall --stop-sessions" >&2
    fi
}

# close_terminals ends the old terminals and waits for what ran in them: a conversation that is still open
# cannot be resumed.
close_terminals() {
    panes=$(tmux -S "$old_socket" list-panes -a -F '#{pane_pid}' 2>/dev/null)
    tmux -S "$old_socket" kill-server >/dev/null 2>&1
    tries=0
    for pid in $panes; do
        while kill -0 "$pid" 2>/dev/null && [ "$tries" -lt 15 ]; do
            tries=$((tries + 1))
            sleep 1
        done
    done
}

# late_projects copies the settings of ticket projects that were written since the first copy.
late_projects() {
    [ -d "$old_config/tasks" ] || return 0
    (cd "$old_config/tasks" && find . \( -type f -o -type l \) -newer "$since") >"$work/late" || return 1
    path_script
    while IFS= read -r file; do
        from=$old_config/tasks/$file into=$new_config/tasks/$file
        mkdir -p "$(dirname "$into")" && rm -f "${into:?}" || return 1
        if [ -L "$from" ]; then
            ln -s "$(readlink "$from" | sed -E -f "$work/paths.sed")" "$into" || return 1
        else
            cp -p "$from" "$into" || return 1
            printf '%s\n' "$into" | rewrite
        fi
    done <"$work/late"
}

# late_boards takes the ticket boards once more, and the settings of their projects that changed since. The
# sessions ran on while the data was copied, and an agent can have changed or published tickets. Now nobody writes
# there any more, and SessionBay does not write in its copy before its ticket engine is installed, which is the
# last step.
late_boards() {
    boards=$old_data/tasks/boards to=$new_data/tasks/boards
    # It is as old as the first copy.
    since=$new_data/.reopen
    if [ -n "$(ls "$new_data/tasks/installed" 2>/dev/null)" ]; then
        # Installed by hand after an earlier run was cut off: what is there can be newer.
        if [ -n "$(find "$boards" "$old_config/tasks" -type f -newer "$since" 2>/dev/null)" ]; then
            say "warning: tickets that were changed during the move can be missing. They are in the backup, $boards"
        fi
        return 0
    fi
    rm -rf "${to:?}.late"
    if wait_published && late_projects && copy_boards; then return 0; fi
    rm -rf "${to:?}.late"
    say "warning: tickets that were changed during the move are only in the backup, $boards and $old_config/tasks"
}

copy_boards() {
    [ -d "$boards" ] || return 0
    mkdir -p "$new_data/tasks" && cp -Rp "$boards" "$to.late" && rm -rf "${to:?}" && mv "$to.late" "$to"
}

# finish closes the old terminals and reopens the sessions. It can be run again after it was cut off.
finish() {
    # From here on SessionBay is the install, and nothing ends this halfway.
    phase=moved
    set +e
    trap '' INT TERM HUP PIPE
    if [ -f "$new_data/.sessions" ]; then mv "$new_data/.sessions" "$new_data/.reopen"; fi
    rm -f "${mark:?}" "${new_data:?}/.keys-before" "${new_data:?}/.hooks-kept" "${new_data:?}/.claude-before" "${new_data:?}/.codex-before"
    tasks=no mcp=
    if [ -n "$(ls "$old_data/tasks/installed" 2>/dev/null)" ]; then tasks=yes; fi
    if [ -n "$(ls "$old_data/tasks/mcp" 2>/dev/null)" ]; then mcp=--mcp; fi
    close_terminals
    late_boards

    say "Reopening the sessions ..."
    reopen "$new_bin" "$new_data/.reopen"
    rm -f "${new_data:?}/.reopen"
    remove_old
    if [ "$tasks" = yes ]; then
        # shellcheck disable=SC2086 # no word without MCP
        "$new_bin" tasks install $mcp </dev/null >"$work/tasks" 2>&1 ||
            say "warning: the tasks were not installed: run sessionbay tasks install $mcp"
    fi

    say ""
    say "Moved to SessionBay."
    say "  - Log your browsers in again: sessionbay login"
    say "  - Codex: approve the hooks again with: sessionbay hooks approve. A Codex session that asks about them waits for you."
    say "  - Update SessionBay on linked servers too: the old and the new version do not talk to each other."
    say "  - Change scripts and MCP entries of your own that run helmyard to run sessionbay."
    if [ -s "$work/notes" ]; then cat "$work/notes"; fi
    say "  - The backup is $old_config and $old_data. Delete it when all is well."
}

main() {
    yes=no force=no phase=checking stopped='' tab=$(printf '\t')
    for argument in "$@"; do
        case $argument in
        --yes) yes=yes ;;
        --force) force=yes ;;
        *) die "usage: migrate-from-helmyard.sh [--yes] [--force]" ;;
        esac
    done
    places
    work=$(mktemp -d)
    trap leave EXIT
    trap 'exit 1' INT TERM HUP
    : >"$work/notes"
    : >"$work/sessions"
    # A run that was cut off after SessionBay took over only has to reopen what is left.
    if [ -f "$new_data/.reopen" ] && [ "$(id -u)" != 0 ]; then
        say "An earlier run was cut off while it reopened the sessions. Going on."
        answers "$new_bin" || die "SessionBay does not answer. Look with: $new_bin doctor"
        finish
        return
    fi
    check
    if [ -f "$mark" ]; then
        say "An earlier run was cut off. Putting Helmyard back first."
        if [ -f "$new_data/.sessions" ]; then cp "$new_data/.sessions" "$work/sessions"; fi
        drop_new
        for unit in $old_units; do
            if [ -f "$units/$unit$suffix" ] && ! active "$unit"; then start_unit "$unit"; fi
        done
        if answers "$old_bin"; then reopen "$old_bin" "$work/sessions"; fi
    fi
    check_busy
    note_sessions || unchanged "Helmyard does not list its sessions. Is it running?"
    explain
    download

    # Looked at again: the download and the question took a while.
    check_busy
    note_sessions || unchanged "Helmyard does not list its sessions. Is it running?"

    phase=moving
    for unit in $old_units; do
        if active "$unit"; then
            stopped="$stopped $unit"
            stop_unit "$unit"
        fi
    done
    copy
    keep_hooks
    copy_dropins
    say "Installing SessionBay ..."
    install_new
    unit_changes
    old_mentions
    take_sessions
    adopt_keys
    finish
}

main "$@"
