"""The steps of run.sh inside the container, as root: guest.py STEP. A failed check ends it.

The app runs as the user "tester", who has no login once it is installed: systemd keeps the
user's services by linger alone.
"""
import glob
import json
import os
import pwd
import re
import socket
import stat
import subprocess
import sys
import time

USER, OTHER = "tester", "other"
HOME = f"/home/{USER}"
DATA = f"{HOME}/.local/share/sessionbay"
CONFIG = f"{HOME}/.config/sessionbay"
PROGRAM = f"{HOME}/.local/bin/sessionbay"
STATE = "/opt/test/state.json"
AGENT = "python3, /opt/test/agent.py"
BOARDS = f"{DATA}/tasks/boards"
# Puts the repository back before the user's services start.
BACK = "/etc/systemd/system/tickets-back.service"
EDITOR_FLAGS = ["editor", "install", "--accept-vscode-license"]


def check(ok, what, detail=""):
    print(("ok    " if ok else "FAIL  ") + what, flush=True)
    if not ok:
        print(detail, flush=True)
        print(as_user("journalctl --user -n 40 --no-pager", ok=None).stdout, flush=True)
        sys.exit(1)


def wait_for(what, probe, seconds=60):
    end = time.monotonic() + seconds
    while not (got := probe()):
        if time.monotonic() > end:
            check(False, what, f"not within {seconds} s")
        time.sleep(0.5)
    check(True, what)
    return got


def uid(user=USER):
    return pwd.getpwnam(user).pw_uid


def as_user(command, ok=True, user=USER, **more):
    """Runs a shell command as the user, without a login session. ok=None allows a failure."""
    number = str(uid(user))
    base = ["setpriv", "--reuid", number, "--regid", number, "--init-groups", "env", "-i", f"HOME=/home/{user}",
            f"USER={user}", f"LOGNAME={user}", "SHELL=/bin/bash", f"XDG_RUNTIME_DIR=/run/user/{number}",
            f"PATH=/home/{user}/.local/bin:/usr/bin:/bin"]
    done = subprocess.run(base + ["bash", "-c", command], text=True, capture_output=True, cwd="/", **more)
    if ok is not None:
        check((done.returncode == 0) == ok, f"{user}: {command[:90]}", done.stdout + done.stderr)
    return done


def sessionbay(*args, **more):
    return as_user(" ".join([PROGRAM, *args]), **more)


def sessions():
    done = as_user(f"{PROGRAM} list --all --json", ok=None)
    return {s["label"]: s for s in json.loads(done.stdout)["items"]} if done.returncode == 0 else {}


def alive(session):
    return session["state"] == "running" and not session["agent_exited"]


def starts():
    with open(f"{HOME}/starts.jsonl") as file:
        return [json.loads(line) for line in file]


def agents():
    """The agents that run now: pid by conversation."""
    found = {}
    for start in starts():
        try:
            with open(f"/proc/{start['pid']}/cmdline") as file:
                if "/opt/test/agent.py" in file.read():
                    found[start["conversation"]] = start["pid"]
        except FileNotFoundError:
            pass
    return found


def remember(**more):
    old = recall()
    with open(STATE, "w") as file:
        json.dump({**old, **more}, file)
    # A power cut takes what is not on the disk yet. These are the notes of the test: what SessionBay writes is its own matter.
    for path in (STATE, f"{HOME}/starts.jsonl"):
        if os.path.exists(path):
            with open(path) as file:
                os.fsync(file.fileno())


def recall():
    try:
        with open(STATE) as file:
            return json.load(file)
    except FileNotFoundError:
        return {}


def daemon():
    try:
        with open(f"{DATA}/daemon.json") as file:
            return json.load(file)
    except FileNotFoundError:
        return None


def healthy():
    info = daemon()
    if not info:
        return False
    try:
        host, port = info["address"].rsplit(":", 1)
        with socket.create_connection((host.strip("[]"), port), 2):  # an address of IPv6 stands in brackets
            return bool(sessions()) or as_user(f"{PROGRAM} list", ok=None).returncode == 0
    except OSError:
        return False


def nobody_logged_in():
    logins = []
    for path in glob.glob("/run/systemd/sessions/*[0-9]"):
        with open(path) as file:
            text = file.read()
        # Newer systemd counts the user's own manager as a session.
        if f"USER={USER}\n" in text and "CLASS=manager" not in text:
            logins.append(text)
    check(not logins, "nobody is logged in", str(logins))


# --- steps ---


def prepare():
    for user in (USER, OTHER):
        subprocess.run(["useradd", "--create-home", "--shell", "/bin/bash", user], check=True)
    # What a profile can do to the sockets of VS Code: open them to the group, in a shared folder.
    with open(f"{HOME}/.profile", "a") as file:
        file.write("umask 002\nexport TMPDIR=$HOME/tmp\nexport PATH=$HOME/.local/bin:$PATH\n")
    agents_yaml = "".join(f"  fake-{h}: {{ harness: {h}, command: [{AGENT}, {h}], models: [fake] }}\n" for h in ("claude", "codex"))
    as_user(f"mkdir -p ~/tmp ~/work {CONFIG} && cat > {CONFIG}/config.yaml", input=f"agents:\n{agents_yaml}default_agent: fake-claude\n")


def install(which):
    before = agents() if which == "new" else {}
    as_user(f"rm -rf ~/{which} && mkdir ~/{which} && tar xzf /opt/test/{which}.tar.gz -C ~/{which} --strip-components 1")
    # An upgrade takes the earlier answers.
    answers = "" if os.path.exists(PROGRAM) else "--hooks --no-vscode"
    if which == "old":
        as_user(f"~/old/install.sh --dry-run {answers}", ok=None)
        check(not os.path.exists(PROGRAM) and not os.path.exists(DATA), "a dry run writes nothing")
    # The first install needs a login: without linger the user has no systemd before that.
    done = subprocess.run(["runuser", "-l", USER, "-c", f"~/{which}/install.sh {answers}"], text=True, capture_output=True)
    print(re.sub(r"(code=|Code: |The code )\S+|\S+\.sessionbay\.localhost", r"\1...", done.stdout + done.stderr))
    check(done.returncode == 0, f"install the {which} release")
    linger = os.path.exists(f"/var/lib/systemd/linger/{USER}")
    if not linger:
        print("logind refused linger, which needs polkit without root: root turns it on")
        check("enable-linger" in done.stdout + done.stderr, "the installer names the command for linger")
        subprocess.run(["loginctl", "enable-linger", USER], check=True)
        time.sleep(3)
    wait_for("the daemon answers", healthy)
    version = as_user(f"~/{which}/sessionbay version").stdout
    check(sessionbay("version").stdout == version, f"installed: {version.strip()}")
    if before:
        check(agents() == before, "the upgrade kept every agent's process", f"{before}\n{agents()}")


def doctor():
    done = as_user(f"cd ~/work && {PROGRAM} doctor --yes", ok=None)
    print(done.stdout + done.stderr)
    check(done.returncode == 0, "doctor finds no failure")
    check(done.stdout.count("answered and was resumed") == 2, "doctor resumed both agents")


def launch():
    def start(label, *more, env=""):
        as_user(f"cd ~/work && {env} {PROGRAM} launch --label {label} {' '.join(more)} -- hello-{label}")
        return sessions()[label]["id"]

    for setting in ("resume", "continue", "ask", "off"):
        ids = start(setting, "--recovery", setting)
        if setting == "continue":
            start("helper", env=f"SESSIONBAY_SESSION_ID={ids}")
    start("codex", "--agent", "fake-codex")
    sessionbay("stop", start("stopped"))
    start("crashed")
    wait_for("each session has its conversation", lambda: all(s["session_id"] for s in sessions().values()))
    wait_for("their agents have started", lambda: len(agents()) == 7)
    os.kill(agents()[sessions()["crashed"]["session_id"]], 9)
    wait_for("a crash is noticed", lambda: not alive(sessions()["crashed"]))
    print(as_user(f"{PROGRAM} list --all").stdout)
    check(len(agents()) == 6, "six agents run", str(agents()))
    remember(conversations={label: s["session_id"] for label, s in sessions().items()}, seen=len(starts()))


def same_agents(change, what):
    before, pid = agents(), daemon()["pid"]
    change(pid)
    wait_for(f"after {what} another daemon answers", lambda: healthy() and daemon()["pid"] != pid)
    time.sleep(3)
    check(before and agents() == before, f"{what} kept every agent's process", f"{before}\n{agents()}")
    check(sum(map(alive, sessions().values())) == len(before), "and the app knows them as running", str(sessions()))


def restart():
    same_agents(lambda _: as_user("systemctl --user restart sessionbay"), "a restart")


def crash():
    same_agents(lambda pid: os.kill(pid, 9), "a killed daemon")


def recovered():
    wait_for("the daemon came up by itself", healthy, 90)
    nobody_logged_in()
    old, back = recall(), {"resume", "continue", "codex"}
    wait_for("recovery has finished", lambda: back <= {label for label, s in sessions().items() if alive(s)})
    time.sleep(10)  # long enough for one too many to start
    now = sessions()
    print(as_user(f"{PROGRAM} list --all").stdout)
    check({label for label, s in now.items() if alive(s)} == back, "back are only resume, continue and codex", str(now))
    names = {conversation: label for label, conversation in old["conversations"].items()}
    new = starts()[old["seen"]:]
    check(all(s["conversation"] in names for s in new), "no other conversation was started", str(new))
    check(sorted(names[s["conversation"]] for s in new) == sorted(back), "each conversation was reopened once", str(new))
    told = {names[s["conversation"]]: "The host rebooted" in " ".join(s["args"]) for s in new}
    check(told == {"resume": False, "codex": False, "continue": True}, "only continue was told of the reboot", str(told))
    if not old.get("rebooted"):
        notice = next(" ".join(s["args"]) for s in new if names[s["conversation"]] == "continue")
        check('"helper"' in notice, "it was told which helper ended", notice)
    with open(f"{DATA}/token") as file:
        header = f'header = "X-SessionBay-Token: {file.read().strip()}"\n'
    got = as_user(f"curl -sS --config - http://{daemon()['address']}/api/recovery", input=header).stdout
    listed = set(re.findall(r'"label":\s*"([^"]+)"', got))
    # A crash before the reboot stays one: it goes by the time this container started.
    check(listed == {"ask", "crashed"}, "listed with a Resume button are ask and the earlier crash", got)
    remember(seen=len(starts()), rebooted=True)


class Browser:
    """One browser, logged in or not. It keeps its cookies in a file of the user."""

    def __init__(self, jar):
        self.jar = f"{HOME}/tmp/{jar}"
        links = json.loads(as_user(f"{PROGRAM} login --json").stdout)
        self.code = links["code"]
        self.origin = next(link for link in links["links"] if ".sessionbay.localhost" in link).split("/login")[0]
        self.host = self.origin.split("//")[1]

    def curl(self, path, *more):
        done = as_user(f"curl -sS -o {self.jar}.body -w '%{{http_code}}' -b {self.jar} -c {self.jar} "
                       f"--resolve {self.host}:127.0.0.1 {' '.join(more)} '{self.origin}{path}'", ok=None)
        with open(f"{self.jar}.body") as file:
            return done.stdout, file.read()

    def login(self):
        body = json.dumps({"code": self.code})
        status, text = self.curl("/api/login", "-X POST", f"-H 'Origin: {self.origin}'", "-H 'Content-Type: application/json'", f"-d '{body}'")
        check(status in ("200", "204"), "a browser logs in", status + text)

    def websocket(self, path):
        with open(self.jar) as file:
            cookies = [line.split("\t") for line in file.read().replace("#HttpOnly_", "").splitlines() if line.count("\t") == 6]
        cookie = "; ".join(f"{c[5]}={c[6]}" for c in cookies)
        conn = socket.create_connection(("127.0.0.1", int(self.host.split(":")[1])), 10)
        conn.sendall((f"GET {path} HTTP/1.1\r\nHost: {self.host}\r\nOrigin: {self.origin}\r\nCookie: {cookie}\r\n"
                      "Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n"
                      "Sec-WebSocket-Key: MDEyMzQ1Njc4OWFiY2RlZg==\r\n\r\n").encode())
        head = conn.recv(4096)
        check(b" 101 " in head.split(b"\r\n")[0], "VS Code's WebSocket opens", head[:300])
        return conn


def ended(conn):
    """Whether the other side closes the connection within 3 quiet seconds."""
    conn.settimeout(3)
    try:
        while conn.recv(4096):
            pass
    except TimeoutError:
        return False
    except ConnectionResetError:
        pass
    return True


def user_sockets():
    """Every unix socket with a path that belongs to a process of the user or lies in a shared place."""
    with open("/proc/net/unix") as file:
        paths = {line.split(maxsplit=7)[7].strip() for line in file.readlines()[1:] if len(line.split()) > 7}
    return sorted(p for p in paths if p.startswith("/") and os.path.exists(p) and os.stat(p).st_uid == uid())


def editor():
    browser = Browser("jar")
    check(browser.curl("/vscode/")[0] in ("401", "404"), "without VS Code there is no page")
    done = as_user(f"{PROGRAM} {' '.join(EDITOR_FLAGS)}", ok=None)
    print(done.stdout + done.stderr)
    check(done.returncode == 0, "VS Code is installed")
    status, _ = browser.curl("/vscode/")
    check(status == "401", "VS Code is closed without a login", status)
    browser.login()

    def page():
        status, text = browser.curl("/vscode/")
        return text if status == "200" and "workbench" in text else None

    text = wait_for("VS Code opens after a login", page, 180)
    commit = re.search(r"/vscode/(?:stable-)?([0-9a-f]{40})", text)
    check(commit, "its page names its files", text[:500])
    base = re.search(r'/vscode/(?:stable-)?[0-9a-f]{40}', text).group(0)
    conn = browser.websocket(f"{base}?reconnectionToken=00000000-0000-4000-8000-000000000001&reconnection=false&skipWebSocketFrames=false")

    sockets = user_sockets()
    print("sockets:", *sockets, sep="\n  ")
    inner = [p for p in sockets if os.path.basename(p).startswith("code-")]
    private = f"/run/user/{uid()}/sessionbay-editor"
    check(inner and all(p.startswith(private + "/") for p in inner), "its inner socket is in the private folder", str(sockets))
    check(not glob.glob("/tmp/code-*") and not glob.glob(f"{HOME}/tmp/code-*"), "none is in /tmp or the profile's TMPDIR")
    check(stat.S_IMODE(os.stat(private).st_mode) == 0o700, "that folder is the user's alone")

    def opens(path, user):
        probe = f"import socket; socket.socket(socket.AF_UNIX).connect('{path}')"
        return as_user(f'python3 -c "{probe}"', ok=None, user=user).returncode == 0

    check(opens(inner[0], USER), "its owner can open the inner socket")
    for path in sockets:
        check(not opens(path, OTHER), f"another user cannot open {path}")

    check(not ended(conn), "an idle WebSocket stays open")
    sessionbay("logout")
    check(ended(conn), "logout closes the open WebSocket")
    status, _ = browser.curl("/vscode/")
    check(status == "401", "and the page", status)
    done = sessionbay("doctor", "--no-agents", ok=None)
    print(done.stdout)
    check(done.returncode == 0, "doctor finds no failure with VS Code")
    hosts = set()
    for path in glob.glob(f"{DATA}/editor/**/product.json", recursive=True):
        with open(path) as file:
            hosts |= set(re.findall(r'"webviewContentExternalBaseUrlTemplate":\s*"([^"]+)"', file.read()))
    print("web views load from:", *(hosts or ["not found"]))


def editor_back():
    browser = Browser("jar2")
    browser.login()
    wait_for("VS Code opens after the boot", lambda: browser.curl("/vscode/")[0] == "200")


def tasks(step):
    """A step of tasks.py, as the user."""
    if step == "before_stop":  # the repository stays away this time
        subprocess.run(["systemctl", "disable", "--quiet", os.path.basename(BACK)], check=True)
        os.remove(BACK)
    done = as_user(f"SESSIONBAY_TEST_CONTAINER=1 python3 /opt/test/tasks.py {step}", ok=None)
    print(done.stdout + done.stderr, end="")
    check(done.returncode == 0, f"tasks: {step}")
    if step == "fresh":  # the daemon reads the switch for the ticket board when it starts
        same_agents(lambda _: as_user("systemctl --user restart sessionbay"), "a restart for the ticket board")
    if step == "before_reboot":
        with open(BACK, "w") as file:
            file.write(f"[Unit]\nBefore=user@{uid()}.service\n[Service]\nType=oneshot\n"
                       f"ExecStart=/bin/mv {HOME}/tickets-away.git {HOME}/tickets.git\n[Install]\nWantedBy=multi-user.target\n")
        subprocess.run(["systemctl", "enable", "--quiet", os.path.basename(BACK)], check=True)


def leftovers():
    found = [p for p in (PROGRAM, f"{PROGRAM}.previous", f"{HOME}/.config/systemd/user/sessionbay.service",
                         f"{HOME}/.config/systemd/user/sessionbay-editor.service", f"{DATA}/editor/cli") if os.path.exists(p)]
    for path in (f"{HOME}/.claude/settings.json", f"{HOME}/.codex/hooks.json"):
        if os.path.exists(path):
            with open(path) as file:
                found += [path] if "sessionbay" in file.read() else []
    running = subprocess.run(["pgrep", "-u", USER, "-af", "sessionbay|agent.py|serve-web"], text=True, capture_output=True).stdout
    return found + running.splitlines()


def uninstall():
    done = sessionbay("uninstall", ok=None, input="")
    check(done.returncode != 0 and len(agents()) == 3, "with open sessions and no answer nothing is removed", done.stdout + done.stderr)
    print(sessionbay("uninstall", "--stop-sessions").stdout)
    check(not leftovers(), "no program, unit, hook or process is left", str(leftovers()))
    check(os.path.exists(f"{CONFIG}/config.yaml") and os.path.exists(DATA), "configuration and data are kept")
    as_user("~/new/sessionbay uninstall")
    print(as_user("~/new/sessionbay uninstall --purge", input="no\n", ok=None).stdout)
    check(os.path.exists(f"{CONFIG}/config.yaml"), "a purge that is not confirmed deletes nothing")


def purge(boards=""):
    """*boards* is given if there are ticket boards, which have to survive."""
    install("new")
    check(sessions().keys() >= {"resume", "ask"}, "the next install finds the kept sessions", str(sessions()))
    if boards:
        tasks("kept")
    print(sessionbay("uninstall", "--stop-sessions", "--purge", input="delete\n").stdout)
    check(not leftovers(), "no program, unit, hook or process is left", str(leftovers()))
    left = as_user(f"find {CONFIG} {DATA} -not -type d", ok=None).stdout.splitlines()
    check(not os.path.exists(CONFIG) and os.path.exists(DATA) == bool(boards) and all(p.startswith(f"{BOARDS}/") for p in left),
          "configuration and data are gone" + (", and only the ticket boards are kept" if boards else ""), "\n".join(left))
    if boards:
        tasks("purged")
    check(glob.glob(f"{HOME}/.claude/projects/*/*.jsonl"), "the agents' conversations are kept")


STEPS = {f.__name__: f for f in (prepare, install, doctor, launch, restart, crash, recovered, editor, editor_back, tasks, uninstall, purge)}
STEPS[sys.argv[1]](*sys.argv[2:])
