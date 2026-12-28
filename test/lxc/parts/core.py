"""Part G: what every system has to do, on another one than the first."""
from parts import direct, installer, logout, tunnel


def linger(part, world):
    tunnel.leave(world.laptop)  # it would keep the user logged in
    logout.linger(part, world)


CASES = {"installer": installer.enter, "direct": direct.browser, "direct-reboot": direct.reboot, "tunnel": tunnel.link, "tunnel-reboot": tunnel.server_reboot,
         "linger": linger}


def run(part, world):
    world.laptop.arrive()
    try:
        part.each(CASES, world)
    finally:
        world.laptop.leave()
