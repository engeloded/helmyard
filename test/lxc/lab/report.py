"""The checks of a run and what came of them."""
import contextlib
import ipaddress
import re
import threading
import time
import traceback

from .proxmox import Broken

SECRET = re.compile(r"(code=|The code |Code: )[0-9A-Z]{8,}")
# Addresses that everybody has, or that the suite made up. Others are of the network that the containers are on.
KNOWN = [ipaddress.ip_network(one) for one in ("127.0.0.0/8", "0.0.0.0/32", "::/127", "192.0.2.0/24", "203.0.113.0/24", "10.99.0.0/24", "fd5e:e2e::/32")]


def without_addresses(text):
    """For what is printed: people paste it into an issue. The logs keep the addresses."""
    def hidden(found):
        try:
            address = ipaddress.ip_address(found.group().rstrip(".:") or "::")
        except ValueError:
            return found.group()  # a time or a version
        return found.group() if any(address in net for net in KNOWN if net.version == address.version) else "ADDRESS"
    text = re.sub(r"(?<![\w.])\d+(?:\.\d+){3}(?![\w.]\d)", hidden, text)
    return re.sub(r"(?<![\w:.])[0-9A-Fa-f]*:[0-9A-Fa-f:]*:[0-9A-Fa-f:]*", hidden, text)


class Report:
    def __init__(self, folder):
        self.folder = folder
        self.rows = []  # (result, part, what, detail)
        self.is_ending = lambda: False
        self.lock = threading.Lock()

    def add(self, result, part, what, detail=""):
        what, detail = without_addresses(what), without_addresses(str(detail))
        with self.lock:
            self.rows.append((result, part, what, detail))
            print(f"{result:5} {part}: {what}" + (f" ({detail})" if result == "skip" else ""), flush=True)
            if result == "FAIL" and detail:
                print("      " + "\n      ".join(detail.strip().splitlines()[-12:]), flush=True)

    def count(self, result):
        return sum(1 for row in self.rows if row[0] == result)

    def end(self):
        """Prints what passed, failed and was skipped, and returns the exit status."""
        lines = [f"{result:5} {part}: {what}" + (f" ({detail.strip().splitlines()[0]})" if detail.strip() and result != "ok" else "") for result, part, what, detail in self.rows]
        with open(f"{self.folder}/results", "w", encoding="utf-8") as file:
            file.write("\n".join(lines) + "\n")
        for result, title in (("skip", "Skipped"), ("FAIL", "Failed")):
            chosen = [line for line in lines if line.startswith(result)]
            if chosen:
                print(f"\n{title}:", *chosen, sep="\n  ", flush=True)
        print(f"\n{self.count('ok')} ok, {self.count('FAIL')} failed, {self.count('skip')} skipped", flush=True)
        return 1 if self.count("FAIL") or not self.count("ok") else 0


class Part:
    """The checks of one part, with a log of all that was typed and said."""

    def __init__(self, report, name):
        self.report, self.name, self.at = report, name, name
        self.path = f"{report.folder}/{name}.log"
        self.on_failure = None  # gives more for the log
        self.only = None  # the chosen cases
        self.pause = 1  # seconds between two looks

    def log(self, title, text=""):
        with open(self.path, "a", encoding="utf-8") as file:
            file.write(f"\n=== {time.strftime('%H:%M:%S')} {self.at}: {title}\n{SECRET.sub(lambda m: m.group(1) + '...', text)}\n")

    def check(self, ok, what, detail=""):
        """Says ok or FAIL and goes on. Returns whether it was ok."""
        detail = SECRET.sub(lambda m: m.group(1) + "...", str(detail))
        self.report.add("ok" if ok else "FAIL", self.at, what, "" if ok else detail)
        if not ok:
            self.log("FAIL " + what, detail)
            if self.on_failure:
                with contextlib.suppress(Broken):
                    self.log("what the machines say", self.on_failure())
        return bool(ok)

    def need(self, ok, what, detail=""):
        """Like check, but without it the rest of the case makes no sense."""
        if not self.check(ok, what, detail):
            raise Stop()

    def has(self, text, *wanted):
        """Each wanted text, or pattern, is in what was said."""
        for one in wanted:
            found = one.search(text) if isinstance(one, re.Pattern) else one in text
            self.check(found, f"it says {(one.pattern if isinstance(one, re.Pattern) else one)[:90]!r}", text[-2500:])

    def lacks(self, text, *unwanted):
        """For a text of something that ran. Without any text nothing is known."""
        if not text.strip():
            raise Broken("there is no text to look at")
        for one in unwanted:
            self.check(one not in text, f"it does not say {one[:90]!r}", text[-2500:])

    def soon(self, what, probe, seconds=60):
        """Waits until the probe gives something, and gives that back. A probe that cannot tell has given nothing yet."""
        end = time.monotonic() + seconds
        while True:
            got, why = None, ""
            try:
                got = probe()
            except Broken as error:
                if self.report.is_ending():
                    raise
                why = f": {error}"
            if got:
                self.check(True, what)
                return got
            if time.monotonic() > end:
                self.check(False, what, f"not within {seconds} s{why}")
                return got
            time.sleep(self.pause)

    def skip(self, what, why):
        self.report.add("skip", self.at, what, why)

    @contextlib.contextmanager
    def case(self, name):
        """A case can end early. The next one is made all the same."""
        self.at = f"{self.name}/{name}"
        self.log("begins")
        try:
            yield
        except Stop:
            pass
        except Exception as error:  # noqa: BLE001 - a case that breaks is a failure, whatever broke it
            if self.report.is_ending():
                raise
            self.check(False, "the case ran to its end", f"{error}\n{'' if isinstance(error, Broken) else traceback.format_exc()}")
        finally:
            self.at = self.name

    def each(self, cases, *args):
        """Makes the cases one after the other, or only the chosen ones."""
        for name in (self.only or set()) - set(cases):
            self.check(False, f"there is a case {name}")
        for name, make in cases.items():
            if not self.only or name in self.only:
                with self.case(name):
                    make(self, *args)


class Stop(Exception):
    """Ends a case whose failure was reported."""
