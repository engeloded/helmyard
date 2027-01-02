#!/usr/bin/env python3
"""How the suite and run.sh make and destroy containers, with a stand-in for the host. It needs no Proxmox."""
import contextlib
import io
import json
import os
import pathlib
import signal
import socket
import subprocess
import sys
import tempfile
import time
import unittest
import unittest.mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import standin  # noqa: E402
from lab import proxmox  # noqa: E402
from lab.proxmox import Box, Broken, Done, Host  # noqa: E402

NAME = "sessionbay-lxc-abc123-one"
FREES = "pvesm free"


class Stand(Host):
    def __init__(self, notes, **state):
        super().__init__("abc123", "store", "vmbr0", notes)
        self.state, self.pause, self.patience = standin.empty(**state), 0, 0.05

    def command(self, *words, ending=False, **_):
        if self.is_ending and not ending:
            raise Broken("the suite was stopped")
        return Done(*standin.run(self.state, words))

    def calls(self, *parts):
        return [call for call in self.state["calls"] if any(part in call for part in parts)]

    def changes(self):
        return self.calls("pct stop", "pct destroy", "zfs unmount", FREES)


class WithNotes(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder, self.notes = folder.name, f"{folder.name}/containers"
        self.said = io.StringIO()
        silence = contextlib.redirect_stdout(self.said)
        silence.__enter__()
        self.addCleanup(silence.__exit__, None, None, None)

    def noted(self):
        with open(self.notes, encoding="utf-8") as file:
            return file.read().splitlines()


class Numbers(WithNotes):
    def test_a_free_number_is_taken_and_given_back(self):
        host = Stand(self.notes)
        box = host.create("one", "a-template")
        self.assertEqual((box.number, host.state["lxc"]), (500, {"500": NAME}))
        self.assertEqual((host.end(), host.state["lxc"], host.state["zfs"]), ([], {}, {}))
        self.assertEqual(self.noted(), [f"making 500 {NAME}", f"made 500 {NAME}", f"disk 500 {NAME} store:subvol-500-disk-0 1001", f"gone 500 {NAME}"])

    def test_a_number_that_somebody_takes_meanwhile_is_left_to_them(self):
        for others in (["container", "machine"], ["machine", "container"]):
            for is_clone in (False, True):
                host = Stand(self.notes)
                base = host.create("base", "a-template") if is_clone else None
                host.state["taken"] = list(others)
                box = host.clone(base, "one") if is_clone else host.create("one", "a-template")
                first = 501 if is_clone else 500
                self.assertEqual((box.number, set(host.made) & {first, first + 1}, host.changes()), (first + 2, set(), []))
                theirs = {name: guid for name, guid in host.state["zfs"].items() if name in (standin.disk(first), standin.disk(first + 1))}
                self.assertEqual(host.end(), [])
                self.assertEqual(host.state["zfs"], theirs)
                self.assertEqual(len(theirs), 2)

    def test_only_the_words_of_proxmox_for_this_number_mean_that_it_is_taken(self):
        for said in ("Creating filesystem with 2097152 4k blocks and 524288 inodes: no space left", "can't lock file '/run/lock/x' - got timeout",
                     "CT 777 already exists on node 'here'", "mount point already exists", "the storage is full"):
            host = Stand(self.notes, says={"pct create": [255, "", said]})
            with self.assertRaises(Broken):
                host.create("one", "a-template")
            self.assertEqual((len(host.calls("pct create")), host.made, host.end(), host.changes()), (1, {}, [], []), said)
        self.assertIn("container 500 may be half made", self.said.getvalue())

    def test_it_gives_up_after_some_numbers(self):
        host = Stand(self.notes, taken=["machine"] * 100)
        with self.assertRaises(Broken):
            host.create("one", "a-template")
        self.assertEqual((host.made, host.changes(), len(host.calls("pct create"))), ({}, [], proxmox.TRIES))

    def test_a_number_that_was_asked_for_is_taken_or_none_is(self):
        host = Stand(self.notes)
        host.wanted = 720
        self.assertEqual(host.create_named("sessionbay-test", "template").number, 720)
        for wanted in (720, 0):
            host.wanted = wanted
            with self.assertRaises(Broken):
                host.create_named("sessionbay-test-2", "template")
        self.assertEqual(len(host.calls("pct create")), 1)

    def test_a_number_that_has_a_disk_is_passed(self):
        self.assertEqual(Stand(self.notes, zfs={"subvol-500-disk-0": "7"}).create("one", "a-template").number, 501)

    def test_a_signal_while_a_container_is_made_does_not_lose_it(self):
        host = Stand(self.notes)
        real, seen = host.command, []

        def command(*words, **more):
            if words[:2] == ("pct", "create"):
                seen.append(host.is_making)
                host.is_ending = True  # as the handler of the suite does it
                more["ending"] = True
            return real(*words, **more)

        host.command = command
        self.assertEqual(host.create("one", "a-template").number, 500)
        self.assertEqual((seen, host.is_making, host.made), ([True], False, {500: NAME}))
        self.assertEqual((host.end(), host.state["lxc"]), ([], {}))


class Disks(WithNotes):
    def one(self, **state):
        host = Stand(self.notes, **state)
        host.create("one", "a-template")
        return host

    def test_nothing_is_destroyed_while_the_disk_is_in_use(self):
        host = self.one()
        host.state["holders"], host.patience = 3, 5
        self.assertEqual(host.end(), [])
        looks = [at for at, call in enumerate(host.state["calls"]) if "mountinfo" in call]
        self.assertEqual((len(looks), looks[-1] < host.state["calls"].index("pct destroy 500")), (3, True))
        self.assertEqual((host.state["zfs"], host.calls(FREES)), ({}, []))

    def test_a_disk_that_stays_in_use_keeps_its_container(self):
        host = self.one()
        host.state["holders"] = 10**9
        left = host.end()
        self.assertEqual((len(left), host.calls("pct destroy")), (1, []))
        self.assertIn("4242 bwrap", left[0])
        self.assertEqual(host.state["lxc"], {"500": NAME})

    def test_an_unmount_that_is_busy_is_tried_again(self):
        host = self.one(unmount_busy=3)
        host.patience = 5
        self.assertEqual((host.end(), host.state["lxc"], host.state["zfs"]), ([], {}, {}))
        self.assertEqual(len(host.calls("zfs unmount")), 4)
        self.assertFalse(host.calls("zfs unmount -f", "umount -"))

    def test_only_our_own_disk_is_unmounted(self):
        host = self.one(unmount_busy=1)
        host.patience, real = 5, host.command

        def command(*words, **more):
            done = real(*words, **more)
            if "zfs unmount" in " ".join(words):
                host.state["zfs"]["subvol-500-disk-0"] = "77"
            return done

        host.command = command
        self.assertEqual((len(host.end()), len(host.calls("zfs unmount")), host.calls("pct destroy")), (1, 1, []))

    def test_what_was_cut_off_is_not_done_again(self):
        """A command that is not done in time can still go on as root."""
        for start in ("pct stop", "sh -c [", "pct destroy"):
            host = self.one(says={start: [None, "", "(not done within 300 s)"]})
            with self.assertRaises(Broken):
                host.destroy(500)
            left = host.end()
            self.assertEqual((len(left), len(host.calls(start))), (1, 1), start)
            self.assertIn("may still go on", left[0])
            self.assertFalse(host.calls(FREES))

    def test_a_free_that_was_cut_off_is_not_done_again(self):
        host = self.one()
        host.disks[500], host.made = ("store:subvol-500-disk-0", "1001"), {}
        host.state["lxc"].clear()
        host.state["says"] = {"sh -c [": [None, "", "(not done within 300 s)"]}
        with self.assertRaises(Broken):
            host.destroy(500)
        self.assertEqual((len(host.end()), len(host.calls(FREES))), (1, 1))

    def test_our_own_disk_that_stayed_is_freed(self):
        host = self.one(says={"pct destroy": [0, "", "WARN: dataset is busy"]})
        host.state["after"] = {}
        del_later = host.command

        def command(*words, **more):
            done = del_later(*words, **more)
            if words[:2] == ("pct", "destroy"):
                host.state["lxc"].pop("500")  # the container goes, the disk stays
            return done

        host.command = command
        self.assertEqual((host.end(), host.state["zfs"], len(host.calls(FREES))), ([], {}, 1))

    def test_a_new_disk_of_the_same_name_is_never_freed(self):
        """Right after our container went somebody takes the number: with a container, with a machine or one on another
        node, or one whose settings are not written yet, so that only the disk is there."""
        for what in ("container", "machine", "nothing yet"):
            host = self.one(after={"pct destroy 500": [what, 500]})
            self.assertEqual(host.end(), [], what)
            self.assertEqual((host.state["zfs"], host.calls(FREES)), ({"subvol-500-disk-0": "1002"}, []), what)

    def test_our_disk_is_left_when_the_number_is_a_guests_again(self):
        for number_at in ("lxc", "other"):
            host = self.one()
            host.disks[500] = ("store:subvol-500-disk-0", "1001")
            host.made.clear()
            host.state["lxc"].clear()
            host.state[number_at]["500"] = "somebody-elses"
            left = host.end()
            self.assertEqual((len(left), host.calls(FREES), host.state["zfs"]), (1, [], {"subvol-500-disk-0": "1001"}))

    def test_a_storage_that_cannot_tell_is_only_reported(self):
        host = self.one(type="dir", after={"pct destroy 500": ["nothing yet", 500]})
        left = host.end()
        self.assertEqual((len(left), host.calls(FREES, "zfs"), host.state["zfs"]), (1, [], {"subvol-500-disk-0": "1002"}))

    def test_an_identity_that_cannot_be_told_keeps_everything(self):
        host = self.one(says={"zfs get": [1, "", "cannot open: I/O error"]})
        self.assertEqual((len(host.end()), host.changes()), (1, []))


class Unfinished(WithNotes):
    def test_a_create_that_was_cut_off_is_told(self):
        host = Stand(self.notes, says={"pct create": [None, "", "(not done within 900 s)"]})
        with self.assertRaises(Broken):
            host.create("one", "a-template")
        left = host.end()
        self.assertEqual((len(left), host.changes()), (1, []))
        self.assertIn("500: making sessionbay-lxc-abc123-one was not done in time", left[0])

    def test_a_container_that_is_half_made_is_told_and_left(self):
        host = Stand(self.notes, half=True)
        with self.assertRaises(Broken):
            host.create("one", "a-template")
        self.assertEqual((len(host.end()), host.changes(), len(host.calls("pct create"))), (1, [], 1))

    def test_a_failure_that_the_host_does_not_explain_is_told(self):
        host = Stand(self.notes, says={"pct create": [255, "", "it broke off"], "pct config": [255, "", "ipcc_send_rec failed"]})
        with self.assertRaises(Broken):
            host.create("one", "a-template")
        self.assertEqual((len(host.end()), host.changes()), (1, []))

    def test_the_program_says_so_too(self):
        host = Stand(self.notes, says={"pct create": [None, "", "(not done within 900 s)"]})
        with unittest.mock.patch.object(proxmox, "Host", lambda *_: host), unittest.mock.patch.object(proxmox.signal, "signal"), \
                contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(proxmox.main(["create", self.notes, "store", "vmbr0", NAME, "a-template"]), proxmox.LEFT)


class Leftovers(WithNotes):
    def look(self, *lines, own=True, **state):
        """What is listed and what is passed over, and the storages that were asked."""
        with open(self.notes, "w", encoding="utf-8") as file:
            file.writelines(line + "\n" for line in lines)
        host, storages = Stand(self.notes, **state), []

        def make(_, storage, *__):
            storages.append(storage)
            host.storage, host._pool = storage, None
            return host

        with unittest.mock.patch.object(proxmox, "Host", make), unittest.mock.patch.object(proxmox.os, "getuid", lambda: os.stat(self.notes).st_uid + (not own)):
            return *proxmox.leftovers([self.notes]), storages

    def test_the_storage_is_the_one_of_the_notes(self):
        lines, passed, storages = self.look(f"disk 500 {NAME} elsewhere:subvol-500-disk-0 7", zfs={"subvol-500-disk-0": "7"})
        self.assertEqual((len(lines), passed, storages), (1, [], ["elsewhere"]))
        self.assertIn("disk elsewhere:subvol-500-disk-0", lines[0])

    def test_only_names_of_the_suite_are_listed(self):
        for name in ("sessionbay-test", "database", "sessionbay-lxc-abc123-one-more", "sessionbay-lxc-abcxyz-one", "xsessionbay-lxc-abc123-one"):
            lines, passed, _ = self.look(f"made 500 {name}", lxc={"500": name})
            self.assertEqual((lines, len(passed)), ([], 1), name)
        self.assertEqual(len(self.look(f"made 500 {NAME}", lxc={"500": NAME})[0]), 1)

    def test_only_notes_of_the_caller_are_read(self):
        lines, passed, storages = self.look(f"made 500 {NAME}", own=False, lxc={"500": NAME})
        self.assertEqual((lines, len(passed), storages), ([], 1, []))
        os.symlink(self.notes, f"{self.folder}/link")
        self.assertFalse(proxmox.is_own_file(f"{self.folder}/link"))

    def test_a_disk_that_is_a_file_is_told(self):
        lines, passed, storages = self.look(f"disk 500 {NAME} local:500/vm-500-disk-0.raw -")
        self.assertEqual((len(lines), passed, storages), (1, [], ["local"]))
        self.assertEqual(len(self.look(f"disk 500 {NAME} local:../500/x.raw -")[1]), 1)

    def test_notes_that_are_nonsense(self):
        lines, passed, storages = self.look("made x y", f"made 500;id {NAME}", f"disk 501 {NAME} store:$(id) 7", "made 5")
        self.assertEqual((lines, len(passed), storages), ([], 1, []))


class Ending(WithNotes):
    def three(self, **state):
        host = Stand(self.notes, **state)
        for role in ("base", "one", "two"):
            host.create(role, "a-template")
        return host

    def test_a_host_that_does_not_answer_is_not_an_empty_one(self):
        host = self.three(says={"pct config": [255, "", "ipcc_send_rec failed: Connection refused"]})
        left = host.end()
        self.assertEqual((len(left), host.changes()), (3, []))
        self.assertTrue(all("Connection refused" in one for one in left))

    def test_one_that_fails_does_not_keep_the_others(self):
        host = self.three(says={"pct destroy 501": [1, "", "protected"]})
        left = host.end()
        self.assertEqual((len(left), sorted(host.state["lxc"])), (1, ["501"]))
        self.assertIn("501 sessionbay-lxc-abc123-one", left[0])

    def test_each_disk_is_noted_before_its_container_goes(self):
        host = self.three()
        real = host.command

        def command(*words, **more):
            if words[:2] == ("pct", "destroy"):
                raise KeyboardInterrupt
            return real(*words, **more)

        host.command = command
        with self.assertRaises(KeyboardInterrupt):
            host.end()
        self.assertEqual(self.noted()[-1], "disk 501 sessionbay-lxc-abc123-one store:subvol-501-disk-0 1002")
        host.command = real
        with unittest.mock.patch.object(proxmox, "Host", lambda *_: host):
            self.assertEqual(len(proxmox.leftovers([self.notes])[0]), 3)
        self.assertEqual(sorted(host.state["lxc"]), ["500", "501", "502"])

    def test_leftovers_lists_and_changes_nothing(self):
        host = self.three()
        host.state["lxc"].pop("501")  # the container went, the disk stayed
        host.note("disk", 501, "sessionbay-lxc-abc123-one", "store:subvol-501-disk-0", "1002")
        host.state["lxc"]["502"] = "somebody-elses"
        host.note("disk", 502, "sessionbay-lxc-abc123-two", "store:subvol-502-disk-0", "77")
        host.note("making", 503, "sessionbay-lxc-abc123-other1")
        with unittest.mock.patch.object(proxmox, "Host", lambda *_: host):
            lines, _ = proxmox.leftovers([self.notes])
        self.assertEqual([line.split(" (")[0] for line in lines],
                         ["container 500 sessionbay-lxc-abc123-base", "disk store:subvol-501-disk-0 of sessionbay-lxc-abc123-one",
                          "perhaps something of number 503, sessionbay-lxc-abc123-other1: the notes do not tell more"])
        self.assertEqual(host.changes(), [])

    def test_a_number_that_has_another_name_by_now_is_left_alone(self):
        host = Stand(self.notes)
        box = host.create("one", "a-template")
        host.state["lxc"]["500"] = "somebody-elses"
        with self.assertRaises(Broken):
            box.stop()
        self.assertEqual(len(host.end()), 1)  # it is told: nobody knows where ours went
        self.assertEqual((host.state["lxc"], host.changes()), ({"500": "somebody-elses"}, []))


class Scripts(WithNotes):
    """What is run in a container, here by this computer's own bash."""

    def box(self, name=None):
        host = Stand(self.notes)

        def command(*words, stdin=None, timeout=0, **_):
            done = subprocess.run(words[words.index("--") + 1:], input=stdin, capture_output=True, timeout=timeout, check=False)
            return Done(done.returncode, done.stdout.decode(), done.stderr.decode())

        host.command = command
        return Box(host, 500, name or socket.gethostname())

    def test_a_script_says_how_it_ended(self):
        done = self.box().root("cat; echo problem >&2; exit 7", stdin="given")
        self.assertEqual((done.status, done.out, done.err), (7, "given", "problem\n"))
        self.assertEqual(self.box().must("exit 1", fine=(0, 1)), "")

    def test_a_script_that_was_not_run_is_an_error(self):
        with self.assertRaisesRegex(Broken, "this is not another"):
            self.box("another").root("true")
        with self.assertRaises(Broken):
            self.box().must("exit 1")
        for status in (0, 1, 255, None):
            host = Stand(self.notes, says={"pct exec": [status, "", "can't attach"]})
            with self.assertRaises(Broken):
                Box(host, 500, NAME).root("true")

    def test_a_script_that_takes_too_long_ends_inside_too(self):
        mark = f"{self.folder}/still-there"
        began = time.monotonic()
        with self.assertRaisesRegex(Broken, "not done within 1 s"):
            self.box().root(f"sleep 3; touch {mark}", timeout=1)
        self.assertLess(time.monotonic() - began, 2.9)
        time.sleep(3)
        self.assertFalse(os.path.exists(mark))


class RunSh(unittest.TestCase):
    """run.sh itself, with the stand-in as its sudo."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder = folder.name
        for name in ("old", "new", "sudo"):
            with open(f"{self.folder}/{name}", "w", encoding="utf-8") as file:
                file.write(f'#!/bin/sh\nexec {sys.executable} -B {HERE}/standin.py "$@"\n')
        os.chmod(f"{self.folder}/sudo", 0o700)

    def start(self, **state):
        with open(f"{self.folder}/state", "w", encoding="utf-8") as file:
            json.dump(standin.empty(**state), file)
        env = {**os.environ, "PATH": f"{self.folder}:{os.environ['PATH']}", "STANDIN": f"{self.folder}/state", "NOTES": f"{self.folder}/notes",
               "NAME": "e2e-of-the-test", "WITHOUT_VSCODE": "1", "KEEP": ""}
        return subprocess.Popen([f"{HERE}/run.sh", "store", "a-template", f"{self.folder}/old", f"{self.folder}/new"], env=env, stdout=subprocess.PIPE,
                                stderr=subprocess.STDOUT, text=True)

    def ends(self, child):
        out = child.communicate(timeout=60)[0]
        with open(f"{self.folder}/state", encoding="utf-8") as file:
            return child.returncode, out, json.load(file)

    def test_it_destroys_what_it_made(self):
        status, out, state = self.ends(self.start(taken=["machine"]))
        self.assertEqual((status, state["lxc"], list(state["zfs"])), (0, {}, ["subvol-500-disk-0"]), out)
        self.assertIn("container 501 is destroyed", out)

    def test_it_leaves_a_disk_that_somebody_else_has_made_since(self):
        status, out, state = self.ends(self.start(after={"pct destroy 500": ["nothing yet", 500]}))
        self.assertEqual((status, state["zfs"]), (0, {"subvol-500-disk-0": "1002"}), out)

    def test_it_says_when_the_container_stays(self):
        for says in ({"pct destroy": [1, "", "protected"]}, {"pct stop": [255, "", "ipcc_send_rec failed"]}):
            status, out, state = self.ends(self.start(says=says))
            self.assertEqual((status, state["lxc"]), (4, {"500": "e2e-of-the-test"}), out)
            self.assertIn("container 500 or its disk is left", out)

    def test_it_stops_when_the_failure_is_another_one(self):
        status, out, state = self.ends(self.start(says={"pct create": [255, "", "mkfs: 4k blocks: no space"]}))
        self.assertEqual((status, len([one for one in state["calls"] if one.startswith("pct create")])), (1, 1), out)
        self.assertFalse([one for one in state["calls"] if "destroy" in one or "free" in one])

    def test_nothing_is_done_to_a_number_that_is_somebody_elses_by_now(self):
        """Before the reboot, and before the power loss."""
        for before in ("pct exec 500 -- python3 /opt/test/guest.py install new", "pct exec 500 -- python3 /opt/test/guest.py recovered"):
            status, out, state = self.ends(self.start(after={before: ["container", 500]}))
            self.assertEqual((status, state["lxc"]), (4, {"500": "somebody-elses"}), out)
            later = state["calls"][state["calls"].index(before) + 1:]
            self.assertFalse([one for one in later if not one.startswith(("pct config", "pvesh get", "zfs get"))], later)

    def test_long_settings_are_read_to_their_end(self):
        """grep -q stops at the name. What still writes is cut off then, which is no answer about the name."""
        settings = "hostname: e2e-of-the-test\nrootfs: store:subvol-500-disk-0,size=8G\n" + "description: more\n" * 50000
        status, out, state = self.ends(self.start(says={"pct config 500": [0, settings, ""]}))
        self.assertEqual((status, state["lxc"]), (0, {}), out)

    def test_it_says_when_a_create_breaks_off_half_way(self):
        status, out, state = self.ends(self.start(half=True))
        self.assertEqual((status, state["lxc"]), (4, {"500": "e2e-of-the-test"}), out)

    def test_a_signal_while_the_container_is_made(self):
        child = self.start(slow=1.5)
        end = time.monotonic() + 30
        notes = pathlib.Path(f"{self.folder}/notes")
        while not (notes.exists() and "making" in notes.read_text(encoding="utf-8")):
            self.assertLess(time.monotonic(), end)
            time.sleep(0.05)
        child.send_signal(signal.SIGTERM)
        status, out, state = self.ends(child)
        self.assertEqual((status, state["lxc"], state["zfs"]), (130, {}, {}), out)

    def test_a_signal_while_the_output_goes_elsewhere_still_says_what_is_left(self):
        child = self.start(slow_at="pct exec 500 -- sh -c", says={"pct destroy": [1, "", "protected"]})
        end = time.monotonic() + 30
        while not os.path.exists(f"{self.folder}/state.slow"):
            self.assertLess(time.monotonic(), end)
            time.sleep(0.05)
        child.send_signal(signal.SIGTERM)
        status, out, state = self.ends(child)
        self.assertEqual((status, state["lxc"]), (4, {"500": "e2e-of-the-test"}), out)
        self.assertIn("container 500 or its disk is left", out)


if __name__ == "__main__":
    unittest.main()
