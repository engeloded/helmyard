"""Part E: what stays when the user logs out for the last time, with linger and without it."""
import time

from lab.people import ENTER, WAY, says_status

REFUSES = """polkit.addRule(function(action, subject) {
    if (action.id == "org.freedesktop.login1.set-self-linger" || action.id == "org.freedesktop.login1.set-user-linger") { return polkit.Result.NO; }
});
"""
RULE = "/etc/polkit-1/rules.d/00-e2e.rules"
GRACE = 20  # systemd ends the user's programs 10 seconds after the last logout


def logins(server):
    """The user's logins. The user manager itself is one of the sessions too, on newer systems."""
    out = server.root("loginctl list-sessions --no-legend --no-pager")
    return [line for line in out.splitlines() if "me" in line.split() and "manager" not in line]


def nobody_is_in(server):
    return not logins(server)


def last_logout(part, server):
    part.soon("nobody is logged in any more", lambda: nobody_is_in(server), 30)
    time.sleep(GRACE)


def work(part, world):
    """The user logs in, starts sessions and logs out."""
    server = world.server
    shown = world.laptop.ssh(server, *[says_status(f"~/.local/bin/sessionbay launch --label {name} --agent {name} --cwd ~") for name in ("claude", "codex")],
                             (r"[$#] $", "sleep 4" + ENTER), "~/.local/bin/sessionbay list")
    part.need(shown.text.count("[status 0]") == 2 and shown.text.count("running") >= 2, "two sessions are started over SSH", shown.text)


def survives(part, world, what):
    server = world.server
    work(part, world)
    pid, agents = server.pid(), server.agents()
    part.need(pid != "0" and len(agents) == 2, "SessionBay and both agents run", agents)
    with server.is_in(world.laptop):
        part.soon("somebody who is logged in is seen", lambda: logins(server), 20)
    last_logout(part, server)
    part.check(server.pid() == pid and server.is_up(), f"{what}, SessionBay goes on after the last logout", server.pid())
    part.check(server.agents() == agents, "and so do both agents, the same ones", server.agents())


def linger(part, world):
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    shown = laptop.install(server, (WAY, ENTER))
    part.need(shown.ends(0), "it is installed", shown.text)
    part.lacks(shown.text, "linger could not be turned on")
    part.check(server.lingers(), "the installer turned linger on")
    survives(part, world, "with linger")


def refused(part, world):
    """An administrator does not let users keep programs. What the installer says of that has to be true."""
    laptop, server = world.laptop, world.server
    server.new_user(laptop)
    server.box.put(RULE, REFUSES)
    server.root("systemctl restart polkit; echo 'me ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/e2e; chmod 440 /etc/sudoers.d/e2e")
    try:
        shown = laptop.install(server, (WAY, ENTER), after=[says_status("~/.local/bin/sessionbay doctor --no-agents")])
        part.has(shown.text, "warning: linger could not be turned on", "sessions stop when you log out of this machine")
        part.check("linger" in shown.said[-2] and "off:" in shown.said[-2], "the doctor warns too", shown.said[-2])
        mend = shown.line("sudo loginctl enable-linger")
        part.need(mend, "it prints the command that mends it", shown.text)
        part.check(not server.lingers(), "linger is off")
        # Another login meanwhile keeps all of it.
        work(part, world)
        last_logout(part, server)
        part.check(not server.is_up() and not server.listens(), "without linger SessionBay ends with the last logout, as it was said", server.listens())
        part.check(not server.agents(), "and so do its sessions", server.agents())
        shown = laptop.ssh(server, "sleep 8", "~/.local/bin/sessionbay list --all", says_status(mend))
        part.check("claude" in shown.text and "codex" in shown.text, "the next login starts SessionBay, which still knows the sessions", shown.text)
        part.check(shown.ends(0), "the printed command, pasted, ends well", shown.text)
        part.check(server.lingers(), "linger is on")
        for one in server.sessions().values():
            server.told(f"~/.local/bin/sessionbay stop {one['id']}")
        part.soon("the sessions of before are ended", lambda: not server.agents(), 20)
        survives(part, world, "with the printed command")
    finally:
        server.root(f"rm -f {RULE} /etc/sudoers.d/e2e; systemctl restart polkit")


CASES = {"linger": linger, "refused": refused}


def run(part, world):
    part.each(CASES, world)
