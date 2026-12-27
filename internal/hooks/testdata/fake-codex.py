#!/usr/bin/python3
"""The part of "codex app-server" that the hooks and the agents' settings need, for tests: hooks/list,
model/list, config/read and config/batchWrite, as Codex 0.180 answers them. It works in $CODEX_HOME, or else ~/.codex, only. A file "fake-mode"
there changes it: "old" knows no hooks, "off" lists none, "stubborn" writes no approval, "busy"
has its configuration changed by another, "strict" refuses every change."""
import hashlib, json, os, re, sys

try:
    import tomllib
except ModuleNotFoundError:  # the python3 of macOS is older than 3.11: take that of Homebrew
    newer = [p for p in ("/opt/homebrew/bin/python3", "/usr/local/bin/python3") if os.path.exists(p) and p != sys.executable]
    if not newer or os.environ.get("FAKE_CODEX_AGAIN"):
        sys.exit("fake-codex.py needs Python 3.11 or later")
    os.execve(newer[0], [newer[0], *sys.argv], {**os.environ, "FAKE_CODEX_AGAIN": "1"})

HOME = os.environ.get("CODEX_HOME") or os.path.expanduser("~/.codex")
CONFIG, HOOKS = os.path.join(HOME, "config.toml"), os.path.join(HOME, "hooks.json")
NAMES = {"Stop": ("stop", "stop"), "PermissionRequest": ("permissionRequest", "permission_request")}


def read(path):
    try:
        with open(path) as f:
            return f.read()
    except FileNotFoundError:
        return ""


MODE = read(os.path.join(HOME, "fake-mode")).strip()


def sha(text):
    return "sha256:" + hashlib.sha256(text.encode()).hexdigest()


def hooks():
    found = []
    for event, entries in json.loads(read(HOOKS) or "{}").get("hooks", {}).items():
        for i, entry in enumerate(entries):
            for j, hook in enumerate(entry["hooks"]):
                name, short = NAMES[event]
                key, now = f"{HOOKS}:{short}:{i}:{j}", sha(json.dumps([event, hook], sort_keys=True))
                block = re.search(re.escape(f'[hooks.state."{key}"]\n') + r"((?:\w.*\n)*)", read(CONFIG))
                state = block.group(1) if block else ""
                trust = "trusted" if now in state else "modified" if "trusted_hash" in state else "untrusted"
                found.append({"key": key, "eventName": name, "handlerType": "command", "command": hook["command"], "sourcePath": HOOKS,
                              "source": "user", "enabled": "enabled = false" not in state, "isManaged": False, "currentHash": now, "trustStatus": trust})
    return found


def edit(text, path, value):
    """The text with one value set, or taken out: enough of TOML for the tests' files."""
    path = path.split(".")
    if path[0] == "mcp_servers" and len(path) == 2:
        text = re.sub(re.escape(f"[mcp_servers.{path[1]}]") + r"\n(?:[^\[\n].*\n|\n)*", "", text)
        lines = [f"{key} = {json.dumps(one)}\n" for key, one in (value or {}).items()]
        return text + (f"[mcp_servers.{path[1]}]\n" + "".join(lines) if value else "")
    table, key = ".".join(path[:-1]), path[-1]
    head = f"[{table}]\n" if table else ""
    start = text.find(head)
    if start < 0:
        text, start = text + head, len(text)
    start += len(head)
    end = re.search(r"^\[|\Z", text[start:], re.M).start() + start
    block = text[start:end]
    line = "" if value is None else f"{key} = {json.dumps(value)}"
    old = re.compile(rf"^{key}\s*=\s*(?:\"[^\"]*\"|[^\s#]+)", re.M)
    if value is None:
        block = re.sub(rf"^{key}\s*=.*\n", "", block, flags=re.M)
    elif old.search(block):
        block = old.sub(lambda _: line, block)
    else:
        block = line + "\n" + block
    return text[:start] + block + text[end:]


MODELS = [{"model": "gpt-big", "displayName": "GPT Big", "description": "Large.", "hidden": False,
           "supportedReasoningEfforts": [{"reasoningEffort": e} for e in ("low", "high", "ultra")]},
          {"model": "gpt-old", "displayName": "Old", "description": "", "hidden": True, "supportedReasoningEfforts": []}]


def answer(method, params):
    if method == "initialize":
        return {"codexHome": HOME}
    if method == "hooks/list" and MODE != "old":
        return {"data": [{"cwd": params["cwds"][0], "hooks": [] if MODE == "off" else hooks(), "warnings": [], "errors": []}]}
    if method == "model/list":
        return {"data": MODELS}
    if method == "config/read":
        try:
            config = tomllib.loads(read(CONFIG))
        except tomllib.TOMLDecodeError as error:
            raise ValueError(f"failed to read configuration layers: {CONFIG}:2:7: {read(CONFIG)}") from error
        layer = {"name": {"type": "user", "file": CONFIG, "profile": None}, "version": sha(read(CONFIG)), "config": config}
        if MODE == "busy":
            with open(CONFIG, "a") as f:
                f.write("# another\n")
        return {"layers": [layer]}
    if method == "config/batchWrite":
        if params["expectedVersion"] != sha(read(CONFIG)):
            raise ValueError("Configuration was modified since last read.")
        if MODE == "strict":
            raise ValueError("Invalid configuration: " + read(CONFIG))
        text = read(CONFIG)
        if params["edits"][0]["keyPath"] != "hooks.state":
            for one in params["edits"]:
                text = edit(text, one["keyPath"], one["value"])
            tomllib.loads(text)
            with open(CONFIG, "w") as f:
                f.write(text)
        elif MODE != "stubborn":
            for key, state in params["edits"][0]["value"].items():
                head = f'[hooks.state."{key}"]\n'
                line = f'trusted_hash = "{state["trusted_hash"]}"\n'
                if head in text:
                    text = re.sub(re.escape(head) + r"((?:enabled.*\n)?)(?:trusted_hash.*\n)?", lambda m: head + m.group(1) + line, text)
                else:
                    text += "\n" + head + line
            with open(CONFIG, "w") as f:
                f.write(text)
        return {"status": "ok"}
    raise ValueError(f"Invalid request: unknown variant `{method}`")


if sys.argv[1:] != ["app-server"]:
    sys.exit("only app-server")
for line in sys.stdin:
    request = json.loads(line)
    if "id" not in request:
        continue
    print(json.dumps({"method": "remoteControl/status/changed", "params": {}}))
    try:
        reply = {"id": request["id"], "result": answer(request["method"], request["params"])}
    except ValueError as error:
        reply = {"id": request["id"], "error": {"code": -32600, "message": str(error)}}
    print(json.dumps(reply), flush=True)
