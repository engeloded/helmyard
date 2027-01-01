#!/bin/bash
# Installs SessionBay in a throwaway Proxmox container, reboots it and checks what came back.
# Run it on a Proxmox host by a user with sudo:
#
#   test/lxc/run.sh STORAGE TEMPLATE OLD.tar.gz NEW.tar.gz
#
# STORAGE holds the container's disk, TEMPLATE is a Debian one as "pveam list" names it, and the
# archives are two releases: NEW upgrades OLD. BRIDGE (vmbr0) needs DHCP and the internet.
# It makes one container and destroys only that one; KEEP=1 leaves it. CTID is its number, else the
# next free one. The exit status is 4 when the container or its disk stays all the same: it says where
# its notes of them are. WITH_TASKS=1 also tries the ticket board, about 20 minutes. WITHOUT_VSCODE=1 skips
# VS Code. Otherwise you accept its license for that container:
# https://aka.ms/vscode-server-license
# NAME names the container otherwise than sessionbay-test; suite.py, which runs this too, does that.
# shellcheck disable=SC2032,SC2033 # "sudo pct" means the program
set -euo pipefail

[ $# = 4 ] || { sed -n '2,14s/^# \{0,1\}//p' "$0" >&2; exit 2; }
storage=$1 template=$2 old=$3 new=$4
here=$(dirname -- "$(readlink -f -- "$0")")
name=${NAME:-sessionbay-test}
for file in "$old" "$new"; do [ -f "$file" ] || { echo "no archive $file" >&2; exit 2; }; done

# Every command for the container goes through this: its number must still have our name.
pct() {
    local settings
    settings=$(sudo -n pct config "$id") || settings=
    if ! grep -qxF "hostname: $name" <<<"$settings"; then
        echo "container $id is not $name, or the host does not say so: nothing is done to it" >&2
        exit 1
    fi
    sudo -n pct "$1" "$id" "${@:2}"
}
in_ct() { pct exec -- "$@"; }
# Guest steps run as root; guest.py becomes the test user itself, without a login.
step() { echo "== $*"; in_ct python3 /opt/test/guest.py "$@"; }
tasks() { [ -z "${WITH_TASKS:-}" ] || step tasks "$1"; }

# lab/proxmox.py makes and destroys the container, for the suite too: it copes with a number that somebody else takes
# at the same moment, and removes a disk only when it is sure that it is this one. Its notes say what is left after a crash.
notes=${NOTES:-$(mktemp "/var/tmp/sessionbay-lxc-run.XXXXXX")}
made=
# A signal can end a command whose output goes elsewhere: what finish says still has to be seen.
exec 3>&1 4>&2
finish() {
    status=$?
    exec >&3 2>&4
    trap - EXIT
    trap '' INT TERM HUP
    if [ -z "$made" ]; then
        # The notes are kept when a create was begun and nobody knows what came of it.
        if [ -z "${NOTES:-}" ] && ! grep -q '^making' "$notes"; then rm -f "$notes"; fi
    elif [ -n "${KEEP:-}" ]; then
        echo "container $id is kept, its notes are in $notes"
    elif python3 -B "$here/lab/proxmox.py" destroy "$notes" "$storage" "$id"; then
        echo "container $id is destroyed"
        if [ -z "${NOTES:-}" ]; then rm -f "$notes"; fi
    else
        echo "container $id or its disk is left: look at it. The notes are in $notes" >&2
        status=4
    fi
    exit "$status"
}
trap finish EXIT
# A signal while it is being made counts afterwards, when it is known whether there is one to destroy.
stopped=
trap 'stopped=1' INT TERM HUP
if id=$(python3 -B "$here/lab/proxmox.py" create "$notes" "$storage" "${BRIDGE:-vmbr0}" "$name" "$template" ${CTID:+"$CTID"}); then made=1; else exit; fi
trap 'exit 130' INT TERM HUP
[ -z "$stopped" ] || exit 130
echo "== container $id from $template"

wait_up() {
    for _ in $(seq 60); do
        case $(in_ct systemctl is-system-running 2>/dev/null || true) in running | degraded) return ;; esac
        sleep 1
    done
    echo "the container did not come up" >&2
    exit 1
}

pct start
wait_up
for _ in $(seq 60); do in_ct getent hosts deb.debian.org >/dev/null 2>&1 && break; sleep 1; done
in_ct sh -c 'export DEBIAN_FRONTEND=noninteractive; apt-get -q update && apt-get -qy install tmux curl python3 '"${WITH_TASKS:+git python3-venv procps}" >/dev/null 2>&1
in_ct mkdir -p /opt/test
pct push "$here/guest.py" /opt/test/guest.py --perms 644
pct push "$here/agent.py" /opt/test/agent.py --perms 644
pct push "$here/tasks.py" /opt/test/tasks.py --perms 644
pct push "$old" /opt/test/old.tar.gz --perms 644
pct push "$new" /opt/test/new.tar.gz --perms 644

step prepare
step install old
step doctor
step launch
step restart
step crash
step install new

tasks fresh
# "move" needs neither the daemon nor the board of the others, and "outage" mostly waits.
tasks move &
moved=$!
tasks outage
wait "$moved"
tasks before_reboot

echo "== reboot"
pct reboot
wait_up
step recovered
tasks after_reboot
[ -n "${WITHOUT_VSCODE:-}" ] || step editor

echo "== power loss"
tasks before_stop
tasks writing
pct stop
pct start
wait_up
step recovered
tasks after_stop

[ -n "${WITHOUT_VSCODE:-}" ] || step editor_back

tasks recover
step uninstall
step purge ${WITH_TASKS:+boards}
echo "all passed"
