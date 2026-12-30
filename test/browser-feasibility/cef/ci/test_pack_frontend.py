import hashlib
import json
from pathlib import Path
import tarfile
import tempfile
import unittest

from pack_frontend import write_bundle


class BundleTest(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.output = Path(work.name) / "devtools.tar.gz"
        self.payload = {"front_end/inspector.html": b"synthetic inspector"}
        self.manifest = {"chromium_version": "synthetic"}
        asset_digest = hashlib.sha256(self.payload["front_end/inspector.html"]).hexdigest()
        expected = {**self.manifest, "files": {"front_end/inspector.html": asset_digest}}
        self.manifest_bytes = (json.dumps(expected, sort_keys=True, indent=2) + "\n").encode()
        self.manifest_digest = hashlib.sha256(self.manifest_bytes).hexdigest()

    def test_writes_only_verified_manifest_and_payload(self):
        write_bundle(self.output, self.payload, self.manifest, self.manifest_digest)
        initial = self.output.read_bytes()
        write_bundle(self.output, self.payload, self.manifest, self.manifest_digest)
        self.assertEqual(self.output.read_bytes(), initial)
        with tarfile.open(self.output, "r:gz") as bundle:
            self.assertEqual(bundle.getnames(), ["front_end/inspector.html", "manifest.json"])
            self.assertEqual(bundle.extractfile("manifest.json").read(), self.manifest_bytes)
            self.assertEqual(
                bundle.extractfile("front_end/inspector.html").read(),
                self.payload["front_end/inspector.html"],
            )

    def test_changed_payload_cannot_create_archive(self):
        changed = {"front_end/inspector.html": b"modified"}
        with self.assertRaisesRegex(ValueError, "manifest SHA-256"):
            write_bundle(self.output, changed, self.manifest, self.manifest_digest)
        self.assertFalse(self.output.exists())
