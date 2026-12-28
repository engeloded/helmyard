#!/usr/bin/env python3
"""How the suite takes numbers for its containers, with a stand-in for the host. It needs no Proxmox."""
import contextlib
import io
import os
import re
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from lab.proxmox import Broken, Done, Host  # noqa: E402

TAKEN = "unable to create CT {0} - CT {0} already exists on node 'here'"


class Stand(Host):
    """A host whose next number is 500. "others" get theirs just before this run's create or clone."""

    def __init__(self, notes, others=(), disks=(), failure=TAKEN, half=False):
        super().__init__("abc123", "store", "vmbr0", notes)
        self.others, self.disks, self.failure, self.half = set(others), set(disks), failure, half
        self.names, self.calls = {}, []
        self.busy, self.pause = 0, 0  # how often a disk cannot be removed

    def command(self, *words, **_):
        self.calls.append(" ".join(words))
        if words[:2] == ("pvesh", "get"):
            return Done(0, "500\n")
        if words[:2] == ("pvesm", "list"):
            return Done(0, "Volid\n" + (f"store:disk-{words[-1]}  subvol\n" if int(words[-1]) in self.disks else ""))
        if words[:2] == ("pvesm", "free"):
            self.busy -= 1
            if self.busy >= 0:
                return Done(1, "", "dataset is busy")
            self.disks.discard(int(words[2].rpartition("-")[2]))
        if words[:2] == ("pct", "config"):
            name = self.names.get(int(words[2]))
            return Done(0, f"arch: amd64\nhostname: {name}\nrootfs: store:disk-{words[2]},size=8G\n") if name else Done(2, "", "does not exist")
        if words[:2] in (("pct", "create"), ("pct", "clone")):
            number = int(words[2] if words[1] == "create" else words[3])
            if number in self.others:
                self.names[number] = "helmyard-e2e" if self.failure == TAKEN else self.names.get(number)
                if self.half:
                    self.names[number] = words[words.index("--hostname") + 1]
                return Done(255, "", self.failure.format(number))
            self.names[number] = words[words.index("--hostname") + 1]
            self.disks.add(number)
            return Done(0, "")
        if words[:2] == ("pct", "destroy"):
            self.names.pop(int(words[2]))
            if self.busy:
                return Done(0, "", "WARN: failed to delete mountpoint volume: dataset is busy")
            self.disks.discard(int(words[2]))
        return Done(0, "")

    def changes(self):
        return [call for call in self.calls if re.match(r"pct (stop|destroy|set|start)|pvesm (free|remove)|zfs", call)]


@contextlib.contextmanager
def quiet():
    with contextlib.redirect_stdout(io.StringIO()):
        yield


class Numbers(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.notes = f"{folder.name}/containers"
        silence = quiet()
        silence.__enter__()
        self.addCleanup(silence.__exit__, None, None, None)

    def test_a_free_number_is_taken_and_given_back(self):
        host = Stand(self.notes)
        box = host.create("one", "a-template")
        self.assertEqual((box.number, host.names[500]), (500, "helmyard-lxc-abc123-one"))
        self.assertEqual(host.end(), [])
        self.assertEqual(host.names, {})

    def test_a_number_that_somebody_takes_meanwhile_is_left_to_them(self):
        for make in (lambda host: host.create("one", "a-template"), lambda host: host.clone(host.create("base", "a-template"), "one")):
            host = Stand(self.notes, others={500, 501})
            box = make(host)
            self.assertGreaterEqual(box.number, 502)
            self.assertNotIn(500, host.made)
            self.assertEqual(host.changes(), [])
            self.assertEqual(host.end(), [])
            self.assertEqual({500: host.names.get(500), 501: host.names.get(501)}, {500: "helmyard-e2e", 501: "helmyard-e2e"})

    def test_a_number_with_a_disk_is_passed(self):
        self.assertEqual(Stand(self.notes, disks={500}).create("one", "a-template").number, 501)

    def test_a_disk_that_the_host_is_busy_with_is_removed_later(self):
        host = Stand(self.notes)
        host.create("one", "a-template")
        host.busy = 3
        self.assertEqual((host.end(), host.disks), ([], set()))

    def test_a_disk_that_stays_is_told_and_one_of_somebody_else_is_left(self):
        host = Stand(self.notes)
        host.create("one", "a-template")
        host.busy = 1000
        self.assertEqual((host.end(), host.disks), (["store:disk-500 of helmyard-lxc-abc123-one"], {500}))
        host = Stand(self.notes)
        box = host.create("one", "a-template")
        host.busy, real = 1000, host.command

        def command(*words, **more):
            done = real(*words, **more)
            if words[:2] == ("pct", "destroy"):
                host.names[500] = "somebody-elses"
            return done

        host.command = command
        self.assertFalse(box.destroy())
        self.assertFalse([call for call in host.calls if call.startswith("pvesm free")])

    def test_it_gives_up_after_some_numbers(self):
        host = Stand(self.notes, others=range(500, 600))
        with self.assertRaises(Broken):
            host.create("one", "a-template")
        self.assertEqual((host.made, host.changes()), ({}, []))

    def test_after_a_failure_nothing_is_removed(self):
        for half in (False, True):
            host = Stand(self.notes, others={500}, failure="the storage is full", half=half)
            with self.assertRaises(Broken):
                host.create("one", "a-template")
            self.assertEqual(host.end(), [])
            self.assertEqual((host.made, host.changes()), ({}, []))

    def test_a_signal_while_a_container_is_made_does_not_lose_it(self):
        host = Stand(self.notes)
        real, seen = host.command, []

        def command(*words, **more):
            if words[:2] == ("pct", "create"):
                seen.append(host.is_making)
                host.is_ending = True  # as the handler of the suite does it
            return real(*words, **more)

        host.command = command
        self.assertEqual(host.create("one", "a-template").number, 500)
        self.assertEqual((seen, host.is_making, host.made), ([True], False, {500: "helmyard-lxc-abc123-one"}))
        self.assertEqual(host.end(), [])
        self.assertEqual(host.names, {})

    def test_a_number_that_has_another_name_by_now_is_left_alone(self):
        host = Stand(self.notes)
        box = host.create("one", "a-template")
        host.names[500] = "somebody-elses"
        with self.assertRaises(Broken):
            box.stop()
        box.root("touch /here")
        self.assertRegex(host.calls[-1], r'^pct exec 500 .*\n?.*hostname\)" = helmyard-lxc-abc123-one \] \|\| \{.*exit 97; \}\ntouch /here$')
        host.end()
        self.assertEqual((host.names, host.changes()), ({500: "somebody-elses"}, []))


if __name__ == "__main__":
    unittest.main()
