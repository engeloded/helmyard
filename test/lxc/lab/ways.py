"""What more than one part looks at: an install without a question answered, and each way to connect."""
from .people import ENTER, LOOPBACK, RISK, WAY, WHERE
from .proxmox import Broken


def is_closed(part, server, laptop=None):
    part.check(server.listens() == LOOPBACK, "it listens at loopback only", server.listens())
    if laptop:
        part.check(laptop.is_shut_out(server), "the laptop does not reach it at the address")


def is_open(part, server, laptop, ip=None):
    ip = ip or server.ip
    part.check(server.listens() == sorted([*LOOPBACK, ip]), "it listens at the address and at loopback", server.listens())
    part.check(laptop.reaches(server, ip), "the laptop reaches it at the address")


def nothing_there(part, server):
    if not server.box.there(server.home):
        raise Broken(f"there is no {server.home} to look at")
    part.check(not server.is_installed(), "nothing was installed")


def installed(part, world, server=None, answer=ENTER):
    """A new user with SessionBay, and the question answered with Enter."""
    server = server or world.server
    server.new_user(world.laptop)
    shown = world.laptop.install(server, (WAY, answer))
    part.need(shown.ends(0) and server.is_up(), "SessionBay is installed and runs", shown.text)
    return shown


def answers(server):
    """The answers that open the address where the SSH connection came in."""
    return [(WAY, "1" + ENTER), *([(WHERE, ENTER)] if len(server.addresses()) > 1 else []), (RISK, "y" + ENTER)]


def opened(part, world, server=None):
    """A new user with SessionBay, opened at the server's address by the question."""
    server = server or world.server
    server.new_user(world.laptop)
    shown = world.laptop.install(server, *answers(server))
    part.need(shown.ends(0) and shown.link, "the installer opens the address and gives a link", shown.text)
    return shown


def through_ssh(part, laptop, server, **more):
    """Has "sessionbay network" print the ways through SSH: the lasting tunnel and the one for now."""
    shown = laptop.ssh(server, "~/.local/bin/sessionbay network", (WAY, "2" + ENTER), **more)
    part.need(shown.line("ssh "), "it prints commands for ssh", shown.text)
    shown.lasting, shown.for_now = shown.line("ssh ", shown.line("ssh ").split()[-1]), shown.line("ssh -N ")
    part.need("| sh -s -- " in shown.lasting and shown.for_now, "it prints the lasting tunnel and the one for now", shown.text)
    return shown


def login_link(laptop, server):
    return laptop.ssh(server, "~/.local/bin/sessionbay login").link
