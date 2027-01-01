"""Run one Go test shard, or combine Linux atomic coverage profiles."""
import argparse
from collections import defaultdict
import json
from pathlib import Path
import re
import subprocess
import sys

from test_report import MODULE

SUPERVISOR = "internal/supervisor"
# Approximate seconds from completed CI runs. New packages start with a small weight.
PACKAGE_SECONDS = {
    "cmd/sessionbay": 195,
    "internal/api": 158,
    "internal/daemon": 87,
    "internal/doctor": 66,
    "internal/servers": 68,
    "internal/chat": 58,
    "internal/recovery": 35,
    "internal/store": 29,
    "internal/tmux": 20,
    "internal/gitview": 15,
    "internal/install": 13,
    "internal/agentconf": 10,
}


def balanced_packages(packages):
    groups = [[], []]
    weights = [0, 0]
    for package in sorted(packages, key=lambda name: (-PACKAGE_SECONDS.get(name, 3), name)):
        index = min(range(len(groups)), key=weights.__getitem__)
        groups[index].append(MODULE + package)
        weights[index] += PACKAGE_SECONDS.get(package, 3)
    return groups


def supervisor_tests(system):
    command = ["go", "test", "-race"]
    if system == "linux":
        command += ["-covermode=atomic"]
    result = subprocess.check_output(
        command + ["-list", "^(Test|Example|Fuzz)", "./" + SUPERVISOR], text=True
    )
    return sorted(line for line in result.splitlines() if re.fullmatch(r"(Test|Example|Fuzz)\w*", line))


def test_shard(system, shard, directory):
    supervisor_count = {"linux": 2, "macos": 3}[system]
    command = ["go", "test", "-race", "-p", "2", "-timeout", "30m", "-json"]
    if system == "linux":
        command += ["-covermode=atomic", f"-coverprofile={directory / (shard + '.cov')}"]

    selected_tests = set()
    if shard.startswith("supervisor-"):
        index = int(shard.removeprefix("supervisor-")) - 1
        if not 0 <= index < supervisor_count:
            raise ValueError(f"unknown {system} shard: {shard}")
        # Round-robin the platform's compiled test inventory. The anchored pattern
        # runs each selected top-level test with all of its subtests on one runner.
        selected_tests = set(supervisor_tests(system)[index::supervisor_count])
        if not selected_tests:
            raise ValueError(f"no tests selected for {shard}")
        pattern = "|".join(re.escape(test) for test in sorted(selected_tests))
        command += ["-run", f"^({pattern})$"]
        packages = [MODULE + SUPERVISOR]
    else:
        packages = subprocess.check_output(["go", "list", "./..."], text=True).splitlines()
        # The web app's dependencies carry Go code of their own once they are installed.
        names = [p.removeprefix(MODULE) for p in packages if "/node_modules/" not in p and p not in {
            MODULE + "packaging", MODULE + SUPERVISOR
        }]
        packages = balanced_packages(names)[["packages-1", "packages-2"].index(shard)]
    if not packages:
        raise ValueError(f"no packages selected for {shard}")

    report_path = directory / (shard + ".json")
    with report_path.open("w") as output:
        status = subprocess.run(command + packages, stdout=output, check=False).returncode
    with report_path.open() as report:
        report_status = subprocess.run(
            [sys.executable, str(Path(__file__).with_name("test_report.py")), "go", system],
            stdin=report, check=False,
        ).returncode
    with report_path.open() as report:
        verify_inventory(report, set(packages), selected_tests)
    return status or report_status


def verify_inventory(report, packages, tests):
    completed_packages = set()
    completed_tests = set()
    for line in report:
        event = json.loads(line)
        if event["Action"] not in {"pass", "fail", "skip"}:
            continue
        test = event.get("Test")
        if test is None:
            completed_packages.add(event["Package"])
        elif "/" not in test:
            completed_tests.add(test)
    if completed_packages != packages:
        raise ValueError(f"package inventory mismatch: {sorted(completed_packages ^ packages)}")
    if tests and completed_tests != tests:
        raise ValueError(f"test inventory mismatch: {sorted(completed_tests ^ tests)}")


def merge_coverage(output, profiles):
    blocks = defaultdict(int)
    for path in profiles:
        with path.open() as profile:
            if profile.readline().strip() != "mode: atomic":
                raise ValueError(f"expected an atomic coverage profile: {path}")
            for line in profile:
                block, hits = line.rsplit(maxsplit=1)
                blocks[block] += int(hits)
    if not blocks:
        raise ValueError("no coverage blocks found")
    with output.open("w") as merged:
        print("mode: atomic", file=merged)
        for block, hits in sorted(blocks.items()):
            print(block, hits, file=merged)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    test = commands.add_parser("test")
    test.add_argument("system", choices=["linux", "macos"])
    test.add_argument("shard")
    test.add_argument("directory", type=Path)
    merge = commands.add_parser("merge")
    merge.add_argument("output", type=Path)
    merge.add_argument("profiles", nargs="+", type=Path)
    args = parser.parse_args()
    if args.command == "test":
        sys.exit(test_shard(args.system, args.shard, args.directory))
    merge_coverage(args.output, args.profiles)
