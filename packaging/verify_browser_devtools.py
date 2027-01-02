#!/usr/bin/env python3
"""Verify the pinned hosted DevTools archive before using it in SessionBay."""
import hashlib
import json
from pathlib import Path
import sys
import tarfile


# Browser hosted DevTools feasibility, run 52822937265, artifact 18271056423.
ARCHIVE_SHA256 = '578a821855ce7f1d3f6f3bace58d23c36aa1de5d164aaab89f321b5f50ba244f'
MANIFEST_SHA256 = '5d1f249aee806267e28ff06c97dad8e065cd31ab9c55d12bda52af0c53b1e5cb'


def verify(path):
    with path.open('rb') as raw:
        archive_sha = hashlib.file_digest(raw, 'sha256').hexdigest()
        if archive_sha != ARCHIVE_SHA256:
            raise ValueError(f'DevTools archive SHA-256 mismatch: {archive_sha}')
        raw.seek(0)
        with tarfile.open(fileobj=raw, mode='r:gz') as bundle:
            verify_members(bundle)


def verify_members(bundle):
    manifest_member = bundle.getmember('manifest.json')
    if manifest_member.type != tarfile.REGTYPE or manifest_member.size > 256 * 1024:
        raise ValueError('Invalid DevTools manifest member')
    with bundle.extractfile(manifest_member) as raw:
        manifest = raw.read()
    if hashlib.sha256(manifest).hexdigest() != MANIFEST_SHA256:
        raise ValueError('DevTools manifest SHA-256 mismatch')

    expected = json.loads(manifest)['files']
    members = bundle.getmembers()
    if [member.name for member in members] != sorted(['manifest.json', *expected]):
        raise ValueError('Unexpected DevTools archive inventory')
    for member in members:
        if member.type != tarfile.REGTYPE:
            raise ValueError(f'Nonregular DevTools archive member: {member.name}')
        if member.name == 'manifest.json':
            continue
        with bundle.extractfile(member) as raw:
            if hashlib.file_digest(raw, 'sha256').hexdigest() != expected[member.name]:
                raise ValueError(f'DevTools asset SHA-256 mismatch: {member.name}')


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit(f'Usage: {sys.argv[0]} DEVTOOLS.tar.gz')
    try:
        verify(Path(sys.argv[1]))
    except (OSError, ValueError, KeyError, EOFError, tarfile.TarError) as error:
        sys.exit(str(error))
    print(f'DevTools archive SHA-256 {ARCHIVE_SHA256}')
    print(f'DevTools manifest SHA-256 {MANIFEST_SHA256}')
