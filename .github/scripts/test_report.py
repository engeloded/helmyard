"""Reads what a test run reports, and fails for a failed test, for one that was skipped without
being in expected-skips.txt, and for a run that is not complete:

  go test -json ... | test_report.py go linux|macos
  test_report.py pytest JUNIT.xml
  test_report.py e2e RESULTS.json LISTED.json
"""
import json
import sys
import xml.etree.ElementTree as ET
from collections import Counter, defaultdict
from pathlib import Path

MODULE = "github.com/engeloded/sessionbay/"
EXPECTED = Path(__file__).resolve().parent.parent / "expected-skips.txt"


def expected(*where):
    lines = [line.split(None, 1) for line in EXPECTED.read_text().splitlines() if line and not line.startswith("#")]
    return {name.strip() for place, name in lines if place in where}


def finish(problems, skipped, allowed):
    for name in sorted(skipped):
        print(f"skipped{' as expected' if name in allowed else ''}: {name}")
    problems += [f"skipped, and not in expected-skips.txt: {name}" for name in sorted(skipped - allowed)]
    for problem in problems:
        print(f"::error::{problem}")
    return 1 if problems else 0


def go(system):
    problems, skipped, output = [], set(), defaultdict(list)
    ended, started, failed_builds, tests = set(), set(), [], 0
    for line in sys.stdin:
        try:
            event = json.loads(line)
        except ValueError:
            print(line, end="")
            continue
        action, test = event["Action"], event.get("Test")
        if action == "build-output":
            print(event["Output"], end="")
            continue
        if action == "build-fail":
            failed_builds.append(event["ImportPath"])
            continue
        package = event["Package"].removeprefix(MODULE)
        key = (package, test)
        started.add(package)
        if action == "output":
            output[key].append(event["Output"])
        elif action in ("pass", "fail", "skip"):
            text = "".join(output.pop(key, []))
            name = f"{package} {test}" if test else package
            if action == "fail":
                print(text, end="")
                problems.append(f"failed: {name}")
            elif test and action == "skip":
                skipped.add(name)
            tests += bool(test)
            if not test:
                ended.add(package)
                # The package itself is "skipped" when it has no tests.
                print(f"{action if action != 'skip' else 'no tests':8} {event.get('Elapsed', 0):7.1f}s {package}", flush=True)
    problems += [f"does not build: {path}" for path in failed_builds]
    problems += [f"did not end: {package}" for package in sorted(started - ended)]
    if not tests:
        problems.append("no test ran")
    print(f"{tests} tests in {len(ended)} packages")
    return finish(problems, skipped, expected(system, "any"))


def pytest(path):
    cases = list(ET.parse(path).iter("testcase"))
    skipped = {skip.get("message", "") for case in cases for skip in case.iter("skipped")}
    print(f"{len(cases)} tests")
    return finish([] if cases else ["no test ran"], skipped, expected("pytest"))


def browser_tests(path):
    """The tests of a Playwright report: (project, file, line, title) and the test."""
    def walk(suite):
        for spec in suite.get("specs", []):
            for test in spec["tests"]:
                yield (test["projectName"], spec["file"], spec["line"], spec["title"]), test
        for inner in suite.get("suites", []):
            yield from walk(inner)

    return [found for suite in json.loads(Path(path).read_text())["suites"] for found in walk(suite)]


def e2e(results, listed):
    problems, skipped = [], set()
    ran = browser_tests(results)
    for (project, file, line, title), test in ran:
        name = f"[{project}] {file}:{line} {title}"
        if test["status"] == "skipped":
            reasons = {note.get("description") or "" for note in test["annotations"] if note["type"] in ("skip", "fixme")}
            skipped |= reasons or {f"{name} (it never ran)"}
        elif test["status"] != "expected":
            problems.append(f"{test['status']}: {name}")
    # Counted, since the same line can make several tests of one title.
    planned = Counter(name for name, _ in browser_tests(listed))
    actual = Counter(name for name, _ in ran)
    for detail, difference in (("no shard ran", planned - actual), ("unexpected extra run", actual - planned)):
        problems += [f"{detail} [{name[0]}] {name[1]}:{name[2]} {name[3]}" for name in sorted(difference.elements())]
    print(f"{len(ran)} tests")
    return finish(problems, skipped, expected("e2e"))


if __name__ == "__main__":
    sys.exit({"go": go, "pytest": pytest, "e2e": e2e}[sys.argv[1]](*sys.argv[2:]))
