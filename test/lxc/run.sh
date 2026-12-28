#!/bin/bash
# Installs Helmyard in a throwaway Proxmox container, reboots it and checks what came back.
# Run it on a Proxmox host by a user with sudo:
#
#   test/lxc/run.sh STORAGE TEMPLATE OLD.tar.gz NEW.tar.gz
#
# STORAGE holds the container's disk, TEMPLATE is a Debian one as "pveam list" names it, and the
# archives are two releases: NEW upgrades OLD. BRIDGE (vmbr0) needs DHCP and the internet.
# It makes one container and destroys only that one; KEEP=1 leaves it. WITHOUT_VSCODE=1 skips
# VS Code. Otherwise you accept its license for that container:
# https://aka.ms/vscode-server-license
# NAME names the container otherwise than helmyard-test; suite.py, which runs this too, does that.
# shellcheck disable=SC2032,SC2033 # "sudo pct" means the program
set -euo pipefail

[ $# = 4 ] || { sed -n '2,14s/^# \{0,1\}//p' "$0" >&2; exit 2; }
storage=$1 template=$2 old=$3 new=$4
here=$(dirname -- "$(readlink -f -- "$0")")
name=${NAME:-helmyard-test}
for file in "$old" "$new"; do [ -f "$file" ] || { echo "no archive $file" >&2; exit 2; }; done

pct() { sudo -n pct "$@"; }
in_ct() { pct exec "$id" -- "$@"; }
# Guest steps run as root; guest.py becomes the test user itself, without a login.
step() { echo "== $*"; in_ct python3 /opt/test/guest.py "$@"; }

if sudo -n pct list | awk '{print $NF}' | grep -qx "$name"; then
    echo "a container named $name exists already: remove it first" >&2
    exit 1
fi
# Two that ask at the same moment get the same number, and only one of them can have it.
free_number() {
    id=$(sudo -n pvesh get /cluster/nextid | tr -dc 0-9)
    # A number that some disk still has would mix that disk up with ours.
    if sudo -n pvesm list "$storage" --vmid "$id" | tail -n +2 | grep -q .; then
        echo "the storage has a disk of number $id already" >&2
        return 1
    fi
}

# The host can be busy with the disk for a moment. Then pct destroys the container, only warns and leaves the disk.
free_disk() {
    for _ in $(seq 20); do
        rows=$(sudo -n pvesm list "$storage" --vmid "$id") || return 1
        case $rows in *"$disk "*) ;; *) return 0 ;; esac
        # Somebody can have the number by now, and the disk's name with it.
        if pct config "$id" >/dev/null 2>&1; then return 1; fi
        sudo -n pvesm free "$disk" >/dev/null 2>&1 || sleep 3
    done
    return 1
}

made=
finish() {
    status=$?
    trap - EXIT INT TERM
    # Only ours: the number must still have our name.
    if [ -n "$made" ] && [ -z "${KEEP:-}" ] && [ "$(pct config "$id" | sed -n 's/^hostname: //p')" = "$name" ]; then
        disk=$(pct config "$id" | sed -n 's/^rootfs: \([^,]*\).*/\1/p')
        pct stop "$id" >/dev/null 2>&1 || true
        if pct destroy "$id" >/dev/null && free_disk; then
            echo "container $id is destroyed"
        else
            echo "container $id or its disk $disk is left: look at it" >&2
            status=1
        fi
    fi
    exit "$status"
}
trap finish EXIT
# A signal while it is being made counts afterwards, when it is known whether there is one to destroy.
stopped=
trap 'stopped=1' INT TERM

for try in 1 2 3 4 5; do
    if free_number; then
        echo "== container $id from $template"
        if said=$(pct create "$id" "$template" --hostname "$name" --unprivileged 1 --features nesting=1 \
            --cores 2 --memory 2048 --swap 0 --rootfs "$storage:8" --onboot 0 \
            --net0 "name=eth0,bridge=${BRIDGE:-vmbr0},ip=dhcp" 2>&1); then break; fi
        echo "$said" >&2
        # What a failed one left can be somebody else's by its number, so nothing is removed.
        case $said in *"already exists"* | *"already used"* | *lock*) ;; *) echo "look whether container or disk $id is left" >&2; exit 1 ;; esac
    fi
    [ "$try" != 5 ] && [ -z "$stopped" ] || exit 1
    sleep 3
done
made=1
trap 'exit 130' INT TERM
[ -z "$stopped" ] || exit 130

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
in_ct sh -c 'export DEBIAN_FRONTEND=noninteractive; apt-get -q update && apt-get -qy install tmux curl python3' >/dev/null 2>&1
in_ct mkdir -p /opt/test
pct push "$id" "$here/guest.py" /opt/test/guest.py --perms 644
pct push "$id" "$here/agent.py" /opt/test/agent.py --perms 644
pct push "$id" "$old" /opt/test/old.tar.gz --perms 644
pct push "$id" "$new" /opt/test/new.tar.gz --perms 644

step prepare
step install old
step doctor
step launch
step restart
step crash
step install new

echo "== reboot"
pct reboot "$id"
wait_up
step recovered
[ -n "${WITHOUT_VSCODE:-}" ] || step editor

echo "== power loss"
pct stop "$id"
pct start "$id"
wait_up
step recovered

[ -n "${WITHOUT_VSCODE:-}" ] || step editor_back

step uninstall
step purge
echo "all passed"
