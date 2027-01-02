"""Part C: the SSH tunnel that stays, as a service of the laptop's user."""
import secrets

from lab.people import ENTER, failed, says_status
from lab.proxmox import Broken
from lab.ways import installed, is_closed, through_ssh

TYPED = secrets.token_hex(8)  # made up for this run: what the user types for the key or for the login
UNITS = "for one in ~/.config/systemd/user/sessionbay-tunnel-*; do if [ -e $one ]; then echo $one; fi; done"
QUIET = 75  # seconds without a network: ssh notices after 45


def units(laptop):
    return laptop.told(UNITS).split()


def through(laptop, port=7171):
    """Whether something answers at the port of the laptop as SessionBay does to a name it does not know."""
    return laptop.asks(f"http://127.0.0.1:{port}/api/healthz") != "000"


def leave(laptop):
    """Takes every tunnel of an earlier case away."""
    laptop.told("for u in ~/.config/systemd/user/sessionbay-tunnel-*; do if [ -e $u ]; then systemctl --user disable --now $(basename $u); rm -f $u; fi; done; systemctl --user daemon-reload && systemctl --user reset-failed")
    if units(laptop) or laptop.runs("ssh"):
        raise Broken("a tunnel of an earlier case cannot be taken away")


def is_in(part, laptop, profile, link, what):
    """The browser that logged in through the tunnel opens the page again and needs no login."""
    got = laptop.browse(profile, ["open", link.split("/login")[0] + "/"], ["gone", "Loading", 20], ["sleep", 3], ["url"], ["text"])
    part.check(not failed(got) and "/login" not in got[3] and "SessionBay" in got[4], what, failed(got) or got)


def make(part, laptop, server, port=7171, **more):
    """Pastes the printed command on the laptop, and opens the link that it ends with."""
    printed = through_ssh(part, laptop, server, **more)
    shown = laptop.paste(says_status(printed.lasting))
    part.need(shown.link and shown.ends(0), "the printed command, pasted unchanged, makes the tunnel and ends with a link", shown.text)
    part.check(f".sessionbay.localhost:{port}/" in shown.link, f"the link has port {port} of the laptop", shown.link)
    shown.command = printed.lasting
    return shown


def logs_in(part, laptop, profile, link):
    got = laptop.login(profile, link, ["sleep", 2], ["url"])
    part.check(not failed(got) and "/login" not in got[-1], "the link logs the browser in", failed(got) or got)


def link(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    shown = make(part, laptop, server)
    logs_in(part, laptop, "tunnel", shown.link)
    is_closed(part, server, laptop)
    part.check(len(units(laptop)) == 1, "there is one service", units(laptop))
    verify = laptop.look(f"systemd-analyze verify --user {units(laptop)[0]}")
    part.check(verify.ok, "systemd finds nothing wrong with it", verify.said)
    world.link = shown.link


def needs_first(part, world):
    if not getattr(world, "link", None):
        link(part, world)
    elif not units(world.laptop):
        world.link = make(part, world.laptop, world.server).link
        logs_in(part, world.laptop, "tunnel", world.link)


def cut(part, world):
    laptop, server = world.laptop, world.server
    needs_first(part, world)
    part.need(through(laptop), "the tunnel is there")
    server.root("pkill -KILL -u me sshd")
    part.soon("the connection is gone", lambda: not through(laptop), 5)
    part.soon("it comes back by itself after sshd's process was killed", lambda: through(laptop), 40)
    server.root(f"nohup sh -c 'nft add table inet quiet; nft \"add chain inet quiet silence {{ type filter hook input priority -10; }}\"; nft add rule inet quiet silence iif eth0 drop; "
                f"sleep {QUIET}; nft delete table inet quiet' >/dev/null 2>&1 &")
    part.soon("nothing goes through while the network is quiet", lambda: not through(laptop), 20)
    part.soon("it comes back by itself after the network was away", lambda: through(laptop), QUIET + 90)
    server.root("nohup sh -c 'ip link set eth0 down; sleep 5; ip link set eth0 up; systemctl restart networking 2>/dev/null || systemctl restart systemd-networkd' >/dev/null 2>&1 &")
    part.soon("the server's network went down and up", lambda: not through(laptop), 20)
    part.soon("it comes back by itself after that too", lambda: through(laptop), 150)
    is_in(part, laptop, "tunnel", world.link, "the browser is still logged in")


def server_reboot(part, world):
    laptop, server = world.laptop, world.server
    needs_first(part, world)
    server.reboot()
    part.soon("it comes back by itself after the server's reboot", lambda: through(laptop), 150)
    is_in(part, laptop, "tunnel", world.link, "the browser is still logged in")


def laptop_reboot(part, world):
    laptop = world.laptop
    needs_first(part, world)
    ip = laptop.box.address()
    part.need(through(laptop), "the tunnel is there before the reboot")
    laptop.box.reboot()
    part.need(laptop.box.address() == ip, "the laptop has its address again")
    part.check(not through(laptop), "before the user's login there is no tunnel")
    laptop.arrive()
    part.soon("it is there by itself after the login", lambda: through(laptop), 60)
    is_in(part, laptop, "tunnel", world.link, "the browser is still logged in")


def port_taken(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    laptop.box.must("systemd-run --quiet --unit=other -p DynamicUser=yes -p WorkingDirectory=/opt/test python3 -m http.server --bind ::1 7171; sleep 1")
    try:
        shown = make(part, laptop, server, 7272)
        part.has(shown.text, "Port 7171 of this computer is taken, so it is at port 7272 here.")
        logs_in(part, laptop, "taken", shown.link)
    finally:
        laptop.box.must("systemctl stop other")
        leave(laptop)


def again(part, world):
    """A second run renews the tunnel. One that fails leaves the first one as it was."""
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    first = make(part, laptop, server)
    second = laptop.paste(says_status(first.command))
    part.check(second.link and second.ends(0) and ":7171/" in second.link, "a second run ends with a link at the same port", second.text)
    part.check(len(units(laptop)) == 1, "there is still one service", units(laptop))
    logs_in(part, laptop, "again", second.link)
    before = laptop.told(f"cat {units(laptop)[0]}")

    script = first.command.partition(" | sh")[0]
    shown = laptop.paste(f"{script} >~/script", says_status("head -n 2 ~/script"))
    part.has(shown.text, "Keeps an SSH tunnel to a SessionBay on another machine open")
    server.told("systemctl --user stop sessionbay")
    shown = laptop.paste(says_status(first.command))
    part.has(shown.text, "no daemon is running")
    part.check(not shown.link, "with SessionBay down the command gives no link", shown.text)
    shown = laptop.paste(says_status(f"sh ~/script {server.address}"))
    part.has(shown.text, "SessionBay did not answer through the tunnel", "The tunnel that was here before is back, at port 7171.", "[status 1]")
    part.check(laptop.told(f"cat {units(laptop)[0]}") == before, "the service is as it was")
    server.told("systemctl --user start sessionbay")
    part.soon("the first tunnel works again", lambda: through(laptop), 40)
    is_in(part, laptop, "again", second.link, "the browser is still logged in")
    leave(laptop)


def remove(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    first = make(part, laptop, server)
    is_seen(part, laptop)
    head, _, address = first.command.rpartition(" ")
    shown = laptop.paste(says_status(f"{head} --remove {address}"))
    part.has(shown.text, f"The tunnel to {address} was removed.", "[status 0]")
    is_gone(part, laptop)
    second = make(part, laptop, server)
    line = second.line("systemctl --user disable")
    part.need(line, "it prints how to remove it", second.text)
    shown = laptop.paste(says_status(line))
    part.check(shown.ends(0), "the printed line, pasted, ends well", shown.text)
    is_gone(part, laptop)


def is_seen(part, laptop):
    """What is_gone() looks for is found while there is a tunnel."""
    part.need(units(laptop) and through(laptop) and laptop.runs("ssh"), "the service, its port and its ssh are there before")


def is_gone(part, laptop):
    part.check(not units(laptop), "no service is left", units(laptop))
    part.check(not through(laptop), "nothing answers at the port")
    part.check(not laptop.runs("ssh"), "no ssh is left")


def passphrase(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    printed = through_ssh(part, laptop, server)
    laptop.told(f"ssh-keygen -q -p -P '' -N '{TYPED}' -f ~/.ssh/id_ed25519")
    try:
        cannot(part, laptop, printed, r"Enter passphrase for key .*: $", TYPED)
    finally:
        laptop.told(f"ssh-keygen -q -p -P '{TYPED}' -N '' -f ~/.ssh/id_ed25519")


def password(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    printed = through_ssh(part, laptop, server)
    server.root(f"echo 'me:{TYPED}' | chpasswd; echo 'PasswordAuthentication yes' >/etc/ssh/sshd_config.d/0-e2e.conf; systemctl reload ssh")
    laptop.told("mv ~/.ssh/id_ed25519 ~/.ssh/away")
    try:
        cannot(part, laptop, printed, r"password: $", TYPED)
    finally:
        laptop.told("mv ~/.ssh/away ~/.ssh/id_ed25519")
        server.root("rm /etc/ssh/sshd_config.d/0-e2e.conf; systemctl reload ssh")


def cannot(part, laptop, printed, asks, secret):
    """A login that needs typing makes no service, and says why. The tunnel for now takes the typing."""
    shown = laptop.paste(says_status(printed.lasting), (asks, secret + ENTER))
    part.has(shown.text, "without typing", "Nothing was changed", "[status 1]")
    part.check(not shown.link and not units(laptop), "there is no link and no service", shown.text)
    shown = laptop.paste(printed.for_now + " -f", (asks, secret + ENTER), says_status("sleep 2; curl -s -o /dev/null http://127.0.0.1:7171/"), "pkill -x ssh", patience=30)
    part.check(shown.ends(0), "the tunnel for now works with the typing", shown.text)


def other_port(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    server.root("printf 'Port 22\\nPort 2222\\n' >/etc/ssh/sshd_config.d/0-e2e.conf; systemctl restart ssh")
    try:
        printed = through_ssh(part, laptop, server, options=("-p", "2222"))
        part.check(f"ssh://{server.address}:2222" in printed.lasting, "the command has the port", printed.lasting)
        shown = make(part, laptop, server, options=("-p", "2222"))
        logs_in(part, laptop, "port", shown.link)
    finally:
        server.root("rm /etc/ssh/sshd_config.d/0-e2e.conf; systemctl restart ssh")
        leave(laptop)


def ipv6(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    net = f"fd5e:e2e:{server.box.number:x}:"  # private, and different for each run
    server.root(f"ip addr add {net}:1/64 dev eth0 nodad")
    laptop.box.must(f"ip addr add {net}:2/64 dev eth0 nodad")
    try:
        shown = make(part, laptop, server, to=f"me@{net}:1")
        part.check(shown.command.endswith(f" me@{net}:1"), "the command has the IPv6 address", shown.command)
        logs_in(part, laptop, "ipv6", shown.link)
    finally:
        leave(laptop)
        server.root(f"ip addr del {net}:1/64 dev eth0")
        laptop.box.must(f"ip addr del {net}:2/64 dev eth0")


def no_forwarding(part, world):
    laptop, server = world.laptop, world.server
    installed(part, world)
    leave(laptop)
    server.root("echo 'AllowTcpForwarding no' >/etc/ssh/sshd_config.d/0-e2e.conf; systemctl reload ssh")
    try:
        printed = through_ssh(part, laptop, server)
        shown = laptop.paste(says_status(printed.lasting))
        part.has(shown.text, "SessionBay did not answer through the tunnel", "The service was taken out again.", "[status 1]")
        part.check(not shown.link, "there is no link", shown.text)
        is_gone(part, laptop)
    finally:
        server.root("rm /etc/ssh/sshd_config.d/0-e2e.conf; systemctl reload ssh")


def two(part, world):
    """Two servers at once: the second tunnel takes another port, and each link leads to its own."""
    laptop, (one, other) = world.laptop, world.servers
    installed(part, world, one)
    installed(part, world, other)
    leave(laptop)
    first, second = make(part, laptop, one), make(part, laptop, other, 7272)
    logs_in(part, laptop, "both", first.link)
    logs_in(part, laptop, "both", second.link)
    names = [shown.link.split("//")[1].split(".")[0] for shown in (first, second)]
    part.check(names[0] != names[1] and len(units(laptop)) == 2, "each has a name and a service of its own", units(laptop))
    is_in(part, laptop, "both", first.link, "the first one stays logged in beside the second")
    head, _, address = first.command.rpartition(" ")
    laptop.paste(f"{head} --remove {address}")
    part.check(not through(laptop) and through(laptop, 7272), "removing the first leaves the second")
    is_in(part, laptop, "both", second.link, "whose browser is still logged in")
    leave(laptop)


CASES = {"link": link, "cut": cut, "server-reboot": server_reboot, "laptop-reboot": laptop_reboot, "port-taken": port_taken, "again": again, "remove": remove,
         "passphrase": passphrase, "password": password, "other-port": other_port, "ipv6": ipv6, "no-forwarding": no_forwarding, "two-servers": two}


def run(part, world):
    world.laptop.arrive()
    try:
        part.each(CASES, world)
    finally:
        world.laptop.leave()
