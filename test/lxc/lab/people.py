"""The company's server and the user's laptop, and what the user does on them."""
import contextlib
import json
import re
import shlex
import time

from .proxmox import Broken

PORT = 7171
ENTER, CTRL_C, END = "\r", "\x03", "\x04"
PROMPT = r"[$#] $"
INSTALL = "curl -fsSL http://127.0.0.1:8000/releases/latest/download/install.sh | sh"
WITH = INSTALL + " -s -- "
WAY = r"Your choice \(Enter changes nothing\): $"
WHERE = r"Your choice \[1\]: $"
RISK = r"Open it\? \[y/N\] $"
LINK = re.compile(r"^\s*(http://\S+/login#code=\w+)\s*$", re.M)
LOOPBACK = ["127.0.0.1", "::1"]
NOBODY = (7, 28, 52, 56)  # how curl ends when nobody answers: refused, too late, nothing said, cut off
CONTROL = 7570  # a port that the servers' firewall opens to the laptop like SessionBay's


class Server:
    """A machine that SessionBay is installed on, by the user "me"."""

    def __init__(self, box, me="me"):
        self.box, self.me = box, me
        self.home = f"/home/{me}"
        self.ip = box.address()
        self.address = f"{me}@{self.ip}"

    def root(self, script, **more):
        return self.box.must(script, **more)

    def look(self, script, **more):
        """How a command of the user ends and what it says, without a login. See told()."""
        return self.box.as_user(self.me, script, **more)

    def told(self, script, **more):
        return told(self.box, self.me, script, **more)

    def new_user(self, laptop, name=None):
        """Makes the user anew, with nothing installed, and lets the laptop's user in with a key."""
        me = name or self.me
        self.root(f"""
            systemctl stop 'e2e-*.scope' 2>/dev/null
            if id {me} >/dev/null 2>&1; then
                loginctl disable-linger {me}; loginctl terminate-user {me} 2>/dev/null; systemctl stop user@$(id -u {me}); pkill -KILL -u {me}; sleep 1; userdel -rf {me} 2>/dev/null
            fi
            useradd --create-home --shell /bin/bash {me} && install -d -o {me} -g {me} -m 700 /home/{me}/.ssh &&
            cat >/home/{me}/.ssh/authorized_keys && chown {me}: /home/{me}/.ssh/authorized_keys && chmod 600 /home/{me}/.ssh/authorized_keys
            for agent in claude codex; do chmod 755 /usr/local/bin/$agent; done
            id {me} >/dev/null && [ -s /home/{me}/.ssh/authorized_keys ]""", stdin=laptop.key())

    def pid(self):
        return self.told("systemctl --user show sessionbay --property=MainPID --value").strip() or "0"

    def config(self):
        return self.box.text_of(f"{self.home}/.config/sessionbay/config.yaml")

    def listens(self):
        """The addresses that something has the port open at."""
        out = self.root(f"ss -Hltn 'sport = :{PORT}'")
        return sorted(line.split()[3].rsplit(":", 1)[0].strip("[]") for line in out.splitlines())

    def addresses(self):
        """What the question offers: the addresses on a network that are not of containers."""
        found = json.loads(self.root("ip -j addr show up scope global"))
        return [one["local"] for link in found for one in link.get("addr_info", []) if link["ifname"] != "lo" and "local" in one]

    def state(self):
        """What an answer that changes nothing must leave as it is."""
        return {"config": self.config(), "pid": self.pid(), "listens": self.listens()}

    def is_up(self):
        return '"status":"ok"' in self.told(f"curl -s -m 3 --noproxy '*' http://127.0.0.1:{PORT}/api/healthz", fine=(0, *NOBODY))

    def is_installed(self):
        return bool(self.box.there(f"{self.home}/.local/bin/sessionbay", f"{self.home}/.config/systemd/user/sessionbay.service", f"{self.home}/.local/share/sessionbay"))

    def sessionbay(self, words, **more):
        """What a command of SessionBay says that has to end well."""
        said = self.told(f"~/.local/bin/sessionbay {words} 2>&1", **more)
        if not said.strip():
            raise Broken(f"sessionbay {words} says nothing")
        return said

    def sessions(self):
        return {one["label"]: one for one in json.loads(self.told("~/.local/bin/sessionbay list --all --json"))["items"]}

    def keys(self):
        """The keys that may log in as the user. The laptop's is among them, always."""
        text = self.box.text_of(f"{self.home}/.ssh/authorized_keys")
        if "ssh-ed25519 " not in text:
            raise Broken(f"{self.home}/.ssh/authorized_keys has not even the laptop's key")
        return text.splitlines()

    def peers(self):
        return [line for line in self.keys() if "sessionbay-peer" in line]

    def lingers(self):
        return bool(self.box.there(f"/var/lib/systemd/linger/{self.me}"))

    def programs(self):
        """What runs as the user. ps ends with 1 when there is nothing."""
        return self.box.must(f"id {self.me} >/dev/null || exit 3; ps -u {self.me} -o args=", fine=(0, 1)).splitlines()

    def more(self):
        """For the log of a failure."""
        return self.root(f"echo '{self.box.name}'; ss -Hltnp 'sport = :{PORT}'; journalctl --no-pager -n 40 _UID=$(id -u {self.me} 2>/dev/null || echo 0); "
                         f"cat {self.home}/.config/sessionbay/config.yaml 2>/dev/null; loginctl list-sessions --no-pager; systemctl --failed --no-pager")

    def launch(self, label, *more):
        """Starts a session with a fake agent, and gives its row once the agent runs."""
        done = self.look(f"~/.local/bin/sessionbay launch --label {label} --cwd {self.home} {' '.join(more)}")
        if not done.ok:
            raise Broken(f"no session was started: {done.said}")
        for _ in range(40):
            if (one := self.sessions().get(label)) and one["session_id"] and self.agents():
                return one
            time.sleep(0.5)
        raise Broken(f"the agent of {label} did not start: {self.sessionbay('list --all')}")

    def agents(self):
        """The fake agents that run, by pid."""
        return sorted(self.box.must(f"pgrep -u {self.me} -f '/opt/test/(asking|agent)[.]py'", fine=(0, 1)).split())

    @contextlib.contextmanager
    def is_in(self, laptop):
        """The user is logged in over SSH meanwhile."""
        unit = f"in-{laptop.me}"
        laptop.box.must(f"systemd-run --quiet --collect --unit={unit} -p User={laptop.me} ssh -tt {self.address} sleep 60")
        try:
            yield
        finally:
            laptop.box.must(f"systemctl stop {unit}", fine=(0, 5))

    def reboot(self):
        self.box.reboot()
        self._same_address()

    def lose_power(self):
        self.box.lose_power()
        self._same_address()

    def _same_address(self):
        if self.box.address() != self.ip:
            raise Broken("the DHCP server gave another address after a boot: the checks after it cannot be made")


class Shown:
    """What a terminal showed. "said" has a text for each one that was typed."""

    def __init__(self, got):
        self.said, self.status, self.stuck = got["said"], got["status"], got["stuck"]
        self.text = "".join(self.said)

    def ends(self, status=0):
        return f"[status {status}]" in self.text

    @property
    def link(self):
        found = LINK.findall(self.text)
        return found[-1] if found else ""

    def line(self, start, end=""):
        """The first line that starts and ends so, as it can be pasted."""
        lines = [line.strip() for line in self.text.splitlines()]
        return next((line for line in lines if line.startswith(start) and line.endswith(end)), "")


def told(box, user, script, fine=(0,), **more):
    """What a command says that has to end well, or with a status that is an answer too."""
    done = box.as_user(user, script, **more)
    if done.status not in fine:
        raise Broken(f"{box.role}: {script.strip()[:120]!r} ended for {user} with {done.status}: {done.said.strip()[-600:]}")
    return done.out


def terminal(run, steps, argv, patience):
    """Types into a program in a container. "run" runs a script there with an input."""
    job = json.dumps({"argv": list(argv), "steps": [[pattern, text] for pattern, text in steps], "patience": patience})
    done = run("exec python3 /opt/test/typist.py", stdin=job, timeout=patience * (len(steps) + 2) + 30)
    try:
        return Shown(json.loads(done.out))
    except ValueError:
        raise Broken(f"no terminal: {done.said[-600:]}") from None


def typed(steps, end=True):
    """A step is a line for the shell, or a pattern and what to answer to it."""
    lines = [step if isinstance(step, tuple) else (PROMPT, step + ENTER) for step in steps]
    return lines + ([(PROMPT, "exit" + ENTER)] if end else [])


class Laptop:
    """A user at the laptop. Two parts at once each have their own."""

    def __init__(self, box, me):
        self.box, self.me = box, me
        self.log = lambda title, text="": None

    def look(self, script, **more):
        return self.box.as_user(self.me, script, **more)

    def told(self, script, **more):
        return told(self.box, self.me, script, **more)

    def new_user(self):
        self.leave()
        self.box.must(f"""
            if id {self.me} >/dev/null 2>&1; then systemctl stop user@$(id -u {self.me}); pkill -KILL -u {self.me}; sleep 1; userdel -rf {self.me} 2>/dev/null; fi
            useradd --create-home --shell /bin/bash {self.me}""")
        # A new server is met for the first time here, and its key is taken without a question.
        self.told("mkdir -m 700 ~/.ssh && ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/id_ed25519 && echo 'StrictHostKeyChecking accept-new' >~/.ssh/config && chmod 600 ~/.ssh/config")

    def key(self):
        return self.told("cat ~/.ssh/id_ed25519.pub")

    # A login at the desktop: a session of systemd with its user manager, which ends with it.
    def arrive(self):
        self.box.must(f"systemd-run --quiet --unit=desk-{self.me} -p User={self.me} -p PAMName=login sleep infinity")
        for _ in range(30):
            if self.look("systemctl --user is-system-running").out.strip() in ("running", "degraded"):
                return
            time.sleep(1)
        raise Broken("the laptop's user has no systemd of their own")

    def leave(self):
        self.box.must(f"systemctl stop desk-{self.me}", fine=(0, 5))  # 5: there is none

    def runs(self, program):
        """The pids of the user's processes of that name."""
        return self.box.must(f"pgrep -u {self.me} -x {program}", fine=(0, 1)).split()

    def terminal(self, steps, argv=("bash", "-l"), patience=60):
        """Types into a program on the laptop, here a shell."""
        shown = terminal(self.look, steps, argv, patience)
        self.log(f"$ {' '.join(argv)}  [status {shown.status}, stuck at {shown.stuck!r}]", shown.text)
        if argv[0] == "ssh" and shown.status == 255 and len(shown.said) == 1:
            raise Broken(f"ssh does not get in: {shown.text.strip()[-600:]}")
        if not shown.text.strip():
            raise Broken(f"{' '.join(argv)[:200]} showed nothing")
        return shown

    def ssh(self, server, *steps, options=(), patience=60, end=True, to=None):
        """Logs in over SSH and types."""
        return self.terminal(typed(steps, end), ("ssh", *options, to or server.address), patience)

    def paste(self, *steps, patience=90):
        """Types into a shell on the laptop itself."""
        return self.terminal(typed(steps), patience=patience)

    def install(self, server, *answers, args="", patience=120, after=(), **more):
        """The one line of the documentation, typed over SSH. The status is said at the end."""
        return self.ssh(server, says_status(WITH + args if args else INSTALL), *answers, *after, patience=patience, **more)

    def asks(self, url, seconds=4):
        """The status of a page, "000" when nobody answers."""
        return self.told(f"curl -s -o /dev/null -w '%{{http_code}}' -m {seconds} --noproxy '*' {shlex.quote(url)}", fine=(0, *NOBODY))

    def reaches(self, server, ip=None):
        return self.asks(f"http://{ip or server.ip}:{PORT}/api/healthz") == "200"

    def is_shut_out(self, server, ip=None):
        """That the laptop does not reach SessionBay, while it reaches something else at the same address, through the
        same network and the same firewall. Without that a broken network would look like a closed port."""
        ip = ip or server.ip
        server.root(f"systemd-run --quiet --collect --unit=e2e-control -p DynamicUser=yes -p WorkingDirectory=/opt/test python3 -m http.server {CONTROL} --bind {ip}")
        try:
            for _ in range(15):
                if self.asks(f"http://{ip}:{CONTROL}/") == "200":
                    return not self.reaches(server, ip)
                time.sleep(1)
        finally:
            server.root("systemctl stop e2e-control")
        raise Broken(f"the laptop reaches nothing at all at {ip}, so nothing is known of SessionBay's port")

    def browse(self, profile, *steps):
        """One run of the browser. Gives the answer of each step; a step that failed is a dict and the last."""
        done = self.look(f"mkdir -p ~/browsers && exec python3 /opt/test/browser.py ~/browsers/{profile}", stdin=json.dumps(steps), timeout=240)
        try:
            got = json.loads(done.out)
        except ValueError:
            raise Broken(f"the browser did not run: {done.said[-900:]}") from None
        self.log(f"browser {profile}: {[step[0] for step in steps]}", json.dumps(got, indent=1, ensure_ascii=False))
        return got

    def login(self, profile, link, *steps):
        return self.browse(profile, ["open", link], ["click", "Log in"], ["gone", "Login code", 30], *steps)

    def more(self):
        return self.box.must(f"journalctl --no-pager -n 40 _UID=$(id -u {self.me} 2>/dev/null || echo 0)")


def says_status(line):
    return line + '; echo "[status $?]"'


def failed(got):
    """Why a run of the browser stopped, "" when it did not."""
    return f"{got[-1]['failed']}, at {got[-1]['url']}: {got[-1]['text'][:900]}" if got and isinstance(got[-1], dict) else ""
