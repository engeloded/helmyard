#!/usr/bin/env python3
"""Runs a build of this repository beside an installed one, with nothing in common:

  scripts/instance.py start bin/PROGRAM [--real claude|codex]
  scripts/instance.py restart FOLDER
  scripts/instance.py stop FOLDER

start prints the folder of the instance. FOLDER/app is the program with the settings of the instance:
"FOLDER/app login" gives a link for a browser, "FOLDER/app launch --agent NAME" starts a session. The
agents "claude" and "codex" are made-up ones of the browser tests, which cost nothing. restart reads
FOLDER/config.yaml again and leaves the sessions alone.

With --real the agent "real" is the installed program. It needs the user's login, so it runs in the
user's home and COSTS MODEL TURNS. Its hooks are given for the run only: no settings of the user change.
"""
import argparse
import json
import os
import shlex
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
RECORD = "instance.json"
SYSTEM_PATH = "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin"
# Commands that change the services, the agents' settings or the network of the user.
REFUSED = "install|uninstall|update|hooks|editor|browser|remote|network"
START_SECONDS = 20
STOP_SECONDS = 15


def environment(folder, prefix, real):
    wanted = {
        "HOME": str(folder / "home"),
        "PATH": SYSTEM_PATH,
        "SHELL": "/bin/sh",
        "LANG": "C.UTF-8",
        "TERM": "xterm-256color",
        "HISTFILE": "/dev/null",
        f"{prefix}_CONFIG": str(folder / "config.yaml"),
        f"{prefix}_DATA_DIR": str(folder / "data"),
        f"{prefix}_TMUX_DIR": str(folder / "run"),
    }
    if real:
        wanted |= {name: os.environ[name] for name in ("HOME", "PATH", "USER") if name in os.environ}
    return wanted


def real_command(agent, program, env, folder):
    """The installed agent, with the hooks of this build and none of the user's settings."""
    files = {"claude": folder / "claude-hooks.json", "codex": folder / "codex-hooks.json"}
    # With the user's home the hooks would run the installed program and not this build.
    subprocess.run([program, "hooks", "install", "--claude-settings", files["claude"], "--codex-hooks", files["codex"]],
                   env=env | {"HOME": str(folder / "home")}, check=True, stdout=subprocess.DEVNULL)
    if agent == "claude":
        return ["claude", "--setting-sources", "project,local", "--strict-mcp-config", "--settings", str(files["claude"])]
    command = ["codex", "--dangerously-bypass-hook-trust", "--disable", "memories", "-c", "check_for_update_on_startup=false",
               "-c", "projects={%s={trust_level=\"trusted\"}}" % json.dumps(str(folder / "work"))]
    for event, entries in json.loads(files["codex"].read_text())["hooks"].items():
        # A JSON text is a TOML one too.
        hooks = ["{matcher=\".*\",hooks=[{type=\"command\",command=%s,timeout=5}]}" % json.dumps(hook["command"])
                 for entry in entries for hook in entry["hooks"]]
        command += ["-c", f"hooks.{event}=[{','.join(hooks)}]"]
    return command


def configuration(agents):
    lines = [f"  {name}: {{ harness: {harness}, command: {json.dumps(command)} }}" for name, harness, command in agents]
    return "\n".join(["agents:", *lines, f"default_agent: {agents[0][0]}", ""])


def wrapper(env, program):
    settings = " ".join(shlex.quote(f"{name}={value}") for name, value in env.items())
    return (f"#!/bin/sh\ncase \"$1\" in {REFUSED})\n"
            f"    echo \"app: $1 is not in an instance: it would change things of the user\" >&2\n    exit 2 ;;\nesac\n"
            f"exec env -i {settings} {shlex.quote(str(program))} \"$@\"\n")


def serve(program, env, folder):
    """Starts the daemon at a free port and returns its address."""
    with open(folder / "daemon.log", "w") as log:
        daemon = subprocess.Popen([program, "serve", "--addr", "127.0.0.1:0"], env=env, cwd=folder, stdin=subprocess.DEVNULL,
                                  stdout=log, stderr=log, start_new_session=True)
    try:
        (folder / RECORD).write_text(json.dumps({"pid": daemon.pid}))
        for _ in range(START_SECONDS * 10):
            try:
                return json.loads((folder / "data" / "daemon.json").read_text())["address"]
            except (OSError, ValueError, KeyError):
                if daemon.poll() is not None:
                    break
            time.sleep(0.1)
        sys.exit("instance.py: the program did not start:\n" + (folder / "daemon.log").read_text())
    except BaseException:
        # It has a session of its own, so nobody else ends it.
        daemon.terminate()
        try:
            daemon.wait(STOP_SECONDS)
        except subprocess.TimeoutExpired:
            daemon.kill()
            daemon.wait()
        raise


def start(program, real):
    program = Path(program).resolve()
    if not os.access(program, os.X_OK):
        sys.exit(f"instance.py: no program at {program}: run \"make build\" first")
    # The names of its variables come from its name. With a wrong one it would use the user's own folders.
    if not (REPO / "cmd" / program.name).is_dir():
        sys.exit(f"instance.py: {program.name} is not a program of this repository: there is no cmd/{program.name}")
    made = subprocess.run([REPO / "scripts" / "dev.sh", "tmp", "instance"], cwd=REPO, check=True, capture_output=True, text=True)
    folder = Path(made.stdout.strip())
    try:
        for name in ("home", "data", "run", "work"):
            (folder / name).mkdir(mode=0o700)
        # A repository of its own, or the sessions would work in this one.
        subprocess.run(["git", "init", "-q", "-b", "main", folder / "work"], check=True)
        # A copy: a new build does not change it, and the folder in its path tells its process from others.
        copy = Path(shutil.copy2(program, folder))
        env = environment(folder, program.name.upper(), real)
        agents = [(kind, kind, [sys.executable, str(REPO / "web" / "e2e" / "fake-talk.py"), kind]) for kind in ("claude", "codex")]
        if real:
            agents = [("real", real, real_command(real, copy, env, folder))]
        (folder / "config.yaml").write_text(configuration(agents))
        (folder / "app").write_text(wrapper(env, copy))
        (folder / "app").chmod(0o700)
        address = serve(copy, env, folder)
    except BaseException:
        clear(folder)
        raise
    print(f"{folder}\nIt listens at {address}. A link for a browser: {folder}/app login\n"
          f"Folder for sessions: {folder}/work. When done: scripts/instance.py stop {folder}")


def runs(pid, folder):
    """Whether the process is the daemon of this folder, and not another one with its number."""
    # -ww: else ps cuts the line at the width of a terminal.
    shown = subprocess.run(["ps", "-ww", "-o", "command=", "-p", str(pid)], capture_output=True, text=True).stdout
    return f"{folder}/" in shown


def clear(folder):
    """Ends the tmux server of an instance and deletes its folder. Says whether that is gone."""
    socket = folder / "run" / "tmux.sock"
    if socket.exists():
        subprocess.run(["tmux", "-S", socket, "kill-server"], capture_output=True)
    for _ in range(20):  # the last shells write their files as they end
        shutil.rmtree(folder, ignore_errors=True)
        if not folder.exists():
            return True
        time.sleep(0.1)
    return False


def daemon_of(folder):
    try:
        return int(json.loads((folder / RECORD).read_text())["pid"])
    except (OSError, ValueError, KeyError):
        sys.exit(f"instance.py: no instance in {folder}")


def end_sessions(folder):
    """Lets the daemon end its sessions: an agent can outlive its terminal, and only the daemon finds it then."""
    def app(*words):
        done = subprocess.run([folder / "app", *words], capture_output=True, text=True)
        if done.returncode != 0:
            sys.exit(f"instance.py: \"app {' '.join(words)}\" failed. The instance was left: {folder}\n{done.stderr}")
        return done.stdout

    for session in json.loads(app("list", "--json"))["items"]:
        said = app("stop", session["id"])
        if said.strip() != "stopped":
            sys.exit(f"instance.py: session {session['id']} does not end. The instance was left: {folder}\n{said}")


def end_daemon(pid, folder):
    os.kill(pid, signal.SIGTERM)
    for _ in range(STOP_SECONDS * 10):
        if not runs(pid, folder):
            return
        time.sleep(0.1)
    sys.exit(f"instance.py: process {pid} does not end. Its folder was left: {folder}")


def restart(folder):
    folder = Path(folder).resolve()
    pid = daemon_of(folder)
    if runs(pid, folder):
        end_daemon(pid, folder)
    # Else the address of the one before would be taken for the new one's.
    (folder / "data" / "daemon.json").unlink(missing_ok=True)
    # The app sets the whole environment of the instance itself.
    print(f"It listens at {serve(folder / 'app', {'PATH': SYSTEM_PATH}, folder)}")


def stop(folder):
    folder = Path(folder).resolve()
    pid = daemon_of(folder)
    if runs(pid, folder):
        end_sessions(folder)
        end_daemon(pid, folder)
    if not clear(folder):
        sys.exit(f"instance.py: {folder} could not be removed")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    starting = commands.add_parser("start")
    starting.add_argument("program")
    starting.add_argument("--real", choices=("claude", "codex"))
    for name in ("restart", "stop"):
        commands.add_parser(name).add_argument("folder")
    given = parser.parse_args()
    # As with Ctrl-C: what was started is ended first.
    for end in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(end, lambda number, _frame: sys.exit(128 + number))
    if given.command == "start":
        start(given.program, given.real)
    elif given.command == "restart":
        restart(given.folder)
    else:
        stop(given.folder)


if __name__ == "__main__":
    main()
