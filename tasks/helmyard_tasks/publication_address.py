"""The addresses of Git repositories: which of them are one."""

from __future__ import annotations

import os
from pathlib import Path
from urllib.parse import urlsplit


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


def same_repository(one: str, other: str) -> bool:
    return _plain(one) == _plain(other)


_USUAL_PORTS = {"https": 443, "http": 80, "git": 9418}


def _plain(remote: str) -> str:
    """The same for the usual ways to write one address."""
    if remote.startswith(("/", "file://")):
        return _plain_folder(remote.removeprefix("file://"))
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


def _plain_folder(path: str) -> str:
    """The Git folder that all checkouts share, as Git finds it: "a" can be "a/.git" or "a.git",
    and the ".git" of an added checkout is a file that names another folder."""
    found = next((one for one in (f"{path}/.git", path, f"{path}.git") if os.path.exists(one)), path)
    if os.path.isfile(found):
        found = os.path.join(os.path.dirname(found), _line(found).removeprefix("gitdir: "))
    shared = os.path.join(found, "commondir")
    return os.path.realpath(os.path.join(found, _line(shared)) if os.path.isfile(shared) else found)


def _line(file: str) -> str:
    return Path(file).read_text(encoding="utf-8", errors="surrogateescape").rstrip("\n")


def same_host(one: str, other: str) -> bool:
    return _plain(f"{one}/x").partition("/")[0] == _plain(other).partition("/")[0] != ""


def absolute(remote: str, base: Path) -> str:
    is_network = "://" in remote or ":" in remote.partition("/")[0]
    return remote if is_network else os.path.join(base, remote)
