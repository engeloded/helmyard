"""The addresses of Git repositories: which of them are one."""

from __future__ import annotations

import os
from pathlib import Path
from urllib.parse import unquote, urlsplit


def public_address(remote: str) -> str | None:
    """Where anybody could read it, None for a folder."""
    if remote.startswith("https://"):
        return remote
    if remote.startswith("ssh://"):
        url = urlsplit(remote)
        return f"https://{url.hostname}{url.path}"
    if remote.startswith(("/", "file://")):
        return None
    host, _colon, path = remote.partition(":")
    return f"https://{host.rpartition('@')[2]}/{path.lstrip('/')}"


def same_repository(one: str, other: str, *, strict: bool = True) -> bool:
    """A folder of this computer that cannot be read raises OSError. Unless *strict*, only the
    paths are compared, so that it does not matter which of the folders are there."""
    return _plain(one, strict) == _plain(other, strict)


_LONGEST_LINE = 8192
_USUAL_PORTS = {"https": 443, "http": 80, "git": 9418}


def _plain(remote: str, strict: bool = True) -> str:
    """The same for the usual ways to write one address."""
    if remote.startswith(("/", "file://")):
        path = _path(remote)
        return _plain_folder(path) if strict else os.path.realpath(path)
    if "://" not in remote:
        host, _colon, path = remote.partition(":")
        host = host.rpartition("@")[2]
    else:
        try:
            url = urlsplit(remote)
            port = url.port
        except ValueError:
            return remote
        # The port of ssh says nothing of the one that the same repository has for https.
        host = url.hostname or ""
        host += f":{port}" if url.scheme != "ssh" and port not in (None, _USUAL_PORTS.get(url.scheme)) else ""
        path = url.path
    return f"{host}/{path.strip('/').removesuffix('.git').rstrip('/')}".lower()


def _path(remote: str) -> str:
    """Git passes over the host of a file:// address, and over slashes at the end."""
    if remote.startswith("file://"):
        remote = "/" + unquote(remote.removeprefix("file://")).partition("/")[2]
    return remote.rstrip("/") or "/"


def _plain_folder(path: str) -> str:
    """The Git folder that all checkouts share, found as Git does: "a" can be "a/.git" or
    "a.git", and a folder that is no repository is passed over."""
    for name in (f"{path}/.git", path, f"{path}.git/.git", f"{path}.git"):
        if (found := _git_folder(name)) is not None:
            shared = _first_line(os.path.join(found, "commondir"))
            return os.path.realpath(os.path.join(found, shared) if shared is not None else found)
    return os.path.realpath(path)


def _git_folder(name: str) -> str | None:
    """The folder itself, or the one that the ".git" file of an added checkout names."""
    if (line := _first_line(name)) is not None:
        if not line.startswith("gitdir: "):
            return None
        name = os.path.join(os.path.dirname(name), line.removeprefix("gitdir: "))
    is_one = _first_line(os.path.join(name, "HEAD")) is not None
    return name if is_one and (os.path.isdir(f"{name}/objects") or os.path.isfile(f"{name}/commondir")) else None


def _first_line(file: str) -> str | None:
    """None without such a file. One that cannot be read is an error."""
    try:
        with open(file, encoding="utf-8", errors="surrogateescape") as found:
            return found.readline(_LONGEST_LINE).rstrip("\n")
    except (FileNotFoundError, NotADirectoryError, IsADirectoryError):
        return None


def same_host(one: str, other: str) -> bool:
    return _plain(f"{one}/x").partition("/")[0] == _plain(other).partition("/")[0] != ""


def absolute(remote: str, base: Path) -> str:
    is_network = "://" in remote or ":" in remote.partition("/")[0]
    return remote if is_network else os.path.join(base, remote)
