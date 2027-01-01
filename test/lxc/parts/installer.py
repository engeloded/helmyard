"""Part A: every answer to the installer, on a server that the user reaches over SSH."""
import re

from lab.people import CTRL_C, END, ENTER, INSTALL, PROMPT, RISK, WAY, WHERE, says_status, terminal, typed
from lab.ways import is_closed, is_open, nothing_there

QUESTION = "How will you open SessionBay?"
PUBLIC = "203.0.113.7"  # is reserved for documentation, so it is nobody's


def fresh(world):
    world.server.new_user(world.laptop)
    return world.laptop, world.server


def is_plain(part, server, laptop):
    """As after Enter: it runs, open to nobody, and with no configuration."""
    part.check(server.is_up(), "SessionBay runs")
    part.check(server.config() == "", "there is no configuration", server.config())
    is_closed(part, server, laptop)


def enter(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, (WAY, ENTER))
    part.has(shown.text, QUESTION, "Nothing was changed.", "SessionBay answers only on this machine.", "[status 0]", f"127.0.0.1:7171 {server.address}")
    part.check(shown.link, "it ends with a link", shown.text)
    part.lacks(shown.text, "warning:")
    is_plain(part, server, laptop)


def end_of_input(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, (WAY, END))
    part.has(shown.text, "Nothing was changed.", "[status 0]")
    part.check(shown.link, "it ends with a link", shown.text)
    is_plain(part, server, laptop)


def no_at_the_risk(part, world):
    laptop, server = fresh(world)
    where = [(WHERE, ENTER)] if len(server.addresses()) > 1 else []
    shown = laptop.install(server, (WAY, "1" + ENTER), *where, (RISK, "n" + ENTER))
    part.has(shown.text, f"http://{server.ip}:7171", "not encrypted", "Nothing was changed.", "[status 0]")
    is_plain(part, server, laptop)


def ctrl_c(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, (WAY, CTRL_C))
    part.has(shown.text, "nothing was changed: interrupted", "sessionbay network")
    part.check(not shown.stuck, "one Ctrl-C ends the question", shown.text)
    is_plain(part, server, laptop)
    where = [(WHERE, ENTER)] if len(server.addresses()) > 1 else []
    shown = laptop.ssh(server, says_status("~/.local/bin/sessionbay network"), (WAY, "1" + ENTER), *where, (RISK, CTRL_C))
    part.has(shown.text, "nothing was changed: interrupted", "[status 1]")
    is_plain(part, server, laptop)


def ssh_only(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, (WAY, "2" + ENTER))
    part.has(shown.text, "sessionbay network tunnel'\" | sh -s -- " + server.address, f"ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 {server.address}",
             "To read the script first", "[status 0]")
    is_plain(part, server, laptop)


def another_sessionbay(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, (WAY, "3" + ENTER))
    part.has(shown.text, f"sessionbay servers add {server.address}", "[status 0]")
    is_plain(part, server, laptop)


def no_terminal(part, world):
    laptop, server = fresh(world)
    shown = laptop.terminal([], ("ssh", server.address, says_status(INSTALL)), 120)
    part.lacks(shown.text, QUESTION)
    part.has(shown.text, "is installed", "[status 0]")
    part.check(shown.link, "it ends with a link", shown.text)
    is_plain(part, server, laptop)


def listen(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, args=f"--listen {server.ip}")
    part.lacks(shown.text, QUESTION)
    part.has(shown.text, "not encrypted", f"http://{server.ip}:7171/login#code=", "[status 0]")
    is_open(part, server, laptop)


def listen_elsewhere(part, world):
    """An address that is not there, and what is no address, are refused before anything is installed."""
    laptop, server = fresh(world)
    for address, why in (("192.0.2.9", "does not have the address 192.0.2.9"), ("0.0.0.0", "every address of this machine"), (f"{server.ip}:8080", "without a port")):
        shown = laptop.install(server, args=f"--listen {address}")
        part.has(shown.text, why, "SessionBay was not installed", "[status 1]")
        nothing_there(part, server)


def public(part, world):
    """An address that may be on the internet needs more than a yes."""
    laptop, server = fresh(world)
    server.root(f"ip link add public0 type dummy && ip link set public0 up && ip addr add {PUBLIC}/32 dev public0")
    try:
        shown = laptop.install(server, args=f"--listen {PUBLIC}")
        part.has(shown.text, "is not a private address", "--public", "SessionBay was not installed", "[status 1]")
        nothing_there(part, server)
        shown = laptop.install(server, (WAY, "1" + ENTER), (WHERE, "2" + ENTER), (r"open it all the same: $", "y" + ENTER))
        part.has(shown.text, f"{PUBLIC} (public0), which is not a private address", "WARNING", "Nothing was changed.")
        is_plain(part, server, laptop)
        shown = laptop.ssh(server, says_status(f"~/.local/bin/sessionbay network --listen {PUBLIC} --public"))
        part.has(shown.text, "WARNING", "[status 0]")
        part.check(PUBLIC in server.listens(), "with --public it listens there", server.listens())
    finally:
        server.root("ip link del public0")


def root(part, world):
    _, server = fresh(world)
    done = server.box.root(f"export SESSIONBAY_RELEASES_URL=http://127.0.0.1:8000; {INSTALL}")
    part.check(not done.ok and "do not run this as root" in done.said, "root is refused", done.said)
    part.check(not server.box.there("/root/.local", "/root/.config/sessionbay"), "and nothing is installed for root")


def su(part, world):
    """An administrator who becomes the user with su has no systemd of that user."""
    laptop, server = fresh(world)
    admin = type(server)(server.box, "admin1")
    admin.new_user(laptop)
    server.root("echo 'admin1 ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/e2e && chmod 440 /etc/sudoers.d/e2e")
    try:
        shown = laptop.ssh(admin, "sudo su - me", says_status(INSTALL), (PROMPT, "exit" + ENTER), patience=120)
        part.has(shown.text, "log in as", "SessionBay was not installed", "[status 1]")
        nothing_there(part, server)
    finally:
        server.root("rm -f /etc/sudoers.d/e2e; systemctl stop user@$(id -u admin1); pkill -KILL -u admin1; userdel -rf admin1 2>/dev/null; ! id admin1 >/dev/null 2>&1")


def agents(part, world):
    """Only one agent, or none: the install works, and the doctor names what is missing."""
    laptop, server = fresh(world)
    for missing in (("codex",), ("claude",), ("claude", "codex")):
        server.new_user(laptop)
        server.root("chmod 000 " + " ".join(f"/usr/local/bin/{one}" for one in missing))
        shown = laptop.install(server, (WAY, ENTER), after=[says_status("~/.local/bin/sessionbay doctor --no-agents")])
        has = [one for one in ("claude", "codex") if one not in missing]
        part.check(shown.ends(0) and server.is_up(), f"it installs with {' and '.join(has) or 'no agent'}", shown.text)
        said = shown.said[-2]
        part.need("[status " in said, "the doctor ran to its end", said)
        part.check(all(re.search(rf"{one}.*(not found|not installed|missing)", said, re.I) for one in missing), f"the doctor names what is missing: {', '.join(missing)}", said)
        part.check(all(not re.search(rf"\b{one}\b.*not found", said, re.I) for one in has), "and nothing that is there", said)
        if has:
            part.check(server.launch("one", "--agent", has[0])["agent_exited"] is False, f"a session starts with {has[0]}")


def path(part, world):
    laptop, server = fresh(world)
    shown = laptop.install(server, (WAY, ENTER), after=["sessionbay version"])
    part.has(shown.text, "Your shell does not find sessionbay by its name yet", "command not found")
    line = shown.line("echo 'export PATH=")
    part.need(line, "it prints a line for the profile", shown.text)
    shown = laptop.ssh(server, "~/.local/bin/sessionbay version", line)
    part.has(shown.text, re.compile(r"^sessionbay 1\.0\.0 ", re.M))
    shown = laptop.ssh(server, "sessionbay version", says_status(INSTALL))
    part.has(shown.text, re.compile(r"^sessionbay 1\.0\.0 ", re.M))
    part.lacks(shown.text, "Your shell does not find", "command not found", QUESTION)


def console(part, world):
    """A login at the machine's own console: there is no SSH connection to take an address from."""
    laptop, server = fresh(world)
    shown = terminal(server.box.root, typed([says_status(INSTALL), (WAY, "2" + ENTER)]), ("login", "-f", "me"), 120)
    part.log("the console", shown.text)
    part.has(shown.text, QUESTION, f"me@{server.box.name}", "use the name or address that you give to ssh", "[status 0]")
    is_plain(part, server, laptop)


CASES = {"enter": enter, "end-of-input": end_of_input, "no-at-the-risk": no_at_the_risk, "ctrl-c": ctrl_c, "ssh-only": ssh_only,
         "another-sessionbay": another_sessionbay, "no-terminal": no_terminal, "listen": listen, "listen-elsewhere": listen_elsewhere, "public": public,
         "root": root, "su": su, "agents": agents, "path": path, "console": console}


def run(part, world):
    part.each(CASES, world)
