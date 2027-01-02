#!/usr/bin/env python3
"""Installs SessionBay as a user does, in throwaway containers of a Proxmox host, and tries every way to connect.

    test/lxc/suite.py [--only PART,...] [--fetch] [--vscode] STORAGE TEMPLATE...
    test/lxc/suite.py --leftovers

A server and a laptop are real containers, with systemd, sshd, logouts and reboots. The user types into
a terminal over SSH from the laptop, and Chromium there opens the links. The checks say ok or FAIL, the
end lists what failed and what was skipped. The exit status is 0 when nothing failed, 1 when a check failed, 2 when it
was called wrongly, 3 when the suite could not run to its end, 4 when a container or a disk of it is left, whatever else
happened, and 128 and the signal's number when it was stopped.

What it needs:
  - a Proxmox host and a user with sudo there without a password, and what "make release" needs: Go, Node, git
  - STORAGE for the disks: about 6 GB, of up to 4 containers with 2 cores and 2 GB each
  - TEMPLATE as "pveam list" names it. The first is a Debian with Chromium in its packages, and all of it
    runs there. Each other one, such as the newest Ubuntu LTS, gets the core of it (part G).
    --fetch downloads one that is missing, from Proxmox's own list.
  - the bridge BRIDGE (vmbr0) with DHCP that gives a container the same address again after a reboot, and
    the internet. The modules nf_tables and dummy must be loaded already: the suite changes nothing on the host.

What it leaves alone: every container is named sessionbay-lxc-RUN-ROLE, and no other is ever touched. In the
containers a firewall opens SessionBay's port only to the laptop. All are destroyed at the end, also after a failure or
Ctrl-C; KEEP=1 keeps them. The logs stay in the folder that is named at the start, or in LOGS. They have the addresses
of the containers, which what is printed leaves out.

After a SIGKILL or a power cut nothing was destroyed. --leftovers lists what your runs with logs in /var/tmp have made
and what is still there, also of a run that goes on now, by their notes (the files "containers" beside the logs). It
changes nothing, and says which notes it passed over: a container that run.sh made alone has another name. For a
container of a run that has ended, look that "pct config NUMBER" still has the name, then "pct stop NUMBER" and
"pct destroy NUMBER". For a disk, look that "zfs get guid" gives what the notes have, then "pvesm free VOLUME".

The parts, with --only by name or as PART/CASE for one case, such as --only A,B/reboot:
  run.sh  install, update, reboot and power loss with sessions: run.sh, which also runs alone
  A       every answer to the installer       B  directly at an address of the server
  C       the lasting SSH tunnel              D  a second server
  E       the last logout, with linger and without it
  F       the upgrade of the published release, going back, and the uninstall
  G       the core on the other templates

It takes about half an hour. It does not cover macOS, real agents, HTTPS and phones.
"""
import argparse
import concurrent.futures
import importlib
import os
import secrets
import signal
import subprocess
import sys
import threading
import time
import traceback

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

from lab import release  # noqa: E402
from lab.people import Laptop, Server  # noqa: E402
from lab.proxmox import LEFT, PREFIX, Broken, Host, leftovers, notes_of_runs  # noqa: E402
from lab.report import Part, Report  # noqa: E402

PARTS = {"A": "installer", "B": "direct", "C": "tunnel", "D": "second", "E": "logout", "F": "upgrade", "G": "core"}
# Those of one row run side by side. Each part takes so many servers, and there are two.
ROWS = [["A", "B"], ["C"], ["D"], ["E", "F"]]
BOTH = {"C", "D"}
FAILED, CRASHED = 1, 3  # exit statuses, beside LEFT


class World:
    """What a part works with."""

    def __init__(self, laptop, servers, releases):
        self.laptop, self.servers, self.releases = laptop, servers, releases

    @property
    def server(self):
        return self.servers[0]


class Suite:
    def __init__(self, options, folder, run_id):
        self.options, self.folder = options, folder
        self.host = Host(run_id, options.storage, os.environ.get("BRIDGE", "vmbr0"), f"{folder}/containers")
        self.report = Report(folder)
        self.report.is_ending = lambda: self.host.is_ending
        self.source = os.path.dirname(os.path.dirname(HERE))
        self.only = {}
        for one in filter(None, (options.only or "").split(",")):
            part, _, case = one.partition("/")
            self.only.setdefault(part, set()).update({case} if case else set())
        self.releases = self.laptop = self.base = None
        self.lifecycle_left = False

    def wants(self, part):
        return not self.only or part in self.only

    def fits(self):
        """Everything that the suite needs of the host, looked at before anything is made."""
        if self.host.command("true").status != 0:
            raise Broken("sudo asks for a password here")
        modules = {line.split()[0] for line in open("/proc/modules", encoding="ascii")}
        if missing := {"nf_tables", "dummy"} - modules:
            raise Broken(f"the host has not loaded {', '.join(sorted(missing))}, and the suite loads nothing")
        for template in self.options.templates:
            store, _, name = template.partition(":vztmpl/")
            if self.host.must("pveam", "list", store).find(template) < 0:
                if not self.options.fetch:
                    raise Broken(f"there is no template {template}: --fetch downloads it")
                self.host.must("pveam", "download", store, name, timeout=1800)
        unknown = set(self.only) - {"run.sh", *PARTS}
        if unknown:
            raise Broken(f"no part is named {', '.join(sorted(unknown))}")

    def bring_files(self, box):
        """The test's own files, those of now also in a container that is used again."""
        files = subprocess.run(["tar", "cf", "-", "-C", HERE, "agent.py", "-C", f"{HERE}/guest", ".", "-C", f"{self.source}/internal/hooks/testdata", "fake-codex.py"],
                               stdout=subprocess.PIPE, check=True).stdout
        box.must("mkdir -p /opt/test && tar xf - -C /opt/test --no-same-owner && chmod -R a+rX /opt/test && chmod 755 /opt/test/as", stdin=files)

    def furnish(self, box, role):
        """Puts files, releases and programs into a new container."""
        box.start()
        self.bring_files(box)
        files = subprocess.run(["tar", "cf", "-", "-C", self.folder, "releases", "published"], stdout=subprocess.PIPE, check=True).stdout
        box.must("tar xf - -C /opt/test --no-same-owner && chmod -R a+rX /opt/test", stdin=files)
        done = box.root(f"bash /opt/test/prepare.sh {role}", timeout=1500)
        with open(f"{self.folder}/prepare-{box.role}.log", "w", encoding="utf-8") as file:
            file.write(done.said)
        if not done.ok:
            raise Broken(f"the container {box.role} could not be prepared: {done.said.strip()[-900:]}")

    def make_base(self):
        """One container with all the programs, which the laptop and the servers are cloned from."""
        base = self.host.create("base", self.options.templates[0])
        self.furnish(base, "laptop")
        base.must(": >/etc/machine-id; rm -f /var/lib/dbus/machine-id /var/lib/dhcp/*.leases")
        base.stop()
        base.make_template()
        self.base = base

    def pick_up(self):
        """The containers that an earlier run with KEEP=1 left: the base and the laptop are used again."""
        for box in self.host.from_notes():
            if box.role == "base":
                self.base = box
            elif box.role == "laptop":
                self.laptop = box
                self.bring_files(box)
            else:
                self.give_back(box)
        if not self.base or not self.laptop:
            raise Broken("that run has left no base and laptop")

    def give_back(self, box):
        """One that stays now is tried once more at the end, and reported then."""
        try:
            box.destroy()
        except Broken as error:
            if self.host.is_ending:
                raise
            print(f"container {box.number} could not be destroyed yet: {error}", flush=True)

    def clone(self, role):
        box = self.host.clone(self.base, role)
        box.start()
        self.bring_files(box)
        box.must("rm -f /etc/ssh/ssh_host_*; ssh-keygen -A && systemctl restart ssh")  # it is a machine of its own
        self.open_to_laptop(box)
        return box

    def open_to_laptop(self, box):
        """The server's port, for the laptop alone. Until now it is closed to all."""
        if self.laptop:
            box.put("/etc/nftables.d/laptop.nft", f"ip saddr {self.laptop.address()} accept\n")
            box.must("systemctl reload nftables")

    def part(self, name, module, laptop, servers, title=None):
        part = Part(self.report, title or name)
        part.only = self.only.get(name) or None
        laptop.log = part.log
        part.on_failure = lambda: "\n".join([server.more() for server in servers] + [laptop.more()])
        try:
            laptop.new_user()
            importlib.import_module(f"parts.{module}").run(part, World(laptop, servers, self.releases))
        except Broken as error:
            if not self.host.is_ending:
                part.check(False, "the part ran to its end", error)

    def on_two_servers(self):
        """The parts on the first template."""
        chosen = [[name for name in row if self.wants(name)] for row in ROWS]
        for row in filter(None, chosen):
            roles = ["one", "two"] if len(row) > 1 or row[0] in BOTH else ["one"]
            boxes = [self.clone(role) for role in roles]
            with concurrent.futures.ThreadPoolExecutor(2) as lanes:
                running = []
                for at, name in enumerate(row):
                    mine = [Server(box) for box in (boxes if name in BOTH else boxes[at:at + 1])]
                    running.append(lanes.submit(self.part, name, PARTS[name], Laptop(self.laptop, f"user{at + 1}"), mine))
                for one in running:
                    one.result()
            for box in boxes:
                self.give_back(box)

    def on_other_templates(self):
        others = self.options.templates[1:]
        if not others and "G" in self.only:
            raise Broken("part G needs a second template")
        if not others:
            Part(self.report, "G").skip("the core on another system", "only one template was given")
        for at, template in enumerate(others):
            box = self.host.create(f"other{at + 1}", template)
            title = "G-" + template.partition(":vztmpl/")[2].split("-standard")[0]
            try:
                self.furnish(box, "server")
                self.open_to_laptop(box)
                self.part("G", PARTS["G"], Laptop(self.laptop, "user1"), [Server(box)], title)
            except Broken as error:
                Part(self.report, title).check(False, "the part ran to its end", error)
            self.give_back(box)

    def lifecycle(self):
        """run.sh as it is, with a name of this run. It makes and destroys one container by itself."""
        part = Part(self.report, "run.sh")
        old, new = f"{self.folder}/published/{release.ARCHIVE.format(release.PUBLISHED)}", f"{self.folder}/releases/{release.THIS}/{release.ARCHIVE.format(release.THIS)}"
        env = {**os.environ, "NAME": f"{PREFIX}-{self.host.run_id}-lifecycle", "KEEP": "", "NOTES": f"{self.folder}/containers-lifecycle"}
        if not self.options.vscode:
            env["WITHOUT_VSCODE"] = "1"
            part.skip("VS Code in the page", "its license has to be accepted: --vscode does that")
        with open(part.path, "w", encoding="utf-8") as log:
            child = subprocess.Popen([f"{HERE}/run.sh", self.options.storage, self.options.templates[0], old, new], stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                     text=True, env=env, start_new_session=True)
            is_told = False
            step = ""
            stop = threading.Event()

            def watch():
                nonlocal is_told
                while not stop.wait(1):
                    if self.host.is_ending and not is_told:
                        is_told = True
                        child.terminate()  # its trap destroys the container

            threading.Thread(target=watch, daemon=True).start()
            for line in child.stdout:
                log.write(line)
                log.flush()
                if line.startswith("== "):
                    step = line[3:].strip()
                elif line.startswith("ok    "):
                    self.report.add("ok", "run.sh", f"{step}: {line[6:].strip()}")
                elif line.startswith("FAIL  "):
                    self.report.add("FAIL", "run.sh", f"{step}: {line[6:].strip()}", f"see {part.path}")
            status = child.wait()
            stop.set()
        if not self.host.is_ending:
            part.check(status == 0, "run.sh ran to its end", f"status {status}: see {part.path}")
        self.lifecycle_left = status == LEFT

    def run(self):
        self.fits()
        began = time.monotonic()
        print("== the releases are built", flush=True)
        self.releases = f"{self.folder}/releases" if self.options.again else release.build(self.source, self.folder, f"{self.folder}/build.log")
        if not os.path.exists(f"{self.folder}/published"):
            release.published(self.source, self.folder, f"{self.folder}/build.log")
        with concurrent.futures.ThreadPoolExecutor(1) as beside:
            first = beside.submit(self.lifecycle) if self.wants("run.sh") else None
            try:
                if self.options.again:
                    self.pick_up()
                elif any(self.wants(name) for name in PARTS):
                    print("== the containers are made", flush=True)
                    self.make_base()
                    self.laptop = self.clone("laptop")
            finally:
                if first:
                    first.result()  # its container has gone before the others are made
        if self.laptop:
            self.on_two_servers()
            if self.wants("G"):
                self.on_other_templates()
        print(f"\n{(time.monotonic() - began) / 60:.0f} minutes", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--only", metavar="PART,...")
    parser.add_argument("--fetch", action="store_true")
    parser.add_argument("--vscode", action="store_true", help="accept the license of VS Code's server, https://aka.ms/vscode-server-license, and test it too")
    parser.add_argument("--again", metavar="LOGS", help="go on with the releases, the base and the laptop of a run that KEEP=1 left")
    parser.add_argument("--leftovers", action="store_true", help="list what earlier runs have left, and change nothing")
    parser.add_argument("storage", metavar="STORAGE", nargs="?")
    parser.add_argument("templates", metavar="TEMPLATE", nargs="*")
    options = parser.parse_args()
    if options.leftovers:
        lines, passed = leftovers(notes_of_runs())
        print("\n".join(lines) or "nothing that is noted is left")
        if passed:
            print("not looked at:", *passed, sep="\n  ")
        return LEFT if lines else 0
    if not options.templates:
        parser.error("STORAGE and a TEMPLATE are needed")

    run_id = secrets.token_hex(3)
    folder = os.environ.get("LOGS") or f"/var/tmp/{PREFIX}-{run_id}"
    if options.again:
        folder = options.again
        with open(f"{folder}/containers", encoding="utf-8") as file:
            run_id = file.readline().split()[2].split("-")[2]
    else:
        os.makedirs(folder, mode=0o700)
    print(f"run {run_id}, logs in {folder}", flush=True)
    suite = Suite(options, folder, run_id)

    def stop(number, _):
        nonlocal stopped
        stopped = 128 + number
        suite.host.is_ending = True
        if not suite.host.is_making:  # else the next command of the suite ends it
            raise SystemExit(stopped)

    stopped = 0
    for one in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(one, stop)
    status = CRASHED
    try:
        suite.run()
        status = FAILED if suite.report.end() else 0
    except Broken as error:
        suite.report.end()
        print(f"\nThe suite did not run to its end: {error}", file=sys.stderr, flush=True)
    except SystemExit:
        suite.report.end()
        print("\nThe suite was stopped", file=sys.stderr, flush=True)
    except Exception:  # noqa: BLE001 - it must not look like a check that failed
        suite.report.end()
        traceback.print_exc()
    finally:
        for one in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
            signal.signal(one, signal.SIG_IGN)
        keep = bool(os.environ.get("KEEP"))
        left = suite.host.end(keep=keep)
        if not keep:
            release.clear(folder)
    return at_the_end(left, suite.lifecycle_left, stopped, status)


def at_the_end(left, lifecycle_left, stopped, status):
    """The exit status. What is left counts most: somebody has to look at it."""
    if left:
        print("not destroyed:", *left, sep="\n  ", file=sys.stderr, flush=True)
    if lifecycle_left:
        print("run.sh has left its container or the disk: see run.sh.log", file=sys.stderr, flush=True)
    return LEFT if left or lifecycle_left else stopped or status


if __name__ == "__main__":
    sys.exit(main())
