#!/usr/bin/env python3
"""Throwaway containers on this Proxmox host, and nothing else on it.

A container is this run's only once this run's own create or clone of it has succeeded. It is stopped or destroyed
only while its number still has its name. Its disk has a name that somebody else's can have a moment later, so a disk
that stayed is freed only by its identity, the guid of its ZFS dataset, which is noted before the container goes. What
cannot be told is not touched: it is reported.

The notes are a file with a line for each thing that happened, written before the next one is done, so that also after a
crash somebody can see what is left:

  making NUMBER NAME      a create or a clone begins
  made NUMBER NAME        and has succeeded
  refused NUMBER NAME     or has not, and nothing of that number is ours
  disk NUMBER NAME VOLUME GUID   its disk, before it is destroyed; GUID is "-" where the storage has none
  gone NUMBER NAME        the container and its disk are no longer there

run.sh uses this file as a program: proxmox.py create|destroy, see main().
"""
import glob
import json
import os
import re
import shlex
import signal
import stat
import subprocess
import sys
import threading
import time

PREFIX = "sessionbay-lxc"
TRIES = 8  # numbers, for one container
NAMES = re.compile(PREFIX + r"-[0-9a-f]{6}-(base|laptop|one|two|other[0-9]+|lifecycle)")  # each name that the suite gives
VOLUMES = re.compile(r"[A-Za-z][\w.-]*:\w[\w.-]*(/\w[\w.-]*)*")
FREE_TRIES = 20  # to remove a disk that stayed, a few seconds apart
LEFT = 4  # the exit status when something stays, of run.sh and the suite too
MOST = 4  # containers at once, the stopped one that the others are cloned from included
GUEST_ENV = ["env", "-i", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "LANG=C.UTF-8"]
RAN = "e2e-ran-to"  # with the status, the last line that a script in a container says when it was run at all
AS = "e2e-is-the-user"


class Broken(Exception):
    """Something that the checks need does not work, so that they cannot be made."""


class Done:
    """How a command ended. The status is None when it was not done in time."""

    def __init__(self, status, out, err=""):
        self.status, self.out, self.err = status, out, err

    @property
    def ok(self):
        return self.status == 0

    @property
    def said(self):
        return self.out + self.err


class Host:
    def __init__(self, run_id, storage, bridge, notes):
        self.run_id, self.storage, self.bridge, self.notes = run_id, storage, bridge, notes
        self.made = {}  # number: name
        self.disks = {}  # number: (volume, guid), of those that this run destroys
        self.unsure = {}  # number: why, where a command was cut off and may still go on: nothing more is done to it
        self.is_ending = False
        self.wanted = None  # the number that the next container has to get, else the next free one
        self.pause = 3  # seconds between two tries
        self.patience = 120  # seconds for the host to let go of a disk
        self.is_making = False  # a signal waits meanwhile: a container that is half made has no owner yet
        self.lock = threading.RLock()
        self._pool = None

    def command(self, *words, stdin=None, timeout=300, ending=False):
        """Runs a program of the host as root. A Ctrl-C at the suite does not cut it off."""
        if self.is_ending and not ending:
            raise Broken("the suite was stopped")
        try:
            done = subprocess.run(["sudo", "-n", *words], input=stdin, capture_output=True, timeout=timeout, start_new_session=True, check=False)
        except subprocess.TimeoutExpired as error:
            text = b"".join(part for part in (error.stdout, error.stderr) if part).decode(errors="replace")
            return Done(None, text, f"\n(not done within {timeout} s)")
        return Done(done.returncode, done.stdout.decode(errors="replace"), done.stderr.decode(errors="replace"))

    def must(self, *words, **more):
        done = self.command(*words, **more)
        if not done.ok:
            raise Broken(f"{' '.join(words[:4])} ended with {done.status}: {done.said.strip()[-600:]}")
        return done.out

    def note(self, what, number, name, *more):
        with open(self.notes, "a", encoding="utf-8") as file:
            file.write(" ".join([what, str(number), name, *more]) + "\n")

    def once(self, number, *words, timeout=300):
        """A command that changes a guest or a disk. One that is not done in time may go on, and could then meet what
        somebody else has at that number, so it is not tried again and nothing else is done after it."""
        done = self.command(*words, ending=True, timeout=timeout)
        if done.status is None:
            self.unsure[number] = f"{' '.join(words[:3])} was not done within {timeout} s and may still go on: look at number {number}"
            raise Broken(self.unsure[number])
        return done

    # ---- What the host has ----

    def config(self, number):
        """The container's settings, None when this host has no container of that number. That it cannot tell is
        an error, and never means that there is none."""
        done = self.command("pct", "config", str(number), ending=True)
        if done.ok:
            return done.out
        if re.search(rf"/{number}\.conf' does not exist", done.said):
            return None
        raise Broken(f"the host does not say what container {number} is: {done.said.strip()[-300:]}")

    def name_of(self, number):
        settings = self.config(number)
        if settings is None:
            return None
        found = re.search(r"^hostname: (\S+)$", settings, re.M)
        return found.group(1) if found else ""

    def is_ours(self, number):
        name = self.made.get(number)
        return name is not None and self.name_of(number) == name

    def guests_at(self, number):
        """The settings of a guest of that number on any node: containers and machines, also one that is being made."""
        return self.must("find", "/etc/pve/nodes", "-name", f"{number}.conf", ending=True).split()

    def _dataset(self, volume):
        """The ZFS dataset of a volume, None when its storage is not ZFS."""
        if self._pool is None:
            settings = json.loads(self.must("pvesh", "get", f"/storage/{self.storage}", "--output-format", "json", ending=True))
            self._pool = settings["pool"] if settings["type"] == "zfspool" else ""
        store, _, name = volume.partition(":")
        return f"{self._pool}/{name.rpartition('/')[2]}" if self._pool and store == self.storage else None

    def guid_of(self, volume):
        """What tells this disk from a later one of the same name. None when there is no such disk, "-" when the
        storage cannot tell."""
        dataset = self._dataset(volume)
        if not dataset:
            return "-"
        done = self.command("zfs", "get", "-H", "-p", "-o", "value", "guid", dataset, ending=True)
        if done.ok and done.out.strip().isdigit():
            return done.out.strip()
        if not done.ok and "dataset does not exist" in done.said:
            return None
        raise Broken(f"the host does not say what disk {volume} is: {done.said.strip()[-300:]}")

    # ---- Making ----

    def _free_number(self, passed):
        if self.wanted in passed:
            raise Broken(f"the number {self.wanted} is taken, or the storage has a disk of it")
        # With a number the host refuses one that a guest has.
        asked = ("--vmid", str(self.wanted)) if self.wanted is not None else ()
        number = int(re.sub(r"\D", "", self.must("pvesh", "get", "/cluster/nextid", *asked)))
        while number in passed:
            number += 1
        # A number that some disk still has would mix that disk up with ours.
        rows = self.must("pvesm", "list", self.storage, "--vmid", str(number)).splitlines()[1:]
        return number, not rows and not self.guests_at(number)

    def new(self, name, make):
        """Takes a free number for make(number, name). Somebody else can take it at the same moment: then the
        next one is tried. After a failure nothing is removed by it, since what is there can be somebody else's."""
        with self.lock:
            if len(self.made) >= MOST:
                raise Broken(f"{MOST} containers are there already")
            self.is_making = True
            try:
                return self._take(name, make)
            finally:
                self.is_making = False

    def _take(self, name, make):
        passed = set()
        for _ in range(TRIES):
            number, is_free = self._free_number(passed)
            passed.add(number)
            if not is_free:
                continue
            self.note("making", number, name)
            done = make(number, name)
            if done.ok:
                self.made[number] = name
                self.note("made", number, name)
                return Box(self, number, name)
            # Only what Proxmox says of a number that is taken, and of this very number.
            if re.search(rf"\b(CT|VM) {number} already exists\b", done.said) and self.name_of(number) != name:
                self.note("refused", number, name)
                say(f"somebody else took the number {number} meanwhile: the next one is tried")
                continue
            say(f"container {number} may be half made, or a disk of that number: look at it, it is left alone")
            if done.status is None:
                self.unsure[number] = f"making {name} was not done in time and may still go on: look at the container and the disk of this number"
            else:
                try:
                    if self.name_of(number) == name:
                        self.unsure[number] = f"{name} is there, but only half made: look at it"
                except Broken as error:
                    self.unsure[number] = f"making {name} failed, and what it left is not known: {error}"
            raise Broken(f"container {number}, {name}, was not made: {done.said.strip()[-600:]}")
        raise Broken(f"no free number for the container {name}")

    def create(self, role, template, disk=8):
        return self.create_named(f"{PREFIX}-{self.run_id}-{role}", template, disk)

    def create_named(self, name, template, disk=8):
        return self.new(name, lambda number, name: self.command(
            "pct", "create", str(number), template, "--hostname", name, "--unprivileged", "1", "--features", "nesting=1",
            "--cores", "2", "--memory", "2048", "--swap", "0", "--rootfs", f"{self.storage}:{disk}", "--onboot", "0",
            "--net0", f"name=eth0,bridge={self.bridge},ip=dhcp", timeout=900))

    def clone(self, base, role):
        def make(number, name):
            words = ["pct", "clone", str(base.number), str(number), "--hostname", name]
            done = self.command(*words, timeout=900)  # shares the disk of the base, where the storage can do that
            if not done.ok and re.search(r"linked clone|not (supported|possible)", done.said, re.I) and not self.guests_at(number):
                done = self.command(*words, "--full", "1", timeout=1800)
            return done
        return self.new(f"{PREFIX}-{self.run_id}-{role}", make)

    def from_notes(self):
        """The containers of an earlier run that are still there under their names."""
        for number, one in read_notes(self.notes).items():
            if one["state"] == "made" and one["name"].startswith(f"{PREFIX}-{self.run_id}-") and self.name_of(number) == one["name"]:
                self.made[number] = one["name"]
        return [Box(self, number, name) for number, name in self.made.items()]

    # ---- Destroying ----

    def end(self, keep=False):
        """Destroys what is left of this run, clones before what they were made from. Gives what stays, with the
        reason. One that cannot be destroyed does not keep the others."""
        self.is_ending = True
        left = []
        with self.lock:
            for number in sorted({*self.made, *self.disks}, key=lambda n: self.made.get(n, "").endswith("-base")):
                name = self.made.get(number)
                if keep and name:
                    say(f"kept: container {number}, {name}")
                    continue
                try:
                    self.destroy(number)
                except Exception as error:  # noqa: BLE001 - whatever it is, the next one has its turn
                    if number not in self.unsure:
                        left.append(f"{number} {name or self.disks[number][0]}: {error}")
        return left + [f"{number}: {why}" for number, why in self.unsure.items()]

    def destroy(self, number):
        """Raises when the container or its disk stays, or when that cannot be told."""
        if number in self.unsure:
            raise Broken(self.unsure[number])
        if number in self.made:
            name = self.made[number]
            settings = self.config(number)
            found = re.search(r"^hostname: (\S+)$", settings or "", re.M)
            if settings is None or not found or found.group(1) != name:
                del self.made[number]
                if number not in self.disks:
                    raise Broken(f"container {number} is not {name} any more, and somebody else took it away: its disk was not looked at")
            else:
                self._destroy_container(number, name, settings)
        self._free_disk(number)

    def _destroy_container(self, number, name, settings):
        found = re.search(r"^rootfs: ([^,\s]+)", settings, re.M)
        if not found:
            raise Broken("its settings name no disk")
        volume = found.group(1)
        guid = self.guid_of(volume)
        if guid is None:
            raise Broken(f"it has no disk {volume}")
        self.disks[number] = (volume, guid)
        self.note("disk", number, name, volume, guid)
        self.once(number, "pct", "stop", str(number))
        if "stopped" not in self.must("pct", "status", str(number), ending=True):
            raise Broken("it does not stop")
        if dataset := self._dataset(volume):
            self._let_go(number, volume, dataset, guid)
        if self.name_of(number) != name:
            raise Broken(f"container {number} is not {name} any more")
        done = self.once(number, "pct", "destroy", str(number))
        if not done.ok:
            raise Broken(f"pct destroy ended with {done.status}: {done.said.strip()[-600:]}")
        del self.made[number]

    def _let_go(self, number, volume, dataset, guid):
        """ZFS removes no disk that is mounted somewhere. The host's own mount is not the only one: every program with
        a view of its own of the files, such as a sandbox or another container that starts at this moment, has a copy.
        "pct destroy" tries for six seconds, then it removes the container, warns, ends well and leaves the disk. So
        the disk is unmounted while the container, and with it the number, is still ours, and nothing is destroyed
        before the last copy is gone."""
        end = time.monotonic() + self.patience
        while True:
            if self.guid_of(volume) != guid:
                raise Broken(f"{volume} is not its disk any more")
            done = self.once(number, "sh", "-c", f'[ "$(zfs get -H -p -o value guid {dataset})" = {guid} ] && zfs unmount {dataset}')
            is_unmounted = done.ok or "not currently mounted" in done.said
            holders = self.holders(dataset)
            if is_unmounted and not holders:
                return
            if time.monotonic() > end:
                why = "" if is_unmounted else f" ({done.said.strip()[-200:]})"
                raise Broken(f"its disk is still in use{why}, so it was not destroyed, by: {', '.join(holders[:8]) or 'nobody that is seen'}")
            time.sleep(self.pause)

    def holders(self, dataset):
        """The programs that have the disk mounted, as "PID NAME"."""
        out = self.must("sh", "-c", f"""for p in /proc/[0-9]*; do
            grep -qs -- ' - zfs {dataset} ' $p/mountinfo && echo "${{p#/proc/}} $(cat $p/comm 2>/dev/null)"; done; echo looked""", ending=True).splitlines()
        if not out or out[-1] != "looked":
            raise Broken("the host does not say who uses the disk")
        return out[:-1]

    def _free_disk(self, number):
        """After the container has gone: its number and the name of its disk can be somebody else's now."""
        volume, guid = self.disks[number]
        name = next((one["name"] for n, one in read_notes(self.notes).items() if n == number), "?")
        if guid == "-":
            rows = self.must("pvesm", "list", self.storage, "--vmid", str(number), ending=True)
            if volume in rows.split():
                raise Broken(f"a disk {volume} is there, and this storage does not tell whether it is ours: look at it")
        else:
            self._free_by_identity(number, volume, guid)
        del self.disks[number]
        self.note("gone", number, name)

    def _free_by_identity(self, number, volume, guid):
        dataset = self._dataset(volume)
        why = ""
        for _ in range(FREE_TRIES):
            if self.guid_of(volume) != guid:
                return  # ours is gone. One of that name now is another
            if guests := self.guests_at(number):
                raise Broken(f"its disk {volume} is left, and the number is a guest's now, {guests[0]}: look at it")
            # While ours is there under its name nobody can make another of that name, so what was just looked at is
            # what is freed.
            done = self.once(number, "sh", "-c", f'[ "$(zfs get -H -p -o value guid {dataset})" = {guid} ] && exec pvesm free {shlex.quote(volume)}')
            why = done.said.strip()[-200:]
            if not done.ok:
                time.sleep(self.pause)
        if self.guid_of(volume) == guid:
            raise Broken(f"its disk {volume} is left: {why}")


class Box:
    """One container of this run."""

    def __init__(self, host, number, name):
        self.host, self.number, self.name = host, number, name
        self.role = name.rsplit("-", 1)[-1]

    def _must(self, verb, *more, timeout=300):
        if not self.host.is_ours(self.number):
            raise Broken(f"container {self.number} is not {self.name}: it is left alone")
        done = self.host.command("pct", verb, str(self.number), *more, timeout=timeout)
        if not done.ok:
            raise Broken(f"pct {verb} {self.number}: {done.said.strip()[-600:]}")

    def root(self, script, stdin=None, timeout=120):
        """Runs a shell script as root in the container, and says how it ended. That it was not run at all, or not to
        its end, is an error, and so can never look like an answer. After the time is over it ends in there too."""
        whole = (f'[ "$(cat /proc/sys/kernel/hostname)" = {self.name} ] || {{ echo "this is not {self.name}" >&2; exit 97; }}\n'
                 f"timeout -k 5 {timeout} bash -c {shlex.quote(script)}\ns=$?\nprintf '\\n%s %s\\n' {RAN} $s >&2\nexit $s")
        stdin = stdin.encode() if isinstance(stdin, str) else stdin
        done = self.host.command("pct", "exec", str(self.number), "--", *GUEST_ENV, "bash", "-c", whole,
                                 stdin=stdin if stdin is not None else b"", timeout=timeout + 30)
        err, found, status = done.err.rpartition(f"\n{RAN} ")
        if done.status is None or not found or status.strip() != str(done.status):
            raise Broken(f"{self.role}: could not run {script.strip()[:120]!r}: {done.said.strip()[-600:]}")
        if done.status in (124, 137):
            raise Broken(f"{self.role}: not done within {timeout} s: {script.strip()[:120]!r}: {(done.out + err).strip()[-600:]}")
        return Done(done.status, done.out, err)

    def must(self, script, fine=(0,), **more):
        """What a script says that has to end well, or with a status that is an answer too."""
        done = self.root(script, **more)
        if done.status not in fine:
            raise Broken(f"{self.role}: {script.strip()[:120]} ended with {done.status}: {done.said.strip()[-800:]}")
        return done.out

    def as_user(self, user, script, stdin=None, timeout=120):
        """Runs a shell command as the user, without a login. Only for looking: what a user does goes through ssh."""
        script = f"echo {AS} >&2\n{script}"
        done = self.root(f"exec /opt/test/as {shlex.quote(user)} {shlex.quote(script)}", stdin=stdin, timeout=timeout)
        before, found, err = done.err.partition(f"{AS}\n")
        if not found:
            raise Broken(f"{self.role}: nothing can be run as {user}: {done.said.strip()[-300:]}")
        return Done(done.status, done.out, before + err)

    def there(self, *paths):
        """Which of these are there."""
        return self.must("for one in " + " ".join(map(shlex.quote, paths)) + '; do if [ -e "$one" ] || [ -L "$one" ]; then echo "$one"; fi; done').splitlines()

    def text_of(self, path):
        """What a file has, "" when there is none."""
        return self.must(f"if [ -e {shlex.quote(path)} ]; then cat {shlex.quote(path)}; fi")

    def put(self, path, text, mode="644"):
        self.must(f"mkdir -p {shlex.quote(path.rsplit('/', 1)[0] or '/')} && cat >{shlex.quote(path)} && chmod {mode} {shlex.quote(path)}", stdin=text)

    def start(self):
        self._must("start")
        self.wait_up()

    def wait_up(self):
        """Waits for systemd, the network and an address by DHCP."""
        why = ""
        for _ in range(90):
            try:
                if self.root("systemctl is-system-running").out.strip() in ("running", "degraded") and self.address():
                    return
            except Broken as error:  # nothing can be run in there yet
                if self.host.is_ending:
                    raise
                why = f": {error}"
            time.sleep(self.host.pause / 3)
        raise Broken(f"container {self.number} did not come up{why}")

    def reboot(self):
        self._must("reboot")
        self.wait_up()

    def lose_power(self):
        self._must("stop")
        self.start()

    def stop(self):
        self._must("stop")

    def make_template(self):
        self._must("template")

    def address(self):
        found = json.loads(self.must("ip -j -4 addr show dev eth0 scope global") or "[]")
        return next((one["local"] for link in found for one in link.get("addr_info", []) if "local" in one), None)

    def destroy(self):
        """Raises when it stays. The end of the run tries once more and reports it."""
        self.host.destroy(self.number)


def read_notes(path):
    """What the notes say last of each number: its name, "state" and its "disk", (volume, guid) or None."""
    found = {}
    with open(path, encoding="utf-8", errors="replace") as file:
        for words in map(str.split, file):
            if len(words) < 3 or not re.fullmatch(r"[1-9][0-9]{0,8}", words[1]):
                continue  # such as the last line of a run that was cut off
            what, number, name = words[0], int(words[1]), words[2]
            one = found.setdefault(number, {"disk": None})
            if what == "disk" and len(words) == 5:
                one["disk"] = (words[3], words[4])
            elif what in ("making", "made"):
                one["disk"] = None
            one.update(name=name, state="made" if what == "disk" else what)
    return found


def is_own_file(path):
    """A file of the caller, and no link: anybody can put one into /var/tmp."""
    found = os.lstat(path)
    return stat.S_ISREG(found.st_mode) and found.st_uid == os.getuid()


def leftovers(files):
    """What earlier runs have left, by their notes, and what was not looked at. It only looks. A thing is listed only
    under a name that nothing but the suite gives, since whoever reads the list may destroy it."""
    lines, passed = [], []
    for path in files:
        if not is_own_file(path):
            passed.append(f"{path}: not a file of yours")
            continue
        for number, one in sorted(read_notes(path).items()):
            if one["state"] in ("gone", "refused"):
                continue
            if not NAMES.fullmatch(one["name"]) or (one["disk"] and not VOLUMES.fullmatch(one["disk"][0])):
                passed.append(f"number {number} in {path}: it has no name of the suite")
                continue
            if line := _leftover(number, one, path):
                lines.append(line)
    return lines, passed


def _leftover(number, one, path):
    volume, guid = one["disk"] or ("", "")
    host = Host("", volume.partition(":")[0], "", path)  # the storage is the one that the disk was on
    try:
        if host.name_of(number) == one["name"]:
            return f"container {number} {one['name']} (notes: {path})"
        if volume and guid != "-":
            return f"disk {volume} of {one['name']} (notes: {path})" if host.guid_of(volume) == guid else ""
        return f"perhaps something of number {number}, {one['name']}: the notes do not tell more ({path})"
    except Broken as error:
        return f"perhaps {number} {one['name']}: {error} (notes: {path})"


def notes_of_runs():
    return sorted(glob.glob(f"/var/tmp/{PREFIX}-*/containers*") + glob.glob(f"/var/tmp/{PREFIX}-run.*"))


def say(text):
    print(text, file=sys.stderr if __name__ == "__main__" else sys.stdout, flush=True)


def main(words):
    """create NOTES STORAGE BRIDGE NAME TEMPLATE [NUMBER]   makes a container and prints its number
    destroy NOTES STORAGE NUMBER                   destroys it, by the notes, and its disk
    It ends with 4 when something may be left that nobody can tell of yet."""
    host = None
    # What is begun is brought to its end: run.sh has the signal too, and acts on it afterwards.
    for one in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(one, lambda *_: None)
    try:
        if words[0] == "create" and len(words) in (6, 7):
            _, notes, storage, bridge, name, template, *number = words
            host = Host("", storage, bridge, notes)
            host.wanted = int(number[0]) if number else None
            rows = host.must("pct", "list").splitlines()[1:]
            if any(row.split()[-1] == name for row in rows if row.strip()):
                raise Broken(f"a container named {name} exists already: remove it first")
            print(host.create_named(name, template).number)
        elif words[0] == "destroy" and len(words) == 4:
            _, notes, storage, number = words
            host, one = Host("", storage, "", notes), read_notes(notes).get(int(number))
            if not one or one["state"] != "made":
                raise Broken(f"the notes {notes} have no container {number}")
            host.made[int(number)] = one["name"]
            if one["disk"]:
                host.disks[int(number)] = one["disk"]
            host.destroy(int(number))
        else:
            raise Broken(main.__doc__)
    except (Broken, OSError) as error:
        print(error, file=sys.stderr)
        return LEFT if host and host.unsure else 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:] or [""]))
