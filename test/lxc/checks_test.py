#!/usr/bin/env python3
"""That each look of the suite can fail: what is there is seen, and a look that failed is an error, never an absence.

Every check that expects something to be absent is made of these looks. It needs no container.
"""
import contextlib
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import types
import unittest
import unittest.mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import suite  # noqa: E402
from lab import people, ways  # noqa: E402
from lab.people import LOOPBACK, Laptop, Server, Shown  # noqa: E402
from lab.proxmox import AS, RAN, Box, Broken, Done, Host  # noqa: E402
from lab.report import Part, Report, Stop, without_addresses  # noqa: E402
from parts import logout, second, tunnel, upgrade  # noqa: E402

KEY = "ssh-ed25519 AAAA user1@laptop\n"
PEER = 'restrict,command="x bridge --peer 1" ssh-ed25519 AAAA sessionbay-peer 1 main1\n'
OPEN = "LISTEN 0 4096 {}:7171 0.0.0.0:*\n"
CLOSED = OPEN.format("127.0.0.1") + OPEN.format("[::1]")
ADDRESS = "192.0.2.5"


class Guest(Box):
    """A container whose scripts are answered from a list: the first of its words that the script has."""

    def __init__(self, folder, answers=(), role="one"):
        super().__init__(Host("abc123", "store", "vmbr0", f"{folder}/notes"), 500, f"sessionbay-lxc-abc123-{role}")
        self.answers, self.is_away, self.scripts = dict(answers), False, []
        self.host.command = self._command

    def _command(self, *words, **_):
        script = words[-1]
        self.scripts.append(script)
        if self.is_away:
            return Done(255, "", "lxc-attach: failed to get the init pid")
        status, out = next((answer if isinstance(answer, tuple) else (0, answer) for part, answer in self.answers.items() if part in script), (0, ""))
        told = f"{AS}\n" if "/opt/test/as" in script else ""
        return Done(status, out, f"{told}\n{RAN} {status}\n")

    def address(self):
        return ADDRESS


# Each look: how it is made, what the machine says when there is nothing, and when there is something. "Nothing" has to
# come out false, "something" true.
def server_look(look):
    return lambda guest: look(Server(guest))


def laptop_look(look):
    return lambda guest: look(Laptop(guest, "user1"))


LOOKS = {
    "is_installed": (server_look(Server.is_installed), {}, {"[ -e": "/home/me/.local/bin/sessionbay\n"}),
    "config": (server_look(Server.config), {}, {"cat ": "listen: x\n"}),
    "listens": (server_look(Server.listens), {}, {"ss -": CLOSED}),
    "is_up": (server_look(Server.is_up), {"healthz": (7, "")}, {"healthz": '{"status":"ok"}'}),
    "is_up, no answer in time": (server_look(Server.is_up), {"healthz": (28, "")}, {"healthz": '{"status":"ok"}'}),
    "sessions": (server_look(Server.sessions), {"list": '{"items":[]}'}, {"list": '{"items":[{"label":"a"}]}'}),
    "peers": (server_look(Server.peers), {"cat ": KEY}, {"cat ": KEY + PEER}),
    "lingers": (server_look(Server.lingers), {}, {"[ -e": "/var/lib/systemd/linger/me\n"}),
    "agents": (server_look(Server.agents), {"pgrep": (1, "")}, {"pgrep": "12\n13\n"}),
    "running": (server_look(upgrade.running), {"ps -u": (1, "")}, {"ps -u": "bash\n/home/me/.local/bin/sessionbay serve\n"}),
    "running, only others": (server_look(upgrade.running), {"ps -u": "bash\n"}, {"ps -u": "python3 /opt/test/asking.py claude\n"}),
    "hooks": (server_look(upgrade.hooks), {"cat ": "{}"}, {"cat ": '{"command": "/x/sessionbay hook"}'}),
    "sockets": (server_look(upgrade.sockets), {}, {"find ": "/run/user/1000/sessionbay\n"}),
    "keys of servers": (server_look(second.key_files), {}, {"find ": "/home/me/.local/share/sessionbay/servers/a/key\n"}),
    "logins": (server_look(logout.logins), {"loginctl": "1 1000 me - 300 manager - no -\n2 0 root - 9 user pts/0 no -\n"},
               {"loginctl": "1 1000 me - 300 manager - no -\n7 1000 me - 310 user pts/1 no -\n"}),
    "logins, older systemd": (server_look(logout.logins), {}, {"loginctl": "     7 1000 me        pts/1\n"}),
    "units": (laptop_look(tunnel.units), {}, {"sessionbay-tunnel": "/home/user1/.config/systemd/user/sessionbay-tunnel-x.service\n"}),
    "through": (laptop_look(tunnel.through), {"healthz": (7, "000")}, {"healthz": "421"}),
    "ssh runs": (laptop_look(lambda laptop: laptop.runs("ssh")), {"pgrep": (1, "")}, {"pgrep": "77\n"}),
}


class WithFolder(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder = folder.name
        silence = contextlib.redirect_stdout(io.StringIO())
        silence.__enter__()
        self.addCleanup(silence.__exit__, None, None, None)
        self.report = Report(self.folder)
        self.part = Part(self.report, "T")
        self.part.pause = 0

    def guest(self, answers=(), role="one"):
        return Guest(self.folder, answers, role)

    def results(self):
        found, self.report.rows = [row[0] for row in self.report.rows], []
        return found


class Looks(WithFolder):
    def test_nothing_and_something_are_told_apart(self):
        for name, (look, nothing, something) in LOOKS.items():
            with self.subTest(name):
                self.assertFalse(look(self.guest(nothing)))
                self.assertTrue(look(self.guest(something)))

    def test_a_machine_that_cannot_be_asked_is_an_error(self):
        for name, (look, nothing, _) in LOOKS.items():
            with self.subTest(name):
                guest = self.guest(nothing)
                guest.is_away = True
                with self.assertRaises(Broken):
                    look(guest)

    def test_a_command_that_fails_is_an_error(self):
        for name, (look, _, something) in LOOKS.items():
            for status in (2, 126, 127):
                with self.subTest(name, status=status), self.assertRaises(Broken):
                    look(self.guest({part: (status, "") for part in something}))

    def test_keys_and_files_know_that_they_saw_something(self):
        with self.assertRaises(Broken):
            Server(self.guest({"cat ": ""})).peers()
        with self.assertRaises(Broken):
            upgrade.files(Server(self.guest({"find ": ""})))
        self.assertEqual(upgrade.files(Server(self.guest({"find ": "./.ssh/authorized_keys\n./.cache/x\n./left\n"}))), {"./.ssh/authorized_keys", "./left"})


class ByBash(WithFolder):
    """The scripts of the looks at files, run by this computer's own bash in a folder of the test."""

    def run_here(self, words, stdin=None):

        done = subprocess.run(["bash", "-c", words], input=stdin, capture_output=True, text=True, env={"HOME": self.folder, "PATH": os.environ["PATH"]}, check=False)
        return Done(done.returncode, done.stdout, done.stderr)

    def setUp(self):
        super().setUp()
        self.box = types.SimpleNamespace(role="one", root=self.run_here, as_user=lambda _, script, **more: self.run_here(script, **more))
        self.box.must = lambda script, **more: Box.must(self.box, script, **more)

    def write(self, name, text="x"):
        path = f"{self.folder}/{name}"
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as file:
            file.write(text)
        return path

    def test_files(self):
        path = f"{self.folder}/one"
        self.assertEqual((Box.there(self.box, path), Box.text_of(self.box, path)), ([], ""))
        self.write("one", "text")
        os.symlink("/nowhere", f"{self.folder}/two")
        self.assertEqual((Box.there(self.box, path, f"{self.folder}/two"), Box.text_of(self.box, path)), ([path, f"{self.folder}/two"], "text"))
        os.mkdir(f"{self.folder}/a-folder")
        with self.assertRaises(Broken):
            Box.text_of(self.box, f"{self.folder}/a-folder")  # it is there and cannot be read

    def test_units_and_keys(self):
        user = types.SimpleNamespace(told=lambda script, **more: people.told(self.box, "me", script, **more))
        self.assertEqual((tunnel.units(user), second.key_files(user)), ([], []))
        unit, key = self.write(".config/systemd/user/sessionbay-tunnel-x.service"), self.write(".local/share/sessionbay/servers/a/key")
        self.assertEqual((tunnel.units(user), second.key_files(user)), ([unit], [key]))
        self.write(".ssh/authorized_keys")
        self.assertEqual(upgrade.files(user), {"./.config/systemd/user/sessionbay-tunnel-x.service", "./.local/share/sessionbay/servers/a/key", "./.ssh/authorized_keys"})


class Checks(WithFolder):
    """The checks that several cases make of an absence: good, bad, and when nothing can be told."""

    def both(self, good, bad, check):
        """The check with each of two sets of answers, and with machines that do not answer."""
        check(good)
        self.assertEqual(set(self.results()), {"ok"})
        for key, answer in bad.items():
            check({**good, key: answer})
            self.assertIn("FAIL", self.results(), key)
        with self.assertRaises(Broken):
            check(None)

    def server(self, answers):
        guest = self.guest(answers or {})
        guest.is_away = answers is None
        return Server(guest)

    def test_nothing_there(self):
        home = {"done": "/home/me\n"}

        def check(answers):
            server = self.server(answers)
            real = server.box.there
            server.box.there = lambda *paths: real(*paths) if answers is None else ["/home/me"] if paths == ("/home/me",) else [p for p in paths if p in answers.get("files", ())]
            ways.nothing_there(self.part, server)

        self.both({**home, "files": ()}, {"files": ("/home/me/.local/share/sessionbay",)}, check)

    def test_gone(self):
        nothing = {"ps -u": (1, ""), "find . ": "./.ssh/authorized_keys\n", "find $one": "", "ss -": "", "authorized_keys": KEY, "settings.json": "", "hooks.json": ""}
        bad = {"ps -u": "/home/me/.local/bin/sessionbay serve\n", "find . ": "./.ssh/authorized_keys\n./left\n", "find $one": "/tmp/sessionbay-1\n", "ss -": CLOSED,
               "authorized_keys": KEY + PEER, "settings.json": "sessionbay", "hooks.json": "sessionbay"}
        self.both(nothing, bad, lambda answers: upgrade.gone(self.part, self.server(answers), {"./.ssh/authorized_keys"}))

    def test_the_tunnel_is_gone(self):
        def check(answers):
            guest = self.guest(answers or {}, "laptop")
            guest.is_away = answers is None
            tunnel.is_gone(self.part, Laptop(guest, "user1"))

        self.both({"sessionbay-tunnel": "", "healthz": (7, "000"), "pgrep": (1, "")}, {"sessionbay-tunnel": "/x\n", "healthz": "421", "pgrep": "5\n"}, check)

    def test_closed(self):
        def check(answers):
            server, guest = self.server(answers), self.guest(answers or {}, "laptop")
            guest.is_away = answers is None
            ways.is_closed(self.part, server, Laptop(guest, "user1"))

        self.both({"ss -": CLOSED, ":7570/": "200", "healthz": (28, "000")}, {"ss -": CLOSED + OPEN.format(ADDRESS), "healthz": "200"}, check)
        self.assertEqual(Server(self.guest({"ss -": CLOSED})).listens(), LOOPBACK)

    def test_a_network_that_is_down_is_no_closed_port(self):
        guest = self.guest({":7570/": (7, "000"), "healthz": (7, "000")}, "laptop")
        with unittest.mock.patch.object(people.time, "sleep"), self.assertRaisesRegex(Broken, "reaches nothing at all"):
            Laptop(guest, "user1").is_shut_out(self.server({}))

    def test_an_absence_that_is_waited_for(self):
        def look():
            raise Broken("nobody there")

        self.part.soon("it is gone", look, 0)
        self.part.soon("it is gone", lambda: True, 0)
        self.part.soon("it is gone", lambda: False, 0)
        self.assertEqual(self.results(), ["FAIL", "ok", "FAIL"])

    def test_a_text_that_is_not_there_lacks_nothing(self):
        with self.assertRaises(Broken):
            self.part.lacks(" \n", "warning")
        self.part.lacks("a warning", "warning")
        self.part.lacks("fine", "warning")
        self.assertEqual(self.results(), ["FAIL", "ok"])

    def test_a_case_that_breaks_is_a_failure(self):
        def breaks(_):
            raise Broken("cannot be told")

        def stops(part):
            part.need(False, "what comes next needs it")
            raise AssertionError

        self.part.each({"one": breaks, "two": stops})
        self.assertEqual(self.results(), ["FAIL", "FAIL"])
        self.assertTrue(issubclass(Stop, Exception))

    def test_an_ssh_that_does_not_get_in(self):
        for got in ({"said": ["connect to host x port 22: No route to host\n"], "status": 255, "stuck": None}, {"said": [""], "status": 0, "stuck": None}):
            with self.assertRaises(Broken):
                Laptop(self.guest({"typist": json.dumps(got)}), "user1").ssh(self.server({}), "true")
        got = {"said": ["$ ", "true\n$ ", "exit\n"], "status": 0, "stuck": None}
        self.assertEqual(Laptop(self.guest({"typist": json.dumps(got)}), "user1").ssh(self.server({}), "true").status, 0)
        self.assertFalse(Shown({**got, "said": ["[status 1]"]}).ends(0))


class TheEnd(WithFolder):
    def test_what_is_printed_has_no_addresses(self):
        for text, wanted in (("me@192.168.7.9:7171 and 10.1.2.3.", "me@ADDRESS:7171 and ADDRESS."), ("http://[fd00::12]:7171/ at 13:18:04", "http://[ADDRESS]:7171/ at 13:18:04"),
                             ("127.0.0.1 ::1 203.0.113.7 sessionbay 1.0.0", "127.0.0.1 ::1 203.0.113.7 sessionbay 1.0.0"), ("fe80::a:b", "ADDRESS")):
            self.assertEqual(without_addresses(text), wanted)

    def test_the_exit_status_tells_what_happened(self):
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual([suite.at_the_end([], False, 0, 0), suite.at_the_end([], False, 0, suite.FAILED), suite.at_the_end([], False, 0, suite.CRASHED),
                              suite.at_the_end([], False, 143, suite.CRASHED), suite.at_the_end(["500 x"], False, 143, 1), suite.at_the_end([], True, 0, 0)],
                             [0, 1, 3, 143, 4, 4])

    def end_of(self, fault):
        """The exit status of a whole run whose work ends in this way, and what stays in its folder."""
        def work(self):
            os.makedirs(f"{self.folder}/releases")
            if fault:
                raise fault
            self.report.add("ok", "T", "a check")

        folder = f"{self.folder}/logs"
        shutil.rmtree(folder, ignore_errors=True)
        with unittest.mock.patch.object(suite.Suite, "run", work), unittest.mock.patch.dict(os.environ, {"LOGS": folder, "KEEP": ""}), \
                unittest.mock.patch.object(sys, "argv", ["suite.py", "store", "a-template"]), contextlib.redirect_stderr(io.StringIO()), \
                unittest.mock.patch.object(suite.signal, "signal"):
            return suite.main(), sorted(os.listdir(folder))

    def test_a_crash_is_no_failed_check_and_leaves_no_archives(self):
        self.assertEqual([self.end_of(fault) for fault in (None, Broken("x"), KeyError("x"))], [(0, ["results"]), (3, ["results"]), (3, ["results"])])

    def test_the_key_does_not_outlive_a_build_that_fails(self):
        def run(where, *words, **_):
            if words[0] == "ssh-keygen":
                with open(f"{where}/key", "w", encoding="utf-8") as file:
                    file.write("made up")
            if words[0] == "make":
                raise Broken("the build failed")

        with unittest.mock.patch.object(suite.release, "run", run), self.assertRaises(Broken):
            suite.release.build("source", self.folder, "log")
        self.assertEqual(os.listdir(self.folder), [])


if __name__ == "__main__":
    unittest.main()
