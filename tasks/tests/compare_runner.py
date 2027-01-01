"""One process of the comparison: guards itself, checks where it is sent, then runs an engine.

``python -I compare_runner.py PLAN.json MODE ARGS...``. The plan names the engine and the one
clone that it may use. MODE is ``cli``, ``mcp``,
``components`` or ``spellings``, which gives the spellings that the old engine knows.
"""

from __future__ import annotations

import importlib.util
import json
import subprocess
import sys
from pathlib import Path

#: The exit code of a process that was sent to a wrong place, which no engine uses.
MISDIRECTED = 97
#: Where the source of this engine is told to work.
OLD_ROOT_ENV, OLD_TASKS_ENV = "TASK_CORE_DEVELOP_CHECKOUT", "TASK_CORE_TASKS_DIR"


def load_guard():
    spec = importlib.util.spec_from_file_location("write_guard", Path(__file__).with_name("write_guard.py"))
    guard = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(guard)
    guard.CHILD_PATH_ENV += [OLD_ROOT_ENV, OLD_TASKS_ENV]
    return guard


def _places_of_old(package):
    from task_core import cli, files_backend, mcp_server

    root = Path(cli._DEVELOP_CHECKOUT)
    mapping = getattr(files_backend, "_RELEASE_MAPPING_RELPATH", files_backend._RELEASE_CONTRACT_RELPATH)
    return package(cli), [
        root, cli._TASKS_DIR, Path(mcp_server._DEVELOP_CHECKOUT), mcp_server._TASKS_DIR,
        mcp_server._RELEASE_CONTRACT_PATH, root / files_backend._RELEASE_CONTRACT_RELPATH, root / mapping,
    ]


def _places_of_new(package):
    from sessionbay_tasks import cli
    from sessionbay_tasks.projects import Places, Registry

    projects = Registry.read(Places.from_environment()).projects.values()
    found = []
    for project in projects:
        found += [project.root, project.tasks_dir, project.labels.contract]
        found += [project.release.mapping] if project.release else []
    return package(cli), [place for place in found if place]


def _check(plan: dict) -> str | None:
    """Why this process may not run, None when all of its places are in its own clone."""
    clone = Path(plan["clone"]).resolve()
    engine = Path(plan["engine"]).resolve()
    module, places = (_places_of_old if plan["old"] else _places_of_new)(lambda cli: Path(cli.__file__))
    if not module.resolve().is_relative_to(engine):
        return f"the engine is {module}"
    if not places:
        return "there is no project"
    git_dir = subprocess.run(
        ["git", "-C", str(places[0]), "rev-parse", "--absolute-git-dir"], capture_output=True, text=True
    ).stdout.strip()
    for place in (*places, Path(git_dir or "/")):
        if not Path(place).resolve().is_relative_to(clone):
            return f"{place} is not in {clone}"
    return None


def main() -> int:
    plan = json.loads(Path(sys.argv[1]).read_text(encoding="utf-8"))
    mode, args = sys.argv[2], sys.argv[3:]
    load_guard().install([plan["clone"], plan["home"]])
    sys.path.insert(0, plan["engine"])
    problem = _check(plan)
    if problem:
        print(f"misdirected: {problem}", file=sys.stderr)
        return MISDIRECTED
    if plan["old"]:
        from task_core import cli, components, mcp_server

        normalize, serve = components.normalize_component, mcp_server.main
    else:
        from sessionbay_tasks import cli
        from sessionbay_tasks.projects import Places, Registry

        project = next(iter(Registry.read(Places.from_environment()).projects.values()))
        normalize, serve = project.components.normalize, lambda: cli.main(["mcp"])
    if mode == "spellings":
        print(json.dumps(sorted({*components._ALIASES, *components._ACRONYMS})))
        return 0
    if mode == "components":
        print(json.dumps([normalize(value) for value in json.load(sys.stdin)]))
        return 0
    return serve() if mode == "mcp" else cli.main(args)


if __name__ == "__main__":
    raise SystemExit(main())
