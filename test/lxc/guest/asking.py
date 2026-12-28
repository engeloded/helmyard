"""The agents of the suite: agent.py, which can also ask for a permission and answer Codex's app-server.

A line "ask" makes Claude run its Notification hooks, as the real one does when it asks for a permission.
"""
import json
import os
import subprocess
import sys


def hooks(event, conversation, **more):
    home = os.environ.get("CLAUDE_CONFIG_DIR") or os.path.expanduser("~/.claude")
    try:
        with open(f"{home}/settings.json", encoding="utf-8") as file:
            groups = json.load(file).get("hooks", {}).get(event, [])
    except FileNotFoundError:
        groups = []
    told = json.dumps({"session_id": conversation, "hook_event_name": event, "cwd": os.getcwd(), **more})
    for hook in (one for group in groups for one in group["hooks"]):
        subprocess.run(hook["command"], shell=True, input=told, text=True, timeout=20, check=False)
    print(f"ran the hooks of {event} in {len(groups)} groups", flush=True)


def main():
    mode, args = sys.argv[1], sys.argv[2:]
    here = os.path.dirname(os.path.abspath(__file__))
    if args == ["app-server"]:
        os.execv(sys.executable, [sys.executable, f"{here}/fake-codex.py", "app-server"])
    if mode != "claude" or "-p" in args:
        os.execv(sys.executable, [sys.executable, f"{here}/agent.py", mode, *args])
    with open(f"{here}/agent.py", encoding="utf-8") as file:
        source = file.read().removesuffix("\nmain()\n")
    agent = {"__name__": "agent"}
    exec(compile(source, "agent.py", "exec"), agent)  # its last line runs it, so it cannot be imported
    conversation, _ = agent["claude"](args)
    agent["append"](os.path.expanduser("~/starts.jsonl"), {"conversation": conversation, "args": args, "pid": os.getpid()})
    print("ready", flush=True)
    for line in sys.stdin:
        if line.strip() == "ask":
            hooks("Notification", conversation, notification_type="permission_prompt", message="Claude needs your permission to use Bash")


main()
