# shellcheck shell=bash disable=SC2154 # run.sh sets storage, run, mark and the ports
# One small virtual machine of our own on a Proxmox host. run.sh sources this.
#
# Its network is QEMU's own: no bridge of the host, no address in the user's network, and the only ways in are
# ports of 127.0.0.1 on the host that forward here. The ways out are open: like any program of the host it reaches the
# internet, the user's network and what listens on 127.0.0.1 of the host. So try only a release that you trust.
# Nothing of the host or of another guest is changed.

name=sessionbay-e2e
image_url=https://cloud.debian.org/images/cloud/trixie/latest
image_name=debian-13-genericcloud-amd64.qcow2

machine() { sudo -n qm "$@"; }
node=$(hostname -s)
id='' made='' part=''

# A machine is ours only with our name and the mark of this very run.
is_ours() {
    local config
    config=$(machine config "$id" 2>/dev/null) || return 1
    grep -qx "name: $name" <<<"$config" && grep -q "^description: .*$mark" <<<"$config"
}

destroy_machine() {
    [ -n "$made" ] || return 0
    if ! is_ours; then
        echo "no machine $id that this run made, so none is removed" >&2
        return 1
    fi
    machine stop "$id" --timeout 20 >/dev/null 2>&1 || true
    # No --purge: that takes the number out of the jobs for backups too, where it can stand for a guest of the user.
    if ! machine destroy "$id" >/dev/null; then
        echo "machine $id could NOT be destroyed: look at it with sudo qm config $id" >&2
        return 1
    fi
    made=
    # Proxmox only warns of a disk that it could not remove. It is named and not touched: the number is free again, and
    # can be somebody else's by now.
    local left
    if ! left=$(disks_of "$id") || [ -n "$left" ]; then
        echo "machine $id is destroyed, but look whether these disks were its own: ${left:-the storage gave no answer}" >&2
        return 1
    fi
    echo "machine $id is destroyed"
}

# disks_of NUMBER: the disks on the storage that have this number. It fails when the storage does not answer.
disks_of() {
    local listed
    listed=$(sudo -n pvesm list "$storage" --vmid "$1") || return 1
    tail -n +2 <<<"$listed" | awk '{ print $1 }'
}

fetch_image() {
    local sum cache=${XDG_CACHE_HOME:-$HOME/.cache}/sessionbay-test
    image=$cache/debian-13.qcow2
    [ -f "$image" ] && return
    mkdir -p "$cache"
    echo "== fetch the image of Debian"
    part=$(mktemp "$cache/part.XXXXXX") # run.sh removes it if this ends early
    curl -fsSL -o "$part" "$image_url/$image_name"
    sum=$(curl -fsSL "$image_url/SHA512SUMS" | awk -v name="$image_name" '$2 == name { print $1 }')
    if [ -z "$sum" ]; then
        echo "Debian names no checksum of $image_name" >&2
        exit 1
    fi
    sha512sum --quiet -c <<<"$sum  $part"
    mv "$part" "$image"
    part=
}

# find_number sets id to one that no machine and no disk has. Another could be made at this moment, whose disk is there
# first, and a number that some disk still has would mix that disk up with ours.
find_number() {
    local next disks
    next=$(sudo -n pvesh get /cluster/nextid | tr -dc 0-9)
    for id in $(seq "$next" $((next + 50))); do
        sudo -n pvesh get /cluster/nextid --vmid "$id" >/dev/null 2>&1 || continue
        if ! disks=$(disks_of "$id"); then
            echo "cannot list the disks of the storage $storage" >&2
            exit 1
        fi
        [ -n "$disks" ] || return 0
    done
    echo "no free number for a machine from $next on" >&2
    exit 1
}

create_machine() {
    if machine list | awk '{ print $2 }' | grep -qx "$name"; then
        echo "a machine named $name exists already: remove it first" >&2
        exit 1
    fi
    find_number
    ssh-keygen -q -t ed25519 -N '' -C "$name" -f "$run/key"
    # The number is taken only if no other machine got it meanwhile: qm create refuses one that exists. An interrupt can
    # come before the next line though the machine is there, so it counts as made from here on. is_ours tells whose it is.
    made=1
    machine create "$id" --name "$name" --description "A throwaway of test/vm/run.sh, $mark" --memory "$MEMORY" --balloon 0 --cores 1 --cpu host \
        --ostype l26 --scsihw virtio-scsi-single --net0 virtio --serial0 socket --vga serial0 --onboot 0 --tags throwaway >/dev/null
    machine set "$id" --scsi0 "$storage:0,import-from=$image,discard=on" --ide2 "$storage:cloudinit" --boot order=scsi0 \
        --ciuser admin --sshkeys "$run/key.pub" --ipconfig0 ip=dhcp --ciupgrade 0 >/dev/null
    machine disk resize "$id" scsi0 6G >/dev/null
    echo "== machine $id: 1 core, $MEMORY MB"
}

free_port() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

# forward HOST_PORT GUEST_PORT: only from this computer itself. It lasts until the machine is stopped, over its reboots.
forward() {
    local said
    said=$(sudo -n pvesh create "/nodes/$node/qemu/$id/monitor" --command "hostfwd_add net0 tcp:127.0.0.1:$1-:$2")
    # QEMU only says it when it cannot, and the command goes well all the same.
    if grep -qiE 'error|could not|invalid' <<<"$said"; then
        echo "port $1 cannot be forwarded: $said" >&2
        exit 1
    fi
}

start_machine() {
    machine start "$id" >/dev/null
    forward "$ssh_port" 22
    forward "$port" "$port"
    forward "$https_port" 443
    cat >"$run/ssh_config" <<END
Host vm
    HostName 127.0.0.1
    Port $ssh_port
    User admin
    IdentityFile $run/key
    IdentitiesOnly yes
    BatchMode yes
    ConnectTimeout 5
    LogLevel ERROR
    StrictHostKeyChecking accept-new
    UserKnownHostsFile $run/known_hosts
    ServerAliveInterval 10
END
    wait_up ""
}

in_vm() { ssh -F "$run/ssh_config" vm "$@"; }

copy_in() { in_vm "sudo install -D -m ${3:-644} /dev/stdin $2" <"$1"; }

boot_id() { in_vm cat /proc/sys/kernel/random/boot_id 2>/dev/null; }

# wait_up [BOOT_ID]: up, and after another boot than that one.
wait_up() {
    local now
    for _ in $(seq 90); do
        now=$(boot_id || true)
        if [ -n "$now" ] && [ "$now" != "${1:-}" ]; then
            case $(in_vm systemctl is-system-running 2>/dev/null || true) in running | degraded) return ;; esac
        fi
        sleep 1
    done
    echo "the machine did not come up" >&2
    exit 1
}
