"""Part F: from the published release to this one, a release that does not start, and the uninstall."""
import re
import time

from lab import release
from lab.people import ENTER, WAY, failed, says_status
from lab.proxmox import Broken
from lab.ways import installed, is_closed, login_link, opened

QUESTION = "How will you open SessionBay?"
ARCHIVE = f"/opt/test/published/{release.ARCHIVE.format(release.PUBLISHED)}"
UPDATES = "/opt/test/releases/latest"


def from_published(part, world, config=""):
    """A new user of the published release, installed from its archive."""
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    if config:
        server.told("mkdir -p ~/.config/sessionbay && cat >~/.config/sessionbay/config.yaml", stdin=config)
    shown = laptop.ssh(server, f"mkdir old && tar xzf {ARCHIVE} -C old --strip-components 1", says_status("old/install.sh"), patience=120)
    part.need(shown.ends(0) and server.is_up() and f"sessionbay {release.PUBLISHED} " in server.sessionbay("version"), f"{release.PUBLISHED} is installed and runs", shown.text)
    return laptop, server


def to_this(part, laptop, server):
    config, sessions, agents = server.config(), server.sessions(), server.agents()
    shown = laptop.install(server)
    part.need(shown.ends(0) and f"sessionbay {release.THIS} " in server.sessionbay("version"), "the one line upgrades it", shown.text)
    part.lacks(shown.text, QUESTION)
    part.check(server.config() == config, "the configuration is as it was", server.config())
    part.check(server.agents() == agents, "every agent runs on, the same one", server.agents())
    now = server.sessions()
    part.check({name: one["id"] for name, one in now.items()} == {name: one["id"] for name, one in sessions.items()}, "the sessions are there", now)


def no_setup(part, laptop, server, profile):
    """A browser logs in from the server itself, through a tunnel as before the upgrade."""
    link = login_link(laptop, server)
    port = re.search(r":(\d+)/", link).group(1)
    laptop.box.must(f"systemd-run --quiet --unit=for-now -p User={laptop.me} ssh -N -o ExitOnForwardFailure=yes -L {port}:127.0.0.1:{port} {server.address}; sleep 3")
    try:
        got = laptop.login(profile, link, ["sleep", 3], ["url"])
        part.check(not failed(got) and "/login" not in got[-1] and "/setup" not in got[-1], "a browser logs in and gets no setup", failed(got) or got)
    finally:
        laptop.box.must("systemctl stop for-now", fine=(0, 5))


def upgrade(part, world):
    laptop, server = from_published(part, world, "default_agent: claude\npermissions: ask\n")
    server.launch("kept", "--agent", "claude")
    server.launch("second", "--agent", "codex")
    to_this(part, laptop, server)
    no_setup(part, laptop, server, "upgrade")
    is_closed(part, server, laptop)


def only_listen(part, world):
    """A user of the published release who had set the address and nothing else had no setup there, and gets none now."""
    laptop, server = from_published(part, world, "listen: 127.0.0.1:7171\n")
    to_this(part, laptop, server)
    no_setup(part, laptop, server, "only-listen")


def open_before(part, world):
    laptop, server = world.laptop, world.server
    laptop, server = from_published(part, world, f'listen: "{server.ip}:7171"\n')
    part.check(laptop.reaches(server), "the published release is open at the address")
    to_this(part, laptop, server)
    part.check(laptop.reaches(server), "and so is this one")


def goes_back(part, world):
    laptop, server = world.laptop, world.server
    opened(part, world)
    server.launch("kept", "--agent", "claude")
    agents, config = server.agents(), server.config()
    server.root(f"echo {release.NOT_STARTING} >{UPDATES}")
    try:
        shown = laptop.ssh(server, says_status("~/.local/bin/sessionbay update --yes"), patience=200)
        part.has(shown.text, f"{release.THIS} is back")
        part.check(not shown.ends(0), "the update says that it failed", shown.text)
        part.soon("SessionBay answers again at its address", lambda: laptop.reaches(server), 60)
        part.check(f"sessionbay {release.THIS} " in server.sessionbay("version"), "it is the release of before", server.sessionbay("version"))
        part.check(server.agents() == agents and "kept" in server.sessions(), "the session goes on", server.sessions())
        part.check(server.config() == config, "the configuration is as it was", server.config())
    finally:
        server.root(f"echo {release.THIS} >{UPDATES}")


def files(server):
    """All of the user's files but those of the agents, the shell and ssh itself."""
    skip = r"\./(\.claude/(projects|sessions)|\.codex/sessions|starts\.jsonl|\.bash_history|\.cache|\.ssh/known_hosts|\.sudo_as)"
    found = server.told("cd ~ && find . -ignore_readdir_race -type f").split()
    if "./.ssh/authorized_keys" not in found:
        raise Broken(f"not all files are seen: {found}")
    return {one for one in found if not re.match(skip, one)}


HOOKS = ("claude-home/settings.json", ".claude/settings.json", ".codex/hooks.json")


def hooks(server):
    """The files that SessionBay has hooks in."""
    return [one for one in HOOKS if "sessionbay" in server.box.text_of(f"{server.home}/{one}")]


def running(server):
    return [line for line in server.programs() if re.search(r"sessionbay|/opt/test/(asking|agent)", line)]


def sockets(server):
    return server.root("for one in /run/user/$(id -u me) /tmp; do if [ -d $one ]; then find $one -ignore_readdir_race -name '*sessionbay*'; fi; done").split()


def is_seen(part, server):
    """What gone() looks for is found while SessionBay is installed and runs."""
    part.need(server.listens() and running(server) and sockets(server), "what listens, runs and has a socket is seen before", [server.listens(), running(server), sockets(server)])


def gone(part, server, before, purge=True):
    left = files(server) - before
    part.check(not left, "no file is left" + ("" if purge else " but the configuration and the data"), left)
    part.check(not server.peers(), "no key of another SessionBay is left", server.peers())
    part.check(not hooks(server), "no hook is left", hooks(server))
    part.check(not server.listens(), "nothing listens", server.listens())
    part.check(not running(server), "nothing of it runs", running(server))
    part.check(not sockets(server), "no socket is left", sockets(server))


def uninstall(part, laptop, server, purge=True):
    steps = [(r"Stop them\? No cancels\. \[y/N\] $", "y" + ENTER)] if any(one["state"] == "running" for one in server.sessions().values()) else []
    steps.append((r"Turn it off\? \[y/N\] $", "y" + ENTER))
    if purge:
        steps.append((r"delete.*: $", "delete" + ENTER))
    shown = laptop.ssh(server, says_status("~/.local/bin/sessionbay uninstall" + (" --purge" if purge else "")), *steps, patience=90)
    part.check(shown.ends(0) and "SessionBay is uninstalled." in shown.text, "the uninstall ends well", shown.text)
    return shown


def removed_after_direct(part, world):
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    server.told("mkdir -p ~/claude-home && echo 'export CLAUDE_CONFIG_DIR=$HOME/claude-home' >>~/.profile")
    before = files(server)
    shown = laptop.install(server, args=f"--hooks --listen {server.ip}")
    part.need(shown.ends(0) and laptop.reaches(server), "it is installed with hooks and open", shown.text)
    part.need(hooks(server) == ["claude-home/settings.json", ".codex/hooks.json"], "the hooks are in the folder that the profile names, and Codex's in its own", hooks(server))
    server.launch("open", "--agent", "claude")
    uninstall(part, laptop, server, purge=False)
    left = {one for one in files(server) - before if not re.match(r"\./(\.config/sessionbay|\.local/share/sessionbay)/", one)}
    part.check(not left, "no file is left but the configuration and the data", left)
    part.check(not hooks(server), "no hook is left", hooks(server))
    part.check(laptop.is_shut_out(server), "the address does not answer any more")
    shown = laptop.install(server)
    part.check(shown.ends(0) and QUESTION not in shown.text and laptop.reaches(server), "a new install finds the kept configuration and asks nothing", shown.text)
    is_seen(part, server)
    part.need(server.lingers(), "linger is on before")
    uninstall(part, laptop, server)
    gone(part, server, before)
    part.check(not server.lingers(), "linger is off again")


def removed_after_tunnel(part, world):
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    before = files(server)
    laptop.install(server, (WAY, "2" + ENTER))
    part.need(server.is_up(), "it is installed")
    is_seen(part, server)
    laptop.told(f"ssh {server.address} 'PATH=~/.local/bin:$PATH sessionbay network tunnel' >/dev/null")
    uninstall(part, laptop, server)
    gone(part, server, before)


def removed_after_peer(part, world):
    """The uninstall of a server that another SessionBay uses. Its key is all that matters here."""
    laptop, server = world.laptop, world.server
    installed(part, world)
    key = 'restrict,command="/home/me/.local/bin/sessionbay bridge --peer 0123456789abcdef" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBUcqbRVBPCrdM5hXAlC7lbhuSuBwKYzBt2ZDVtqgLK4 sessionbay-peer 0123456789abcdef main1'
    login = " ".join(key.split(" ")[-5:-3]) + " sessionbay-peer fedcba9876543210 laptop"
    server.told("cat >>~/.ssh/authorized_keys", stdin=f"{key}\n{login}\n")
    part.need("main1" in server.sessionbay("peers") and server.peers(), "sessionbay peers knows the other one", server.sessionbay("peers"))
    shown = uninstall(part, laptop, server)
    time.sleep(1)
    keys = server.keys()
    part.check(key not in keys and login in keys, "the line of the other SessionBay is taken out, and a login with the same mark stays", keys)
    part.check(any("sessionbay-peer" not in line for line in keys), "the user's own key stays", keys)
    part.check(re.search(r"Removed from \S+/authorized_keys: the lines that let other SessionBays in: main1", shown.text), "the uninstall names what it took out", shown.text)
    part.check(re.search(r"Left in \S+/authorized_keys, as this SessionBay did not make them: laptop \(fedcba9876543210\): it has no restrict", shown.text), "and what it left, with the reason", shown.text)


CASES = {"upgrade": upgrade, "only-listen": only_listen, "open-before": open_before, "goes-back": goes_back, "removed-after-direct": removed_after_direct,
         "removed-after-tunnel": removed_after_tunnel, "removed-after-peer": removed_after_peer}


def run(part, world):
    part.each(CASES, world)
