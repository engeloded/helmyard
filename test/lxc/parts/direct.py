"""Part B: Helmyard opened directly at one address of the server. The cases go on with what the first one made."""
import time

from lab.people import LOOPBACK, failed
from lab.ways import is_closed, is_open, login_link, opened

STEPS = 7  # of the setup before Finish
LATE = "10.99.0.5"
COMES_LATE = 60


def is_in(part, laptop, profile, url, what):
    """The browser needs no login and gets no setup."""
    got = laptop.browse(profile, ["open", url], ["wait", "Sessions", 30], ["sleep", 2], ["url"])
    part.check(not failed(got) and "/setup" not in got[3] and "/login" not in got[3], what, failed(got) or got)


def browser(part, world):
    laptop, server = world.laptop, world.server
    shown = opened(part, world)
    part.check(shown.link.startswith(f"http://{server.ip}:7171/"), "the link has the server's address", shown.link)
    is_open(part, server, laptop)
    home = f"http://{server.ip}:7171/"
    got = laptop.login("first", shown.link, ["wait", "Default agent"], ["url"], *[["click", "Next"]] * STEPS, ["click", "Finish"], ["gone", "Skip the setup", 60], ["sleep", 3], ["url"])
    part.need(not failed(got), "the browser logs in and goes through the setup to Finish", failed(got))
    part.check(got[4].endswith("/setup"), "the login leads to the setup", got[4])
    is_in(part, laptop, "first", home, "the browser stays logged in, and the setup stays closed")
    got = laptop.browse("second", ["open", shown.link], ["click", "Log in"], ["sleep", 3], ["url"])
    part.check(failed(got) or "/login" in got[3], "the code does not work a second time", got)
    got = laptop.login("second", login_link(laptop, server), ["sleep", 3], ["url"])
    part.check(not failed(got) and "/setup" not in got[-1], "a second browser logs in with a code of its own, and gets no setup", failed(got) or got)
    is_in(part, laptop, "first", home, "the first one stays logged in")


def needs_first(part, world):
    """Alone, a case has to make what the first one leaves."""
    if not world.server.is_installed():
        browser(part, world)


def after_boot(part, world, how):
    laptop, server = world.laptop, world.server
    needs_first(part, world)
    pid = server.pid()
    how()
    part.soon("Helmyard is there by itself at the same address", lambda: laptop.reaches(server), 90)
    part.check(server.pid() not in ("0", pid) or server.is_up(), "it is a new one")
    is_open(part, server, laptop)
    is_in(part, laptop, "first", f"http://{server.ip}:7171/", "the browser is still logged in")


def reboot(part, world):
    after_boot(part, world, world.server.reboot)


def power_loss(part, world):
    after_boot(part, world, world.server.lose_power)


def late(part, world):
    """The address of a VPN comes some time after the boot, and one day it does not come at all."""
    laptop, server = world.laptop, world.server
    needs_first(part, world)
    server.box.put("/etc/systemd/system/vpn.service", f"""[Unit]
After=network.target
[Service]
Type=simple
ExecStart=/bin/sh -c 'sleep "$(cat /etc/vpn-delay)"; ip link add vpn0 type dummy; ip link set vpn0 up; ip addr add {LATE}/32 dev vpn0'
RemainAfterExit=yes
[Install]
WantedBy=multi-user.target
""")
    server.root("echo 0 >/etc/vpn-delay; systemctl daemon-reload; systemctl enable --now vpn; sleep 2")
    laptop.box.must(f"ip route replace {LATE}/32 via {server.ip}")
    shown = laptop.ssh(server, f"~/.local/bin/helmyard network --listen {LATE}")
    part.need(f"http://{LATE}:7171/login#code=" in shown.text, "Helmyard moves to the VPN's address", shown.text)
    is_open(part, server, laptop, LATE)
    part.check(not laptop.reaches(server), "the address from before is closed")

    server.root(f"echo {COMES_LATE} >/etc/vpn-delay")
    server.reboot()
    part.soon("before the address is there, Helmyard answers at loopback", server.is_up, 45)
    part.need(LATE not in server.root("ip -4 addr"), "the address is not there yet")
    part.check(server.listens() == LOOPBACK, "it listens at loopback only", server.listens())
    said = server.helmyard("network").said
    part.check(f"answers at http://{LATE}" not in said, "helmyard network does not claim the address", said)
    pid = server.pid()
    part.soon("when the address comes, Helmyard answers there", lambda: laptop.reaches(server, LATE), COMES_LATE + 40)
    part.check(server.pid() == pid, "without a restart")
    said = server.helmyard("network").said
    part.check(f"answers at http://{LATE}:7171" in said, "helmyard network says so", said)

    server.root("systemctl disable vpn")
    server.reboot()
    part.soon("without the address for good, Helmyard answers at loopback", server.is_up, 60)
    time.sleep(12)  # it has tried again by then
    part.check(server.listens() == LOOPBACK, "it listens at loopback only", server.listens())
    said = server.helmyard("network").said
    part.check(f"answers at http://{LATE}" not in said and LATE in said, "helmyard network says that the address is missing", said)
    shown = laptop.ssh(server, "~/.local/bin/helmyard login")
    part.check(shown.link and LATE not in shown.link, "helmyard login gives a link that works", shown.text)


def back(part, world):
    laptop, server = world.laptop, world.server
    needs_first(part, world)
    shown = laptop.ssh(server, f"~/.local/bin/helmyard network --listen {server.ip}")
    part.need(shown.link, "Helmyard is open at the address", shown.text)
    is_open(part, server, laptop)
    shown = laptop.ssh(server, "~/.local/bin/helmyard network --listen 127.0.0.1")
    part.has(shown.text, "Helmyard answers only on this machine now.")
    is_closed(part, server, laptop)
    server.reboot()
    part.soon("Helmyard is there after a reboot", server.is_up, 90)
    is_closed(part, server, laptop)


CASES = {"browser": browser, "reboot": reboot, "power-loss": power_loss, "late-address": late, "back-to-loopback": back}


def run(part, world):
    part.each(CASES, world)
