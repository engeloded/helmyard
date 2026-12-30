"""Authenticate the native SDK against the checked-in mechanism pin."""

import hashlib
import json
from pathlib import Path
import platform
import sys


def main(archive):
    pins = json.loads(Path(__file__).with_name("pins.json").read_text())
    machine = platform.machine()
    if platform.system() != "Linux" or machine not in pins["linux"]:
        raise SystemExit("The CEF probe requires native Linux x86_64 or aarch64")
    pin = pins["linux"][machine]
    if archive.stat().st_size != pin["bytes"]:
        raise SystemExit(f"Archive byte count differs from the {machine} CEF pin")
    sha1 = hashlib.sha1(usedforsecurity=False)
    sha256 = hashlib.sha256()
    with archive.open("rb") as source:
        while chunk := source.read(1024 * 1024):
            sha1.update(chunk)
            sha256.update(chunk)
    if sha1.hexdigest() != pin["publisher_sha1"] or sha256.hexdigest() != pin["sha256"]:
        raise SystemExit(f"Archive digests differ from the {machine} CEF pin")
    print(f"Verified {pin['archive']} SHA-256 {pin['sha256']}", file=sys.stderr)
    print(machine)


if __name__ == "__main__":
    main(Path(sys.argv[1]))
