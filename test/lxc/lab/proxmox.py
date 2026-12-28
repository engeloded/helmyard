"""Throwaway containers on this Proxmox host, and nothing else on it.

Every container is named helmyard-lxc-RUN-ROLE. One is stopped or destroyed only while its number is one
that this run took and still has that name, since a number can go to somebody else.
"""
import json
import re
import shlex
import subprocess
import threading
import time

PREFIX = "helmyard-lxc"
TRIES = 8  # numbers, for one container
TAKEN = re.compile(r"already (exists|used|in use)|exists already|config file already|can't lock file|got lock timeout|is locked", re.I)
FREE_TRIES = 30  # to remove a disk that the host is busy with, a few seconds apart
MOST = 4  # containers at once, the stopped one that the others are cloned from included
GUEST_ENV = ["env", "-i", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "LANG=C.UTF-8"]


class Broken(Exception):
    """Something that the checks need does not work, so that they cannot be made."""


class Done:
    """How a command ended."""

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
        self.left = []  # (box, disk): removed as a container, but its disk stayed
        self.is_ending = False
        self.pause = 3  # seconds between two tries
        self.is_making = False  # a signal waits meanwhile: a container that is half made has no owner yet
        self.lock = threading.RLock()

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

    def name_of(self, number, ending=False):
        found = re.search(r"^hostname: (\S+)$", self.command("pct", "config", str(number), ending=ending).out, re.M)
        return found.group(1) if found else None

    def is_ours(self, number, ending=False):
        name = self.made.get(number)
        return name is not None and self.name_of(number, ending) == name

    def _free_number(self, passed):
        number = int(re.sub(r"\D", "", self.must("pvesh", "get", "/cluster/nextid")))
        while number in passed:
            number += 1
        if self.command("sh", "-c", f"ls /etc/pve/nodes/*/lxc/{number}.conf /etc/pve/nodes/*/qemu-server/{number}.conf").out.strip():
            return number, False
        # A number that some disk still has would mix that disk up with ours.
        rows = self.must("pvesm", "list", self.storage, "--vmid", str(number)).splitlines()[1:]
        return number, not rows

    def _new(self, role, make):
        """Takes a free number for make(number, name). Somebody else can take it at the same moment: then the
        next one is tried. A number is this run's only once make has succeeded. After a failure nothing is removed
        by it, since what is there can be somebody else's."""
        name = f"{PREFIX}-{self.run_id}-{role}"
        with self.lock:
            if len(self.made) >= MOST:
                raise Broken(f"{MOST} containers are there already")
            self.is_making = True
            try:
                return self._take(name, role, make)
            finally:
                self.is_making = False

    def _take(self, name, role, make):
        passed = set()
        for _ in range(TRIES):
            number, is_free = self._free_number(passed)
            passed.add(number)
            if not is_free:
                continue
            done = make(number, name)
            if done.ok:
                self.made[number] = name
                with open(self.notes, "a", encoding="utf-8") as file:
                    file.write(f"{number} {name}\n")
                return Box(self, number, name)
            there = self.name_of(number, ending=True)
            if there == name or done.status is None:
                print(f"container {number} may be half made, or a disk of that number: look at it, the suite leaves it alone", flush=True)
                raise Broken(f"container {number}, {name}, was not made whole: {done.said.strip()[-600:]}")
            if there is None and not TAKEN.search(done.said):
                print(f"a disk of number {number} may be left: look at it, the suite leaves it alone", flush=True)
                raise Broken(f"no container could be made: {done.said.strip()[-600:]}")
            print(f"somebody else took the number {number} meanwhile: the next one is tried", flush=True)
        raise Broken(f"no free number for the container {role}")

    def create(self, role, template, disk=8):
        return self._new(role, lambda number, name: self.command(
            "pct", "create", str(number), template, "--hostname", name, "--unprivileged", "1", "--features", "nesting=1",
            "--cores", "2", "--memory", "2048", "--swap", "0", "--rootfs", f"{self.storage}:{disk}", "--onboot", "0",
            "--net0", f"name=eth0,bridge={self.bridge},ip=dhcp", timeout=900))

    def clone(self, base, role):
        def make(number, name):
            words = ["pct", "clone", str(base.number), str(number), "--hostname", name]
            done = self.command(*words, timeout=900)  # shares the disk of the base, where the storage can do that
            if not done.ok and re.search(r"linked clone|not (supported|possible)", done.said, re.I):
                done = self.command(*words, "--full", "1", timeout=1800)
            return done
        return self._new(role, make)

    def from_notes(self):
        """The containers of an earlier run with this number that are still there under their names."""
        with open(self.notes, encoding="utf-8") as file:
            self.made = {int(number): name for number, name in map(str.split, file) if name.startswith(f"{PREFIX}-{self.run_id}-")}
        self.made = {number: name for number, name in self.made.items() if self.is_ours(number)}
        return [Box(self, number, name) for number, name in self.made.items()]

    def end(self, keep=False):
        """Destroys what is left of this run, clones before what they were made from."""
        self.is_ending = True
        left = []
        with self.lock:
            for number in sorted(self.made, key=lambda n: self.made[n].endswith("-base")):
                name = self.made[number]
                if keep:
                    print(f"kept: container {number}, {name}", flush=True)
                elif not Box(self, number, name).destroy(ending=True) and number in self.made:
                    left.append(f"{number} {name}")
            left += [f"{disk} of {box.name}" for box, disk in self.left if not box.free(disk, ending=True)]
        return left


class Box:
    """One container of this run."""

    def __init__(self, host, number, name):
        self.host, self.number, self.name = host, number, name
        self.role = name.rsplit("-", 1)[1]

    def _pct(self, verb, *more, ending=False, timeout=300):
        if not self.host.is_ours(self.number, ending):
            raise Broken(f"container {self.number} is not {self.name}: it is left alone")
        return self.host.command("pct", verb, str(self.number), *more, ending=ending, timeout=timeout)

    def _must(self, verb, *more, **options):
        done = self._pct(verb, *more, **options)
        if not done.ok:
            raise Broken(f"pct {verb} {self.number}: {done.said.strip()[-600:]}")

    def root(self, script, stdin=None, timeout=120, ending=False):
        """Runs a shell script as root in the container, if the one of this number still is ours."""
        script = f'[ "$(cat /proc/sys/kernel/hostname)" = {self.name} ] || {{ echo "this is not {self.name}" >&2; exit 97; }}\n{script}'
        stdin = stdin.encode() if isinstance(stdin, str) else stdin
        return self.host.command("pct", "exec", str(self.number), "--", *GUEST_ENV, "bash", "-c", script,
                                 stdin=stdin if stdin is not None else b"", timeout=timeout, ending=ending)

    def must(self, script, **more):
        done = self.root(script, **more)
        if not done.ok:
            raise Broken(f"{self.role}: {script.strip()[:120]} ended with {done.status}: {done.said.strip()[-800:]}")
        return done.out

    def as_user(self, user, script, stdin=None, timeout=120):
        """Runs a shell command as the user, without a login. Only for looking: what a user does goes through ssh."""
        return self.root(f"exec /opt/test/as {shlex.quote(user)} {shlex.quote(script)}", stdin=stdin, timeout=timeout)

    def put(self, path, text, mode="644"):
        self.must(f"mkdir -p {shlex.quote(path.rsplit('/', 1)[0] or '/')} && cat >{shlex.quote(path)} && chmod {mode} {shlex.quote(path)}", stdin=text)

    def start(self):
        self._must("start")
        self.wait_up()

    def wait_up(self):
        """Waits for systemd, the network and an address by DHCP."""
        for _ in range(90):
            if self.root("systemctl is-system-running").out.strip() in ("running", "degraded") and self.address():
                return
            time.sleep(1)
        raise Broken(f"container {self.number} did not come up")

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
        found = json.loads(self.root("ip -j -4 addr show dev eth0 scope global").out or "[]")
        return next((one["local"] for link in found for one in link.get("addr_info", []) if one.get("dynamic") or one.get("local")), None)

    def destroy(self, ending=False):
        if not self.host.is_ours(self.number, ending):
            # Never made, gone, or somebody else's by now.
            self.host.made.pop(self.number, None)
            return True
        disk = re.search(r"^rootfs: ([^,\s]+)", self._pct("config", ending=ending).out, re.M)
        self._pct("stop", ending=ending)
        done = self._pct("destroy", ending=ending)
        if not done.ok:
            print(f"container {self.number} could not be destroyed: {done.said.strip()}", flush=True)
            return False
        self.host.made.pop(self.number, None)
        if disk and not self.free(disk.group(1), ending):
            self.host.left.append((self, disk.group(1)))
            return False
        return True

    def free(self, disk, ending):
        """The host can be busy with a disk for a moment. Then pct destroys the container, only warns and leaves the disk."""
        for _ in range(FREE_TRIES):
            rows = self.host.command("pvesm", "list", self.host.storage, "--vmid", str(self.number), ending=ending)
            if rows.ok and disk not in rows.out.split():
                return True
            if self.host.name_of(self.number, ending):
                break  # somebody has the number by now, and the disk's name can be theirs
            if not self.host.command("pvesm", "free", disk, ending=ending).ok:
                time.sleep(self.host.pause)
        print(f"the disk {disk} of {self.name} is left: look at it", flush=True)
        return False
