import hashlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import verify_browser_devtools as verifier


def sha256(data):
    return hashlib.sha256(data).hexdigest()


class VerifyBrowserDevToolsTest(unittest.TestCase):
    def setUp(self):
        fixture = tempfile.TemporaryDirectory()
        self.addCleanup(fixture.cleanup)
        self.archive = Path(fixture.name) / 'devtools.tar.gz'
        self.inspector = b'<html>fixture</html>'
        self.manifest = json.dumps({
            'files': {'front_end/inspector.html': sha256(self.inspector)},
        }).encode()

    def write_archive(self, *, inspector=None, manifest=None, extra=None):
        if inspector is None:
            inspector = self.inspector
        if manifest is None:
            manifest = self.manifest
        with tarfile.open(self.archive, 'w:gz') as bundle:
            for name, contents in [('front_end/inspector.html', inspector), ('manifest.json', manifest)]:
                member = tarfile.TarInfo(name)
                member.size = len(contents)
                bundle.addfile(member, io.BytesIO(contents))
            if extra is not None:
                bundle.addfile(extra)

    def verify_fixture(self):
        with patch.multiple(verifier, ARCHIVE_SHA256=sha256(self.archive.read_bytes()),
                            MANIFEST_SHA256=sha256(self.manifest)):
            verifier.verify(self.archive)

    def test_accepts_pinned_archive(self):
        self.write_archive()
        self.verify_fixture()

    def test_rejects_unknown_archive_digest(self):
        self.write_archive()
        with self.assertRaisesRegex(ValueError, 'archive SHA-256 mismatch'):
            verifier.verify(self.archive)

    def test_rejects_unknown_manifest(self):
        self.write_archive(manifest=b'{}')
        with self.assertRaisesRegex(ValueError, 'manifest SHA-256 mismatch'):
            self.verify_fixture()

    def test_rejects_wrong_member_bytes(self):
        self.write_archive(inspector=b'wrong')
        with self.assertRaisesRegex(ValueError, 'asset SHA-256 mismatch'):
            self.verify_fixture()

    def test_rejects_duplicate_entry(self):
        self.write_archive(extra=tarfile.TarInfo('front_end/inspector.html'))
        with self.assertRaisesRegex(ValueError, 'Unexpected DevTools archive inventory'):
            self.verify_fixture()

    def test_rejects_link_at_expected_path(self):
        with tarfile.open(self.archive, 'w:gz') as bundle:
            link = tarfile.TarInfo('front_end/inspector.html')
            link.type = tarfile.SYMTYPE
            link.linkname = '../manifest.json'
            bundle.addfile(link)
            manifest = tarfile.TarInfo('manifest.json')
            manifest.size = len(self.manifest)
            bundle.addfile(manifest, io.BytesIO(self.manifest))
        with self.assertRaisesRegex(ValueError, 'Nonregular DevTools archive member'):
            self.verify_fixture()


if __name__ == '__main__':
    unittest.main()
