#!/usr/bin/env python3
"""Authenticate both hosted DevTools inputs before unpacking either one."""
import base64
import hashlib
import json
from pathlib import Path
import re
import sys
import tarfile


MANIFEST_SHA256 = '5d1f249aee806267e28ff06c97dad8e065cd31ab9c55d12bda52af0c53b1e5cb'
WS_SHA512 = 'Vsp28b7DRcimFQvrqu2Wek3z1iYxDCWqHYB8Qsnk/S4RfaCQzPGPyBNuVjJV3cd6UiKtUtp6sNM77gWvzcCH+g=='


def hash_stream(stream, digest):
    for chunk in iter(lambda: stream.read(65536), b''):
        digest.update(chunk)
    return digest


def verify(directory, expected_archive_sha):
    if re.fullmatch('[a-f0-9]{64}', expected_archive_sha) is None:
        raise ValueError('Invalid expected DevTools archive SHA-256')
    archive = directory / 'devtools.tar.gz'
    with archive.open('rb') as raw:
        archive_sha = hash_stream(raw, hashlib.sha256()).hexdigest()
    if archive_sha != expected_archive_sha:
        raise ValueError(f'DevTools archive SHA-256 mismatch: {archive_sha}')
    with (directory / 'ws.tgz').open('rb') as raw:
        ws_sha512 = base64.b64encode(hash_stream(raw, hashlib.sha512()).digest()).decode('ascii')
    if ws_sha512 != WS_SHA512:
        raise ValueError('ws 8.21.0 tarball SRI mismatch')

    with tarfile.open(archive, 'r:gz') as bundle:
        manifest_file = bundle.getmember('manifest.json')
        if manifest_file.type != tarfile.REGTYPE or manifest_file.size > 256 * 1024:
            raise ValueError('Invalid DevTools manifest member')
        manifest = bundle.extractfile(manifest_file).read()
        if hashlib.sha256(manifest).hexdigest() != MANIFEST_SHA256:
            raise ValueError('DevTools payload manifest differs from the pinned build')
        expected = json.loads(manifest)['files']
        members = bundle.getmembers()
        if [member.name for member in members] != sorted(['manifest.json', *expected]):
            raise ValueError('Unexpected DevTools archive inventory')
        for member in members:
            if member.type != tarfile.REGTYPE:
                raise ValueError(f'Nonregular DevTools archive member: {member.name}')
            if member.name != 'manifest.json':
                with bundle.extractfile(member) as raw:
                    if hash_stream(raw, hashlib.sha256()).hexdigest() != expected[member.name]:
                        raise ValueError(f'DevTools asset SHA-256 mismatch: {member.name}')

    print(f'DevTools archive SHA-256 {archive_sha}')
    print(f'DevTools payload manifest SHA-256 {MANIFEST_SHA256}')
    print('ws 8.21.0 tarball SRI verified')


if __name__ == '__main__':
    if len(sys.argv) != 3:
        sys.exit(f'Usage: {sys.argv[0]} ARTIFACT_DIR ARCHIVE_SHA256')
    try:
        verify(Path(sys.argv[1]), sys.argv[2])
    except (OSError, ValueError, KeyError, tarfile.TarError) as error:
        sys.exit(str(error))
