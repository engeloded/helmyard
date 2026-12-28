"""Part F: from the published release to this one, a release that does not start, and the uninstall."""
import re
import time

from lab import release
from lab.people import ENTER, WAY, failed, says_status
from lab.ways import installed, is_closed, login_link, opened

QUESTION = "How will you open Helmyard?"
ARCHIVE = f"/opt/test/published/{release.ARCHIVE.format(release.PUBLISHED)}"
UPDATES = "/opt/test/releases/latest"


def from_published(part, world, config=""):
    """A new user of the published release, installed from its archive."""
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    if config:
        server.look("mkdir -p ~/.config/helmyard && cat >~/.config/helmyard/config.yaml", stdin=config)
    shown = laptop.ssh(server, f"mkdir old && tar xzf {ARCHIVE} -C old --strip-components 1", says_status("old/install.sh"), patience=120)
    part.need(shown.ends(0) and server.is_up() and f"helmyard {release.PUBLISHED} " in server.helmyard("version").out, f"{release.PUBLISHED} is installed and runs", shown.text)
    return laptop, server


def to_this(part, laptop, server):
    config, sessions, agents = server.config(), server.sessions(), server.agents()
    shown = laptop.install(server)
    part.need(shown.ends(0) and f"helmyard {release.THIS} " in server.helmyard("version").out, "the one line upgrades it", shown.text)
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
        laptop.box.root("systemctl stop for-now")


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
        shown = laptop.ssh(server, says_status("~/.local/bin/helmyard update --yes"), patience=200)
        part.has(shown.text, f"{release.THIS} is back")
        part.check(not shown.ends(0), "the update says that it failed", shown.text)
        part.soon("Helmyard answers again at its address", lambda: laptop.reaches(server), 60)
        part.check(f"helmyard {release.THIS} " in server.helmyard("version").out, "it is the release of before", server.helmyard("version").said)
        part.check(server.agents() == agents and "kept" in server.sessions(), "the session goes on", server.sessions())
        part.check(server.config() == config, "the configuration is as it was", server.config())
    finally:
        server.root(f"echo {release.THIS} >{UPDATES}")


def files(server):
    """All of the user's files but those of the agents, the shell and ssh itself."""
    skip = r"^\./(\.claude/(projects|sessions)|\.codex/sessions|starts\.jsonl|\.bash_history|\.cache|\.ssh/known_hosts|\.sudo_as)"
    return set(server.look(f"cd ~ && find . -type f | grep -Ev '{skip}' | sort").out.split())


def gone(part, server, before, purge=True):
    left = files(server) - before
    part.check(not left, "no file is left" + ("" if purge else " but the configuration and the data"), left)
    keys = server.look("cat ~/.ssh/authorized_keys").out
    part.check("helmyard-peer" not in keys, "no key of another Helmyard is left", keys)
    for name in ("/home/me/claude-home/settings.json", "/home/me/.claude/settings.json", "/home/me/.codex/hooks.json"):
        part.check("helmyard" not in server.box.root(f"cat {name} 2>/dev/null").out, f"no hook is left in {name.removeprefix('/home/me/')}")
    part.check(not server.listens(), "nothing listens", server.listens())
    running = server.box.root("ps -u me -o args= | grep -E 'helmyard|/opt/test/(asking|agent)' | grep -v grep").out
    part.check(not running, "nothing of it runs", running)
    socket = server.box.root("find /run/user/$(id -u me) /tmp -name '*helmyard*' 2>/dev/null").out
    part.check(not socket, "no socket is left", socket)


def uninstall(part, laptop, server, purge=True):
    steps = [(r"Stop them\? No cancels\. \[y/N\] $", "y" + ENTER)] if any(one["state"] == "running" for one in server.sessions().values()) else []
    steps.append((r"Turn it off\? \[y/N\] $", "y" + ENTER))
    if purge:
        steps.append((r"delete.*: $", "delete" + ENTER))
    shown = laptop.ssh(server, says_status("~/.local/bin/helmyard uninstall" + (" --purge" if purge else "")), *steps, patience=90)
    part.check(shown.ends(0) and "Helmyard is uninstalled." in shown.text, "the uninstall ends well", shown.text)
    return shown


def removed_after_direct(part, world):
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    server.look("mkdir -p ~/claude-home; echo 'export CLAUDE_CONFIG_DIR=$HOME/claude-home' >>~/.profile")
    before = files(server)
    shown = laptop.install(server, args=f"--hooks --listen {server.ip}")
    part.need(shown.ends(0) and laptop.reaches(server), "it is installed with hooks and open", shown.text)
    part.check("helmyard" in server.look("cat ~/claude-home/settings.json").out, "the hooks are in the folder that the profile names")
    server.launch("open", "--agent", "claude")
    uninstall(part, laptop, server, purge=False)
    left = {one for one in files(server) - before if not re.match(r"\./(\.config/helmyard|\.local/share/helmyard)/", one)}
    part.check(not left, "no file is left but the configuration and the data", left)
    part.check(not laptop.reaches(server), "the address does not answer any more")
    shown = laptop.install(server)
    part.check(shown.ends(0) and QUESTION not in shown.text and laptop.reaches(server), "a new install finds the kept configuration and asks nothing", shown.text)
    uninstall(part, laptop, server)
    gone(part, server, before)
    part.check(not server.box.root("test -e /var/lib/systemd/linger/me").ok, "linger is off again")


def removed_after_tunnel(part, world):
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    before = files(server)
    laptop.install(server, (WAY, "2" + ENTER))
    part.need(server.is_up(), "it is installed")
    laptop.look(f"ssh {server.address} 'PATH=~/.local/bin:$PATH helmyard network tunnel' >/dev/null")
    uninstall(part, laptop, server)
    gone(part, server, before)


def removed_after_peer(part, world):
    """The uninstall of a server that another Helmyard uses. Its key is all that matters here."""
    laptop, server = world.laptop, world.server
    installed(part, world)
    key = 'restrict,command="/home/me/.local/bin/helmyard bridge --peer 0123456789abcdef" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBUcqbRVBPCrdM5hXAlC7lbhuSuBwKYzBt2ZDVtqgLK4 helmyard-peer 0123456789abcdef main1'
    server.look("cat >>~/.ssh/authorized_keys", stdin=key + "\n")
    part.check("main1" in server.helmyard("peers").out, "helmyard peers knows the other one", server.helmyard("peers").said)
    shown = uninstall(part, laptop, server)
    time.sleep(1)
    keys = server.look("cat ~/.ssh/authorized_keys").out
    part.check("helmyard-peer" not in keys and keys.strip(), "the key of the other Helmyard is taken out, and the user's own stays", keys)
    part.check("authorized_keys: the lines that let other Helmyards in: main1" in shown.text, "the uninstall names it", shown.text)


CASES = {"upgrade": upgrade, "only-listen": only_listen, "open-before": open_before, "goes-back": goes_back, "removed-after-direct": removed_after_direct,
         "removed-after-tunnel": removed_after_tunnel, "removed-after-peer": removed_after_peer}


def run(part, world):
    part.each(CASES, world)
