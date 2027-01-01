#!/bin/bash
# Installs a release of SessionBay in a throwaway virtual machine of Proxmox and opens it to other devices for real:
# systemd, a reboot, a proxy with https, and browsers on this host that come over the network.
# Run it on a Proxmox host by a user with sudo, after "npm ci" and "npx playwright install chromium" in web/:
#
#   test/vm/run.sh STORAGE RELEASE.tar.gz
#
# STORAGE holds the machine's disk, for example local-zfs. It makes one machine with 1 core and 512 MB (MEMORY) and
# destroys only that one; KEEP=1 leaves it. Nobody on your network reaches the machine, but it reaches your network, so
# try only a release that you trust: see machine.sh. SHOTS=folder keeps screenshots.
#
# This cannot run on GitHub, and nothing starts it by itself.
set -euo pipefail

[ $# = 2 ] || { sed -n '2,13s/^# \{0,1\}//p' "$0" >&2; exit 2; }
storage=$1 release=$2
[ -f "$release" ] || { echo "no archive $release" >&2; exit 2; }
here=$(dirname -- "$(readlink -f -- "$0")")
export SHOTS=${SHOTS:+$(readlink -m -- "$SHOTS")}
MEMORY=${MEMORY:-512}
mark="run $(date +%s)-$$"
run=$(mktemp -d)
# shellcheck source=test/vm/machine.sh
. "$here/machine.sh"

finish() {
    status=$?
    trap - EXIT
    trap '' INT TERM HUP # a second Ctrl-C must not end this before it has said what is left
    exec >&3 2>&3        # an interrupt can come inside a command whose output goes elsewhere
    [ -z "$part" ] || rm -f "$part"
    if [ -n "${KEEP:-}" ] && [ -n "$made" ] && is_ours; then
        echo "machine $id stays, and what leads there: ssh -F $run/ssh_config vm"
        echo "remove it with: sudo qm stop $id && sudo qm destroy $id"
    else
        destroy_machine || status=1
        rm -rf "$run"
    fi
    exit "$status"
}
exec 3>&2
trap finish EXIT
trap 'exit 130' INT TERM HUP

# Guest steps run as root; guest.py becomes the test user itself, without a login. As a service, since a login inside
# the session of ssh would get none of its own from systemd.
step() { echo "== $*"; in_vm sudo systemd-run --quiet --pipe --wait --collect python3 /opt/test/guest.py "$@"; }
browser() { echo "== browser: $1"; (cd "$here/../../web" && npx playwright test -c playwright.vm.config.ts "$1"); }

fetch_image
ssh_port=$(free_port)
port=$(free_port)
https_port=$(free_port)
create_machine
start_machine
export SESSIONBAY_VM=$run SESSIONBAY_VM_PORT=$port SESSIONBAY_VM_HTTPS=$https_port

echo "== programs of Debian"
in_vm 'sudo sh -c "export DEBIAN_FRONTEND=noninteractive; apt-get -q update && apt-get -qy --no-install-recommends install tmux curl python3 polkitd caddy"' >"$run/apt.log" 2>&1 ||
    { tail -20 "$run/apt.log" >&2; exit 1; }
copy_in "$here/../lxc/guest.py" /opt/test/guest.py
copy_in "$here/../lxc/agent.py" /opt/test/agent.py
copy_in "$here/proxy.sh" /opt/test/proxy.sh
copy_in "$release" /opt/test/old.tar.gz
in_vm sudo ln /opt/test/old.tar.gz /opt/test/new.tar.gz

step prepare
# As on a server whose user first opens it over the network.
in_vm "echo 'listen: 0.0.0.0:$port' | sudo -u tester tee -a /home/tester/.config/sessionbay/config.yaml" >/dev/null
in_vm sudo sh /opt/test/proxy.sh "$port" # before the first start, which reads whom the machine trusts
step install old
step doctor
step launch
browser open
step restart

echo "== reboot"
before=$(boot_id)
in_vm sudo systemctl reboot || true
wait_up "$before"
step recovered
browser after-boot

echo "== power loss"
before=$(boot_id)
machine reset "$id" >/dev/null
wait_up "$before"
step recovered
browser remove

step install new # the same release once more, over itself
step uninstall
step purge
echo "all passed"
