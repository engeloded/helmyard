#!/bin/sh
# Keeps an SSH tunnel to a SessionBay on another machine open, as a service of the user who runs this. It
# runs on that user's own computer, a Mac or Linux, and comes from the other machine:
#
#   ssh me@my-server "sh -c 'PATH=~/.local/bin:\$PATH sessionbay network tunnel'" | sh -s -- me@my-server
#
# With --remove before the address it takes the tunnel out again. It needs no root, and writes one file.
set -eu

# What "sessionbay network tunnel" fills in: the port there, the name for browsers and a login code.
remote_port='@PORT@'
browser_host='@HOST@'
code='@CODE@'

# All of it is in functions that the last line calls, so that a copy which is cut off runs nothing.

die() {
    echo "sessionbay tunnel: $1" >&2
    exit 1
}

usage="give the address that you give to ssh, such as me@my-server, or ssh://me@my-server:2222"

# check_address takes the addresses that SessionBay takes. ssh wants no brackets in one.
check_address() {
    rest=${1#ssh://}
    case $rest in
    '' | [!0-9A-Za-z_]* | *[!0-9A-Za-z_.@:%+-]*) die "\"$1\" is no address for SSH: $usage" ;;
    esac
    [ "${#rest}" -le 251 ] || die "the address is too long"
}

# by_service runs ssh as the service will: it asks nothing and shares no connection. The variable of the
# agent that holds keys is the service's, and not this terminal's.
by_service() {
    if [ -n "$agent" ]; then
        SSH_AUTH_SOCK=$agent ssh -n -T -o BatchMode=yes -o ConnectTimeout=15 -o ControlMaster=no -o ControlPath=none \
            -o RemoteCommand=none -o ClearAllForwardings=yes -- "$address" true
    else
        (
            unset SSH_AUTH_SOCK
            ssh -n -T -o BatchMode=yes -o ConnectTimeout=15 -o ControlMaster=no -o ControlPath=none \
                -o RemoteCommand=none -o ClearAllForwardings=yes -- "$address" true
        )
    fi
}

check_login() {
    why=$(by_service 2>&1) && return 0
    echo "$why" | sed 's/^/  /' >&2
    die "ssh cannot log in to $address without typing, which a service needs, since nobody is there to type.
Nothing was changed. Use a key that asks for no passphrase, or one that your system's own agent holds for services too:
  ssh-keygen -t ed25519      makes a key, if you have none
  ssh-copy-id $address
Then run this again. Until then, a tunnel that you start by hand works as well."
}

# is_free says that nothing listens at the port, on neither loopback: browsers try both.
is_free() {
    for host in 127.0.0.1 '[::1]'; do
        status=0
        curl -s -o /dev/null --noproxy '*' --max-time 3 "http://$host:$1/" || status=$?
        [ "$status" = 7 ] || return 1 # 7 is a connection that was refused
    done
}

choose_port() {
    for port in $own_port "$remote_port" 7272 7373 7474 7575; do
        [ "$port" != "$own_port" ] || return 0 # this tunnel's own
        if is_free "$port"; then return 0; fi
    done
    die "the ports $remote_port, 7272, 7373, 7474 and 7575 of this computer are all taken. Nothing was changed"
}

xml() { printf '%s' "$1" | sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g'; }

# unit_word quotes a word for systemd, which reads % and \ too.
unit_word() { printf '"%s"' "$(printf '%s' "$1" | sed 's/[\\"]/\\&/g; s/%/%%/g; s/\$/$$/g')"; }
unit_value() { printf '%s' "$1" | sed 's/[\\"]/\\&/g; s/%/%%/g'; }

# words prints what the service runs, each word through the function $1.
words() {
    for word in "$ssh" -N -T -o BatchMode=yes -o ExitOnForwardFailure=yes -o ServerAliveInterval=15 \
        -o ServerAliveCountMax=3 -o ConnectTimeout=15 -o ControlMaster=no -o ControlPath=none -o RemoteCommand=none \
        -o GatewayPorts=no -o ForwardAgent=no -o ForwardX11=no -o PermitLocalCommand=no \
        -L "$port:127.0.0.1:$remote_port" -- "$address"; do
        "$1" "$word"
    done
}

unit_part() { printf ' %s' "$(unit_word "$1")"; }
plist_part() { printf '    <string>%s</string>\n' "$(xml "$1")"; }

write_unit() {
    cat <<EOF
# Written by "sessionbay network tunnel", which replaces it.
[Unit]
Description=SSH tunnel to the SessionBay on $(unit_value "$address")
StartLimitIntervalSec=0

[Service]
Environment="SESSIONBAY_TUNNEL=$port $(unit_value "$address")"
Environment="PATH=$(unit_value "$PATH")"
ExecStart=$(words unit_part | sed 's/^ //')
Restart=always
RestartSec=10

[Install]
WantedBy=default.target
EOF
}

write_plist() {
    cat <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$name</string>
  <key>ProgramArguments</key>
  <array>
$(words plist_part)
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>SESSIONBAY_TUNNEL</key><string>$port $address</string>
    <key>PATH</key><string>$(xml "$PATH")</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>10</integer>
</dict>
</plist>
EOF
}

# The two systems differ in where the file is and in how it is started and stopped.
find_system() {
    name=$(printf '%s' "${address#ssh://}" | tr -c '0-9A-Za-z_\n' '-')
    agent=
    case $(uname -s) in
    Linux)
        system=linux
        name=sessionbay-tunnel-$name.service
        file=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/$name
        shown=$(systemctl --user show-environment 2>/dev/null) ||
            die "this Linux has no systemd session of yours, which runs the tunnel. Nothing was changed"
        agent=$(printf '%s\n' "$shown" | sed -n 's/^SSH_AUTH_SOCK=//p')
        ;;
    Darwin)
        system=mac
        name=local.sessionbay.tunnel.$name
        file=$HOME/Library/LaunchAgents/$name.plist
        domain=gui/$(id -u)
        launchctl print "$domain" >/dev/null 2>&1 ||
            die "launchd has no desktop session of yours: run this in Terminal on the Mac itself. Nothing was changed"
        agent=$(launchctl getenv SSH_AUTH_SOCK 2>/dev/null) || agent=
        ;;
    *) die "this works on a Mac and on Linux only. Nothing was changed" ;;
    esac
}

# find_own reads the port of an earlier run for this address. A file of anybody else is left alone.
find_own() {
    own_port=
    [ -e "$file" ] || [ -L "$file" ] || return 0
    own=$(sed -n 's/.*SESSIONBAY_TUNNEL[^0-9]*\([0-9][0-9]*\) \([^"<]*\).*/\1 \2/p' "$file" | sed 's/%%/%/g')
    [ "${own#* }" = "$address" ] || die "$file is not the tunnel to $address. Nothing was changed"
    own_port=${own%% *}
}

stop() {
    if [ "$system" = linux ]; then
        systemctl --user disable --now "$name" >/dev/null 2>&1 || true
    else
        launchctl bootout "$domain/$name" >/dev/null 2>&1 || true
    fi
}

take_out() {
    stop
    rm -f "$file"
    if [ "$system" = linux ]; then systemctl --user daemon-reload || true; fi
}

start() {
    if [ "$system" = linux ]; then
        systemctl --user daemon-reload && systemctl --user enable "$name" >/dev/null 2>&1 &&
            systemctl --user restart "$name"
        return
    fi
    launchctl enable "$domain/$name" || return 1
    # launchd needs a moment to let go of an earlier one.
    for _ in 1 2 3 4 5 6 7 8 9 10; do
        if launchctl bootstrap "$domain" "$file" 2>/dev/null; then return 0; fi
        sleep 1
    done
    return 1
}

# answers says that SessionBay is at the other end.
# The private name goes through the input, since every user of the computer can read arguments.
answers() {
    printf 'header = "Host: %s:%s"\n' "$browser_host" "$port" |
        curl -fsS --noproxy '*' --max-time 5 -K - "http://127.0.0.1:$port/api/healthz" 2>/dev/null |
        grep -q '"status":"ok"'
}

await() {
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        if answers; then return 0; fi
        sleep 1
    done
    return 1
}

# undo leaves the computer as it was: with the earlier tunnel to this address, if there was one.
undo() {
    [ -n "$changing" ] || return 0
    changing=
    if [ -z "$own_port" ]; then
        take_out
        echo "The service was taken out again." >&2
        return
    fi
    stop
    mv -f "$old" "$file"
    if start; then
        echo "The tunnel that was here before is back, at port $own_port." >&2
    else
        echo "The file of the tunnel that was here before is back, but it could not be started: $file" >&2
    fi
}

write_file() {
    mkdir -p "$(dirname "$file")"
    new=$file.new.$$
    old=$file.old.$$
    changing=
    trap 'undo; rm -f "$new" "$old"' EXIT
    trap 'exit 1' HUP INT TERM
    if [ -n "$own_port" ]; then cp -p "$file" "$old"; fi
    changing=yes
    if [ -n "$own_port" ]; then stop; fi
    if [ "$system" = linux ]; then write_unit >"$new"; else write_plist >"$new"; fi
    mv -f "$new" "$file"
}

main() {
    LC_ALL=C
    export LC_ALL
    umask 077
    remove=
    if [ "${1:-}" = --remove ]; then
        remove=yes
        shift
    fi
    [ "$#" = 1 ] || die "$usage"
    address=$1
    check_address "$address"
    [ "$(id -u)" != 0 ] || die "do not run this as root: it works for the user who runs it"
    find_system
    find_own
    if [ -n "$remove" ]; then
        [ -n "$own_port" ] || die "there is no tunnel to $address on this computer"
        take_out
        echo "The tunnel to $address was removed."
        return
    fi
    command -v curl >/dev/null 2>&1 || die "curl is needed: install it, then run this again"
    ssh=$(command -v ssh) || die "ssh is not found"

    echo "Checking that ssh logs in to $address without typing ..."
    check_login
    choose_port
    write_file
    if ! start || ! await; then
        die "SessionBay did not answer through the tunnel.
To see why, run this and look at what ssh says:
  ssh -N -o ExitOnForwardFailure=yes -L $port:127.0.0.1:$remote_port $address"
    fi
    changing=

    echo "The tunnel to $address runs. It comes back by itself after a drop, a sleep and your next login."
    if [ "$port" != "$remote_port" ]; then
        echo "Port $remote_port of this computer is taken, so it is at port $port here."
    fi
    printf '\nOpen this in Chrome or Firefox on this computer and press "Log in":\n  http://%s:%s/login#code=%s\n' \
        "$browser_host" "$port" "$code"
    printf 'The code works for one browser, once, within 10 minutes.\n\nTo remove the tunnel:\n'
    if [ "$system" = linux ]; then
        printf '  systemctl --user disable --now %s && rm "%s"\n' "$name" "$file"
    else
        printf '  launchctl bootout %s/%s; rm "%s"\n' "$domain" "$name" "$file"
    fi
    printf 'or run the same command again with --remove before the address: ... | sh -s -- --remove %s\n' "$address"
}

main "$@" </dev/null
