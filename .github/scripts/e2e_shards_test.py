import json
import os
from pathlib import Path
import tempfile
import unittest
from zipfile import ZipFile

from e2e_shards import copy_latest


class E2EShardsTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.downloads = Path(scratch.name) / "downloaded"
        self.downloads.mkdir()
        self.selected = Path(scratch.name) / "selected"

    def artifact(self, project, shard, total, attempt, artifact_id, timestamp):
        directory = self.downloads / f"e2e-blob-{project}-{shard}-of-{total}-attempt-{attempt}"
        directory.mkdir()
        with ZipFile(directory / f"{project}-{shard}.zip", "w") as blob:
            blob.writestr("result.json", json.dumps({"id": artifact_id, "time": timestamp}))
        os.utime(directory, (timestamp, timestamp))
        return directory

    def test_latest_attempt_wins_over_artifact_id_and_file_timestamp(self):
        self.artifact("phone", 2, 2, 2, 41, 100)
        self.artifact("phone", 1, 2, 1, 55, 200)
        self.artifact("phone", 2, 2, 1, 99, 200)
        self.artifact("desktop", 1, 1, 1, 50, 200)
        copy_latest(self.downloads, self.selected)
        self.assertEqual(
            sorted(path.name for path in self.selected.iterdir()),
            ["desktop-1.zip", "phone-1.zip", "phone-2.zip"],
        )
        with ZipFile(self.selected / "phone-2.zip") as blob:
            self.assertEqual(json.loads(blob.read("result.json"))["id"], 41)
        self.assertEqual(len(list(self.downloads.iterdir())), 4)

    def test_missing_shard_stops_before_copying_a_partial_report(self):
        self.artifact("phone", 1, 2, 1, 41, 100)
        self.artifact("desktop", 1, 1, 1, 42, 100)
        with self.assertRaisesRegex(ValueError, "phone-2"):
            copy_latest(self.downloads, self.selected)
        self.assertFalse(self.selected.exists())

    def test_missing_latest_zip_cannot_use_an_older_report(self):
        self.artifact("phone", 1, 1, 1, 99, 200)
        newest = self.artifact("phone", 1, 1, 2, 41, 100)
        self.artifact("desktop", 1, 1, 1, 42, 100)
        (newest / "phone-1.zip").unlink()
        with self.assertRaisesRegex(ValueError, "attempt-2"):
            copy_latest(self.downloads, self.selected)
        self.assertFalse(self.selected.exists())


if __name__ == "__main__":
    unittest.main()
