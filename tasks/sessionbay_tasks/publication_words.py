"""What Git's words prove, when it ends without a report.

A wrong guess costs a commit that is sent twice, or tickets that others can read. So only whole
reports count, of the address that was asked, and all else proves nothing. A line that begins
with "remote:" is the server's, and is never proof.
"""

from __future__ import annotations

import re

from sessionbay_tasks.publication_address import same_host, same_repository

#: Git ends with one of these while it still waits for the server's first word.
_FIRST_CONTACT = frozenset({
    "fatal: could not read from remote repository.",
    "fatal: the remote end hung up upon initial contact",
    "fatal: the receiving end does not support this repository's hash algorithm",
})
#: The other side's own reason, which can come before that.
_OTHER_SIDE = re.compile(
    r"fatal: (?:'.*' does not appear to be a git repository|detected dubious ownership in repository at '.*')",
    re.IGNORECASE,
)
#: The same for https, where an address is named.
_REFUSED = re.compile(
    r"fatal: (?:unable to access '(?P<asked>.*)': (?:the requested url returned error: (?:30\d|40[134])|could not resolve .*"
    r"|failed to connect .*|couldn't connect .*)|repository '(?P<missing>.*)' not found)",
    re.IGNORECASE,
)
_LOGIN = re.compile(
    r"fatal: (?:authentication failed for '(?P<address>.*)'|could not read (?:username|password) for '(?P<host>.*)': .*"
    r"|unable to access '(?P<asked>.*)': the requested url returned error: 401)",
    re.IGNORECASE,
)
#: A Git that may not ask names nobody.
_NOBODY_ASKED = "fatal: unable to get password from user"
#: At the start of a line: names of repositories and hosts can hold any of these words.
_BROKEN_OFF = re.compile(
    r"(?:(?:fatal|error): )?(?:rpc failed|the remote end hung up unexpectedly|early eof|unexpected disconnect"
    r"|(?:send|fetch)-pack: )",
    re.IGNORECASE,
)


def never_sent(said: str, remote: str) -> bool:
    """Whether a push ended before it could send anything."""
    lines = [line.rstrip() for line in said.splitlines() if not line.startswith("remote:")]
    own = _own(lines)
    if not own or any(line.startswith("error:") for line in own) or any(map(_BROKEN_OFF.match, lines)):
        return False
    if own[-1].lower() in _FIRST_CONTACT:
        return all(map(_OTHER_SIDE.fullmatch, own[:-1]))
    if len(own) > 1:
        return False
    refused = _REFUSED.fullmatch(own[0])
    if refused is not None:
        return same_repository(refused["asked"] or refused["missing"], remote)
    return own[0] == _NOBODY_ASKED or _is_login(own[0], remote)


def wants_login(said: str, address: str) -> bool:
    """Whether this address itself is what wants a login."""
    own = _own(said.splitlines())
    return len(own) == 1 and _is_login(own[0].rstrip(), address)


def _own(lines: list[str]) -> list[str]:
    return [line for line in lines if line.startswith(("fatal:", "error:"))]


def _is_login(line: str, address: str) -> bool:
    found = _LOGIN.fullmatch(line)
    if found is None:
        return False
    if found["host"] is not None:
        return same_host(found["host"], address)
    return same_repository(found["address"] or found["asked"], address)
