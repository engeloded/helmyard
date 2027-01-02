"""Stands in for Claude and Codex: agent.py claude|codex, then the arguments the app gives.

It keeps a conversation as the real one does, answers "ready" to a prompt and waits. Each start
is a line in ~/starts.jsonl.
"""
import datetime
import json
import os
import sys
import uuid


def now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def append(path, *lines):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "a") as file:
        file.writelines(json.dumps(line) + "\n" for line in lines)


def after(args, *names):
    return next((args[args.index(name) + 1] for name in names if name in args[:-1]), None)


def claude(args):
    conversation = after(args, "--resume", "--session-id") or str(uuid.uuid4())
    with open("/proc/self/stat") as stat:
        start = stat.read().rsplit(")", 1)[1].split()[19]
    home = os.path.expanduser("~/.claude")
    append(f"{home}/sessions/{os.getpid()}.json", {"sessionId": conversation, "procStart": start})
    answer = {"stop_reason": "end_turn", "content": [{"type": "text", "text": "ready"}]}
    append(f"{home}/projects/test/{conversation}.jsonl", {"type": "assistant", "timestamp": now(), "message": answer})
    return conversation, None


def codex(args):
    conversation = after(args, "resume") or str(uuid.uuid4())
    path = os.path.expanduser(f"~/.codex/sessions/2030/01/02/rollout-2030-01-02T00-00-00-{conversation}.jsonl")
    meta = {"id": conversation, "cwd": os.getcwd(), "originator": "codex-tui", "source": "cli", "thread_source": "user"}
    done = {"type": "task_complete", "last_agent_message": "ready"}
    append(path, {"type": "session_meta", "timestamp": now(), "payload": meta},
           {"type": "event_msg", "timestamp": now(), "payload": done})
    return conversation, open(path, "a")  # Codex keeps it open


def main():
    mode, args = sys.argv[1], sys.argv[2:]
    if args[:1] in (["app-server"], ["--version"]):  # the app asks the agent something, and starts no conversation
        print("ready", flush=True)
        sys.stdin.read()
        return
    conversation, held = {"claude": claude, "codex": codex}[mode](args)
    append(os.path.expanduser("~/starts.jsonl"), {"conversation": conversation, "args": args, "pid": os.getpid()})
    print("ready", flush=True)
    for _ in sys.stdin:
        pass
    if held:
        held.close()


main()
