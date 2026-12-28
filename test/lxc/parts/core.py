"""Part G: what every system has to do, on another one than the first."""
from parts import direct, installer, logout, tunnel

CASES = {"installer": installer.enter, "direct": direct.browser, "direct-reboot": direct.reboot, "tunnel": tunnel.link, "tunnel-reboot": tunnel.server_reboot,
         "linger": logout.linger}


def run(part, world):
    world.laptop.arrive()
    try:
        part.each(CASES, world)
    finally:
        world.laptop.leave()
