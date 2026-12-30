#!/usr/bin/env python3
"""Authenticate the matched M150 DevTools payload before staging the bundle."""
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import sys
import tarfile

REVIEWED_MANIFEST = '68834028d3ca9e70941cde8860b1e6351987ea4d9eafe8247c31f4b4dd6ade65'
ENGINE = 'f9bafaff6cd140ac12949071a417ed464f9808c5'
FRONTEND = 'ec97cf3bbeea2cb623fbf97c4e3f22f5acb4d568'
ENTRIES = {
    'front_end/devtools_app.html': 'd6f50175f746aa3b5ad713c0cdf7947ef943164d23d54e074fe4523021be309a',
    'front_end/inspector.html': 'e5ae9e7c4a5b1c29dd0576c42cbb17eebd6a2dab7a6e08438f8c424a71b9752a',
}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def verify(archive, destination, archive_sha, manifest_sha):
    require(re.fullmatch(r"[a-f0-9]{64}", archive_sha), "Invalid archive digest")
    require(manifest_sha == REVIEWED_MANIFEST, "Manifest digest differs from the reviewed M150 build")
    with archive.open("rb") as raw:
        require(hashlib.file_digest(raw, "sha256").hexdigest() == archive_sha, "Archive SHA-256 mismatch")
        raw.seek(0)
        with tarfile.open(fileobj=raw, mode="r:gz") as bundle:
            files = bundle.getmembers()
            require(len(files) == 942, "Unexpected archive file count")
            manifest_file = bundle.getmember("manifest.json")
            require(manifest_file.isfile() and manifest_file.size < 256 * 1024, "Invalid manifest member")
            manifest_bytes = bundle.extractfile(manifest_file).read()
            require(hashlib.sha256(manifest_bytes).hexdigest() == manifest_sha, "Manifest SHA-256 mismatch")
            manifest = json.loads(manifest_bytes)
            require([manifest["chromium_version"], manifest["chromium_revision"], manifest["devtools_revision"]]
                    == ["150.0.7871.323", ENGINE, FRONTEND], "DevTools and Chromium pin mismatch")
            expected = manifest["files"]
            require(all(expected.get(name) == digest for name, digest in ENTRIES.items()), "Invalid entry pages")
            require([entry.name for entry in files] == sorted(["manifest.json", *expected]),
                    "Unexpected archive inventory")
            for member in files:
                path = PurePosixPath(member.name)
                require(member.type == tarfile.REGTYPE and not path.is_absolute() and ".." not in path.parts
                        and path.as_posix() == member.name, "Invalid archive member")
                if member.name == "manifest.json":
                    continue
                require(path.parts[0] in {"front_end", "licenses"}, "Invalid payload member")
                with bundle.extractfile(member) as content:
                    require(hashlib.file_digest(content, "sha256").hexdigest() == expected[member.name],
                            f"Invalid payload digest for {member.name}")
            destination.mkdir(mode=0o700)
            bundle.extractall(destination, members=files, filter="data")
    print(f"Verified M150 archive {archive_sha} and {len(expected)} manifest payloads {manifest_sha}")


if __name__ == "__main__":
    if len(sys.argv) != 5:
        sys.exit(f"Usage: {sys.argv[0]} ARCHIVE DESTINATION ARCHIVE_SHA256 MANIFEST_SHA256")
    try:
        verify(Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3], sys.argv[4])
    except (OSError, ValueError, KeyError, tarfile.TarError) as error:
        sys.exit(str(error))
