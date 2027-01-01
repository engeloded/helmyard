"""Part D: a second server. The browser is at the main one, which reaches the other over SSH."""
import re
import shlex

from lab.people import CTRL_C, ENTER, WAY, failed, says_status
from lab.ways import login_link, opened

CHANGE = r"Change it\? \[y/N\] $"
ONLINE = re.compile(r"\bonline\b")


def lets_in(main, other):
    """The user's own SSH from the main one to the other, which "servers add" starts with."""
    main.told("mkdir -pm 700 ~/.ssh && { [ -e ~/.ssh/id_ed25519 ] || ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/id_ed25519; } && echo 'StrictHostKeyChecking accept-new' >~/.ssh/config && rm -f ~/.ssh/known_hosts*")
    other.told("cat >>~/.ssh/authorized_keys", stdin=main.told("cat ~/.ssh/id_ed25519.pub"))


def keys(other):
    return other.peers()


def key_files(main):
    """The files of the main one's own keys for its servers."""
    return main.told("if [ -d ~/.local/share/sessionbay/servers ]; then find ~/.local/share/sessionbay/servers -type f; fi").split()


def is_online(main):
    return ONLINE.search(main.sessionbay("servers"))


def add(main, other, *answers):
    return main_types(main, says_status(f"~/.local/bin/sessionbay servers add {other.address}"), *answers)


def main_types(main, *steps):
    return main.laptop.ssh(main, *steps, patience=90)


def nowhere(part, world):
    """The other one has no SessionBay yet, and then one that does not run."""
    main, other = world.servers
    main.laptop = world.laptop
    shown = opened(part, world, main)
    world.main_link = shown.link
    other.new_user(world.laptop)
    lets_in(main, other)
    shown = add(main, other)
    part.has(shown.text, "SessionBay is not installed there", "install.sh | sh", "[status 1]")
    part.check(not keys(other), "nothing was changed there")
    shown = world.laptop.install(other, (WAY, ENTER))
    part.need(shown.ends(0), "the other one is installed", shown.text)
    other.told("systemctl --user stop sessionbay")
    shown = add(main, other)
    part.has(shown.text, "installed there but not running", "systemctl --user start sessionbay", "[status 1]")
    part.check(not keys(other), "nothing was changed there")
    other.told("systemctl --user start sessionbay")
    part.soon("the other one runs again", other.is_up, 20)


def ready(part, world):
    """Alone, a case has to make what the ones before it leave."""
    main, other = world.servers
    main.laptop = world.laptop
    if not main.is_installed() or not other.is_installed():
        nowhere(part, world)


def no(part, world):
    ready(part, world)
    main, other = world.servers
    for answer, what in (("n" + ENTER, "n"), (ENTER, "Enter"), (CTRL_C, "Ctrl-C")):
        shown = add(main, other, (CHANGE, answer))
        part.check("nothing was changed" in shown.text and shown.ends(1), f"{what} changes nothing, and it says so", shown.text)
    part.check(not keys(other), "there is no key there")
    part.check("No servers." in main.sessionbay("servers"), "there is no server here")


def connected(part, world):
    ready(part, world)
    main, other = world.servers
    if is_online(main):
        return None
    shown = add(main, other, (CHANGE, "y" + ENTER))
    part.need("is connected." in shown.text and shown.ends(0), "with y it is connected", shown.text)
    part.soon("sessionbay servers says online", lambda: is_online(main), 20)
    return shown


def yes(part, world):
    main, other = world.servers
    shown = connected(part, world)
    if not shown:
        part.skip("the printed hook commands", "the server was connected already")
        return
    key = keys(other)
    part.check(len(key) == 1 and key[0].startswith("restrict,command="), "one key is there, for the bridge alone", key)
    part.need("cannot say" in main.sessionbay("servers"), "sessionbay servers says that hooks are missing")
    commands = [line.strip() for line in shown.text.splitlines() if line.strip().startswith("ssh -t ")]
    part.need(len(commands) == 2, "it prints the commands for the hooks of both agents", shown.text)
    for command in commands:
        done = main_types(main, says_status(command), *([(r"\[[yY]/[nN]\] $", "y" + ENTER)] if "approve" in command else []))
        part.check(done.ends(0), f"the printed command for {command.split()[-1].strip(chr(34) + chr(39))} works, pasted unchanged", done.text)
    said = main.sessionbay("servers")
    part.check("cannot say" not in said, "sessionbay servers misses no hooks any more", said)
    said = other.sessionbay("hooks status")
    part.check("settings.json: installed" in said and "hooks.json: installed, approved" in said, "the hooks of both agents are there, and Codex's are approved", said)


def in_the_browser(part, world, *steps):
    """Opens Overview of the main one, with a login the first time."""
    main = world.servers[0]
    if not getattr(world, "is_in", False):
        got = world.laptop.login("main", login_link(world.laptop, main), ["sleep", 2], ["url"])
        part.need(not failed(got), "the browser logs in to the main one", failed(got))
        if "/setup" in got[-1]:
            got = world.laptop.browse("main", ["open", f"http://{main.ip}:7171/setup"], ["click", "Skip the setup"], ["gone", "Skip the setup", 30], ["sleep", 1])
            part.need(not failed(got), "the setup can be skipped", failed(got))
        world.is_in = True
    return world.laptop.browse("main", ["open", f"http://{main.ip}:7171/"], ["wait", "Session list", 30], *steps)


def ui(part, world):
    """Enrolls and removes a real SSH peer from Settings, with one declined offer first."""
    ready(part, world)
    main, other = world.servers
    part.need("No servers." in main.sessionbay("servers") and not keys(other), "neither guest has a linked peer yet")
    # This lab uses plain HTTP, so OpenSSH must already authenticate without browser prompts.
    main.told(f"ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new -- {shlex.quote(other.address)} true")
    before = other.keys()
    name = "browser-peer"
    where = ["open", f"http://{main.ip}:7171/settings/servers"]
    preview = (where, ["click", "Add server"], ["type", "SSH address", other.address],
               ["type", "Display name (optional)", name], ["click", "Connect over SSH"],
               ["wait", "Install key and add server", 30], ["text"])

    got = in_the_browser(part, world, *preview, ["click", "Cancel"], ["gone", "Install key and add server"])
    part.need(not failed(got), "the user can decline the SSH key offer in Settings", failed(got))
    part.check(other.keys() == before and not key_files(main) and "No servers." in main.sessionbay("servers"),
               "declining leaves the real SSH authorization, key directory and server list untouched")

    try:
        got = in_the_browser(part, world, *preview, ["click", "Install key and add server"],
                             ["gone", "Install key and add server", 30], ["wait", f"{name} was added", 10])
        part.need(not failed(got), "Settings can finish enrollment", failed(got))
        part.soon("the browser-enrolled peer is online over SSH", lambda: is_online(main), 20)
        shown, added = got[-4], keys(other)
        part.check(f"{other.home}/.ssh/authorized_keys" in shown and len(added) == 1 and added[0] in shown,
                   "Settings presented the exact restricted line and path used by the remote SSH server")
        part.check(len(key_files(main)) == 1, "the hub created one dedicated SSH key")

        got = in_the_browser(part, world, where, ["click", f"Remove {name}"], ["click", "Remove"], ["wait", "No servers yet", 30])
        part.need(not failed(got), "Settings can remove the browser-enrolled peer", failed(got))
        part.soon("the approved line is gone and the original remote keys remain", lambda: other.keys() == before, 10)
        part.check(not key_files(main), "the hub removed the dedicated key")
    finally:
        if name in main.sessionbay("servers"):
            main.sessionbay(f"servers remove {name}")


def question(part, world):
    connected(part, world)
    main, other = world.servers
    if "not installed" in other.sessionbay("hooks status"):  # this case is made alone
        other.sessionbay("hooks install")
    session = other.launch("asks", "--agent", "claude")
    name = other.box.name
    got = in_the_browser(part, world, ["click", "Session list"], ["wait", "Session history", 30], ["wait", "asks", 30], ["text"])
    part.check(not failed(got) and name in got[-1], "the main server's session list shows the session with its server's name", failed(got) or got)
    # What a person types into the agent's terminal. The session's own command to attach has the tmux to use.
    tmux, _, _ = session["attach_command"].partition(" attach")
    done = other.look(f"{tmux} send-keys -t {session['tmux_session']} ask Enter")
    part.need(done.ok, "the agent is asked to need a permission", done.said)
    got = in_the_browser(part, world, ["wait", "needs your permission", 30])
    part.check(not failed(got), "Overview of the main one shows its question", failed(got) or got)
    got = in_the_browser(part, world, ["click-start", "Notifications"], ["wait", "Open session", 10], ["text"])
    listed = "" if failed(got) else got[-1].partition("Clear all")[2] or got[-1][got[-1].index("Open session") - 400:]
    part.check(not failed(got) and "permission" in listed.lower() and name in listed, "the bell of the main one has it, with the server's name", failed(got) or got)


def other_reboot(part, world):
    connected(part, world)
    main, other = world.servers
    in_the_browser(part, world)
    name = other.box.name
    other.box.stop()
    part.soon("sessionbay servers says that it is offline", lambda: "offline" in main.sessionbay("servers"), 60)
    got = in_the_browser(part, world, ["wait", f"{name} is offline", 30], ["wait", "Last seen", 5], ["wait", "Try again", 5], ["text"])
    part.check(not failed(got), "the page names the server that is away, since when, and offers to try again", failed(got))
    other.box.start()
    part.soon("it is online again by itself", lambda: is_online(main), 120)
    got = in_the_browser(part, world, ["gone", f"{name} is offline", 30], ["text"])
    part.check(not failed(got), "and the page says nothing of it any more", failed(got))


def main_reboot(part, world):
    connected(part, world)
    main, _ = world.servers
    in_the_browser(part, world)
    main.reboot()
    part.soon("the main one is there by itself", lambda: world.laptop.reaches(main), 90)
    part.soon("and has the other one online", lambda: is_online(main), 60)
    got = in_the_browser(part, world, ["url"])
    part.check(not failed(got) and "/login" not in got[-1], "its browser is still logged in", failed(got) or got)


def remove_here(part, world):
    connected(part, world)
    main, other = world.servers
    name = other.box.name
    part.need(keys(other) and key_files(main), "both ends have the key before")
    shown = main_types(main, says_status(f"~/.local/bin/sessionbay servers remove {name}"))
    part.has(shown.text, f"{name} was removed, and its key here deleted.", "[status 0]")
    part.soon("its line is out of authorized_keys there", lambda: not keys(other), 10)
    part.check("No servers." in main.sessionbay("servers"), "there is no server any more")
    part.check(not key_files(main), "and no key", key_files(main))


def remove_there(part, world):
    connected(part, world)
    main, other = world.servers
    name = re.sub(r"[^0-9A-Za-z._-]+", "-", main.box.name)
    part.need(keys(other), "the key is there before")
    shown = world.laptop.ssh(other, "~/.local/bin/sessionbay peers", says_status(f"~/.local/bin/sessionbay peers remove {name}"))
    part.has(shown.text, f"{name} can no longer use this SessionBay.", "[status 0]")
    part.check(not keys(other), "its line is out of authorized_keys")
    part.soon("the main one says that it is refused", lambda: "attention" in main.sessionbay("servers"), 60)
    said = main.sessionbay("servers")
    part.check("refused" in said or "key" in said, "and why", said)


CASES = {"nowhere": nowhere, "no": no, "ui": ui, "yes": yes, "question": question, "other-reboot": other_reboot, "main-reboot": main_reboot, "remove-here": remove_here,
         "remove-there": remove_there}


def run(part, world):
    part.each(CASES, world)
