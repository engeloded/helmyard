#!/usr/bin/env python3
"""Stands in for a Proxmox host, for the tests of the suite itself: what "sudo" would run, on made up guests and disks.

As a program it is the "sudo" of run.sh: its state is in the file STANDIN. It never runs anything of the real host.
"""
import json
import os
import re
import sys
import time

NODE = "/etc/pve/nodes/here"
POOL = "tank/data"


def empty(**more):
    return {
        "lxc": {},  # number: name, with this program's containers and those of others
        "other": {},  # number: the settings' path of a machine, or of a guest on another node
        "zfs": {},  # disk: guid
        "guid": 1000,
        "stopped": [],
        "unmounted": [],
        "holders": 0,  # how often the disk is still used when somebody looks
        "unmount_busy": 0,  # how often it cannot be unmounted
        "half": False,  # a create fails and leaves the container
        "taken": [],  # numbers that somebody else takes just before a create
        "says": {},  # the start of a command: [status, out, err] instead of doing it
        "after": {},  # the start of a command: what somebody else does right after it, [what, number]
        "type": "zfspool",
        "slow": 0,  # seconds for a create
        "slow_at": "",  # the start of a command that takes a second, and makes the file STANDIN.slow when it begins
        "calls": [], **more}


def disk(number):
    return f"subvol-{number}-disk-0"


def new_disk(state, number):
    state["guid"] += 1
    state["zfs"][disk(number)] = str(state["guid"])


def by_others(state, what, number):
    """Somebody else makes a guest with a disk of the usual name, or only the disk so far."""
    new_disk(state, number)
    if what == "container":
        state["lxc"][str(number)] = "somebody-elses"
    elif what == "machine":
        state["other"][str(number)] = f"{NODE}/qemu-server/{number}.conf"


def run(state, words):
    """Gives the status, what is said and the errors."""
    line = " ".join(words)
    state["calls"].append(line)
    for start, answer in state["says"].items():
        if line.startswith(start):
            return answer
    answer = act(state, list(words), line)
    for start in [one for one in state["after"] if line.startswith(one)]:
        by_others(state, *state["after"].pop(start))
    return answer


def act(state, words, line):
    verb = tuple(words[:2])
    if line.startswith("pvesh get /cluster/nextid"):
        used = {*state["lxc"], *state["other"]}
        if "--vmid" in words:
            wanted = words[words.index("--vmid") + 1]
            is_free = wanted not in used and int(wanted) >= 100
            return (0, f"{wanted}\n", "") if is_free else (2, "", f"VM {wanted} cannot be used\n")
        return 0, f"{next(n for n in range(500, 999) if str(n) not in used)}\n", ""
    if line.startswith("pvesh get /storage/"):
        return 0, json.dumps({"type": state["type"], "pool": POOL}), ""
    if verb == ("pvesm", "list"):
        rows = [f"store:{one}  subvol rootdir 1 {words[-1]}" for one in state["zfs"] if f"-{words[-1]}-" in one]
        return 0, "\n".join(["Volid Format Type Size VMID", *rows]) + "\n", ""
    if words[0] == "find":
        number = words[-1].split(".")[0]
        found = [state["other"][number]] if number in state["other"] else [f"{NODE}/lxc/{number}.conf"] if number in state["lxc"] else []
        return 0, "".join(one + "\n" for one in found), ""
    if words[:2] == ["zfs", "get"]:
        return guid(state, words[-1])
    if words[:2] == ["sh", "-c"]:
        return shell(state, words[2])
    if words[0] == "pct":
        return pct(state, words[1:])
    return 127, "", f"the stand-in does not know: {line}"


def guid(state, dataset):
    found = state["zfs"].get(dataset.rpartition("/")[2])
    return (0, found + "\n", "") if found else (1, "", f"cannot open '{dataset}': dataset does not exist\n")


def shell(state, script):
    if "mountinfo" in script:
        state["holders"] = max(0, state["holders"] - 1)
        return 0, ("4242 bwrap\n" if state["holders"] else "") + "looked\n", ""
    found = re.fullmatch(r'\[ "\$\(zfs get -H -p -o value guid (\S+)\)" = (\d+) \] && (zfs unmount|exec pvesm free) (\S+)', script)
    if not found:
        return 127, "", f"the stand-in does not know: {script}"
    dataset, wanted, what, _ = found.groups()
    if guid(state, dataset)[1].strip() != wanted:
        return 1, "", ""
    name = dataset.rpartition("/")[2]
    if what == "zfs unmount":
        if state["unmount_busy"]:
            state["unmount_busy"] -= 1
            return 1, "", f"cannot unmount '{dataset}': pool or dataset is busy"
        if name in state["unmounted"]:
            return 1, "", f"cannot unmount '{dataset}': not currently mounted"
        state["unmounted"].append(name)
    elif state["holders"]:
        state["holders"] -= 1
        return 1, "", "dataset is busy"
    else:
        del state["zfs"][name]
    return 0, "", ""


def pct(state, words):
    verb, number = words[0], words[1] if len(words) > 1 else ""
    if verb == "list":
        return 0, "".join(["VMID Status Lock Name\n", *[f"{n} running {name}\n" for n, name in state["lxc"].items()]]), ""
    if verb in ("create", "clone"):
        return make(state, number if verb == "create" else words[2], words)
    if number not in state["lxc"]:
        return 2, "", f"Configuration file 'nodes/here/lxc/{number}.conf' does not exist\n"
    if verb == "config":
        return 0, f"arch: amd64\nhostname: {state['lxc'][number]}\nrootfs: store:{disk(number)},size=8G\n", ""
    if verb == "stop":
        state["stopped"].append(number)
    elif verb == "status":
        return 0, f"status: {'stopped' if number in state['stopped'] else 'running'}\n", ""
    elif verb == "destroy":
        del state["lxc"][number]
        if state["holders"]:
            return 0, "", "WARN: failed to delete mountpoint volume: dataset is busy\n"
        state["zfs"].pop(disk(number), None)
    elif verb == "exec":
        return 0, "running\n" if "is-system-running" in words else "", ""
    return 0, "", ""


def make(state, number, words):
    if state["taken"]:
        by_others(state, state["taken"].pop(0), number)
    time.sleep(state["slow"])
    if number in state["lxc"] or number in state["other"]:
        return 255, "", f"unable to create CT {number} - {'CT' if number in state['lxc'] else 'VM'} {number} already exists on node 'here'\n"
    state["lxc"][number] = words[words.index("--hostname") + 1]
    new_disk(state, number)
    return (255, "", "it broke off") if state["half"] else (0, "", "")


def main():
    path = os.environ["STANDIN"]
    with open(path, encoding="utf-8") as file:
        state = json.load(file)
    if state["slow_at"] and " ".join(sys.argv[2:]).startswith(state["slow_at"]):
        with open(f"{path}.slow", "w", encoding="utf-8"):
            time.sleep(1)
    status, out, err = run(state, [one for one in sys.argv[1:] if one != "-n"])
    with open(path, "w", encoding="utf-8") as file:
        json.dump(state, file)
    sys.stdout.write(out)
    sys.stderr.write(err)
    return status


if __name__ == "__main__":
    sys.exit(main())
