#!/bin/bash
# Installs Helmyard in a throwaway Proxmox container, reboots it and checks what came back.
# Run it on a Proxmox host by a user with sudo:
#
#   test/lxc/run.sh STORAGE TEMPLATE OLD.tar.gz NEW.tar.gz
#
# STORAGE holds the container's disk, TEMPLATE is a Debian one as "pveam list" names it, and the
# archives are two releases: NEW upgrades OLD. BRIDGE (vmbr0) needs DHCP and the internet.
# It makes one container and destroys only that one; KEEP=1 leaves it. CTID is its number, else the
# next free one. WITH_TASKS=1 also tries the ticket board, about 20 minutes. WITHOUT_VSCODE=1 skips
# VS Code. Otherwise you accept its license for that container:
# https://aka.ms/vscode-server-license
# shellcheck disable=SC2032,SC2033 # "sudo pct" means the program
set -euo pipefail

[ $# = 4 ] || { sed -n '2,14s/^# \{0,1\}//p' "$0" >&2; exit 2; }
storage=$1 template=$2 old=$3 new=$4
here=$(dirname -- "$(readlink -f -- "$0")")
name=helmyard-test
for file in "$old" "$new"; do [ -f "$file" ] || { echo "no archive $file" >&2; exit 2; }; done

pct() { sudo -n pct "$@"; }
in_ct() { pct exec "$id" -- "$@"; }
# Guest steps run as root; guest.py becomes the test user itself, without a login.
step() { echo "== $*"; in_ct python3 /opt/test/guest.py "$@"; }
tasks() { [ -z "${WITH_TASKS:-}" ] || step tasks "$1"; }

if sudo -n pct list | awk '{print $NF}' | grep -qx "$name"; then
    echo "a container named $name exists already: remove it first" >&2
    exit 1
fi
# With a number it fails if a guest has it.
id=$(sudo -n pvesh get /cluster/nextid ${CTID:+--vmid "$CTID"} | tr -dc 0-9)
[ -n "$id" ] || exit 1
# A number that some disk still has would mix that disk up with ours.
if sudo -n pvesm list "$storage" --vmid "$id" | tail -n +2 | grep -q .; then
    echo "the storage has a disk of number $id already" >&2
    exit 1
fi

made=
finish() {
    status=$?
    trap - EXIT INT TERM
    # Only ours: the number must still have our name.
    if [ -n "$made" ] && [ -z "${KEEP:-}" ] && [ "$(pct config "$id" | sed -n 's/^hostname: //p')" = "$name" ]; then
        pct stop "$id" >/dev/null 2>&1 || true
        pct destroy "$id" >/dev/null
        # A busy disk outlives its container with no more than a warning.
        for disk in $(sudo -n pvesm list "$storage" --vmid "$id" | awk 'NR > 1 { print $1 }'); do
            sleep 5
            sudo -n pvesm free "$disk" >/dev/null || echo "its disk $disk is left: pvesm free $disk" >&2
        done
        echo "container $id is destroyed"
    fi
    exit "$status"
}
trap finish EXIT
trap 'exit 130' INT TERM

echo "== container $id from $template"
pct create "$id" "$template" --hostname "$name" --unprivileged 1 --features nesting=1 \
    --cores 2 --memory 2048 --swap 0 --rootfs "$storage:8" --onboot 0 \
    --net0 "name=eth0,bridge=${BRIDGE:-vmbr0},ip=dhcp" >/dev/null
made=1

wait_up() {
    for _ in $(seq 60); do
        case $(in_ct systemctl is-system-running 2>/dev/null || true) in running | degraded) return ;; esac
        sleep 1
    done
    echo "the container did not come up" >&2
    exit 1
}

pct start "$id"
wait_up
for _ in $(seq 60); do in_ct getent hosts deb.debian.org >/dev/null 2>&1 && break; sleep 1; done
in_ct sh -c 'export DEBIAN_FRONTEND=noninteractive; apt-get -q update && apt-get -qy install tmux curl python3 '"${WITH_TASKS:+git python3-venv procps}" >/dev/null 2>&1
in_ct mkdir -p /opt/test
pct push "$id" "$here/guest.py" /opt/test/guest.py --perms 644
pct push "$id" "$here/agent.py" /opt/test/agent.py --perms 644
pct push "$id" "$here/tasks.py" /opt/test/tasks.py --perms 644
pct push "$id" "$old" /opt/test/old.tar.gz --perms 644
pct push "$id" "$new" /opt/test/new.tar.gz --perms 644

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
pct reboot "$id"
wait_up
step recovered
tasks after_reboot
[ -n "${WITHOUT_VSCODE:-}" ] || step editor

echo "== power loss"
tasks before_stop
tasks writing
pct stop "$id"
pct start "$id"
wait_up
step recovered
tasks after_stop

[ -n "${WITHOUT_VSCODE:-}" ] || step editor_back

tasks recover
step uninstall
step purge ${WITH_TASKS:+boards}
echo "all passed"
