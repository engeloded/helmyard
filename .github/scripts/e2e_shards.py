#!/usr/bin/env python3
"""Copy the latest complete Playwright blob for each shard into one directory."""

import re
import sys
from pathlib import Path
from shutil import copyfile
from zipfile import is_zipfile

PROJECTS = ("desktop", "phone")
ARTIFACT = re.compile(r"e2e-blob-(desktop|phone)-([1-9][0-9]*)-of-([1-9][0-9]*)-attempt-([1-9][0-9]*)")


def copy_latest(downloads: Path, output: Path) -> None:
    totals: dict[str, int] = {}
    latest: dict[tuple[str, int], tuple[int, Path]] = {}
    for directory in downloads.iterdir():
        match = ARTIFACT.fullmatch(directory.name)
        if not directory.is_dir() or not match:
            raise ValueError(f"Unexpected E2E artifact: {directory.name}")
        project = match[1]
        shard, total, attempt = map(int, match.groups()[1:])
        if shard > total or (project in totals and totals[project] != total):
            raise ValueError(f"Inconsistent shard count in {directory.name}")
        totals[project] = total
        key = (project, shard)
        previous = latest.get(key)
        if previous is None or attempt > previous[0]:
            latest[key] = (attempt, directory)

    reports = []
    for project in PROJECTS:
        if project not in totals:
            raise ValueError(f"Missing E2E project: {project}")
        for shard in range(1, totals[project] + 1):
            name = f"{project}-{shard}"
            if (project, shard) not in latest:
                raise ValueError(f"Missing E2E shard: {name}")
            _, directory = latest[(project, shard)]
            blob = directory / f"{name}.zip"
            if not blob.is_file() or not is_zipfile(blob):
                raise ValueError(f"Missing or invalid Playwright blob in {directory.name}")
            reports.append(blob)

    output.mkdir()
    for blob in reports:
        copyfile(blob, output / blob.name)
        print(f"Selected {blob.parent.name}")


if __name__ == "__main__":
    try:
        copy_latest(Path(sys.argv[1]), Path(sys.argv[2]))
    except (OSError, ValueError) as error:
        sys.exit(str(error))
