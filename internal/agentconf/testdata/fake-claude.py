#!/usr/bin/python3
"""The part of Claude Code that the agents' settings need, for tests, as version 2.1.358 answers:
its models, and "claude mcp add-json" and "remove" for the user. It works in $CLAUDE_CONFIG_DIR or $HOME only."""
import json, os, sys

STATE = os.path.join(os.environ.get("CLAUDE_CONFIG_DIR") or os.environ["HOME"], ".claude.json")
LEVELS = ["low", "medium", "high", "xhigh", "max"]
MODELS = [
    {"value": "default", "resolvedModel": "claude-opus-5-6", "displayName": "Default", "description": "The default.", "supportedEffortLevels": LEVELS},
    {"value": "opus", "resolvedModel": "claude-opus-5-6", "displayName": "Opus", "description": "Complex work.", "supportedEffortLevels": LEVELS},
    {"value": "haiku", "resolvedModel": "claude-haiku-5-5", "displayName": "Haiku", "description": "Quick answers.", "supportedEffortLevels": LEVELS},
]

args = sys.argv[1:]
if args[:1] == ["-p"]:
    if "--strict-mcp-config" not in args or '{"disableAllHooks":true}' not in args:
        sys.exit("it would run hooks and MCP servers")
    for line in sys.stdin:
        print(json.dumps({"type": "system"}))
        print(json.dumps({"type": "control_response", "response": {"response": {"models": MODELS, "account": {"email": "SECRET"}}}}), flush=True)
    sys.exit()
if args[:1] != ["mcp"] or args[2:4] != ["--scope", "user"]:
    sys.exit("only models and mcp")
state = json.load(open(STATE)) if os.path.exists(STATE) else {}
servers = state.setdefault("mcpServers", {})
if args[1] == "add-json":
    servers[args[4]] = json.loads(args[5])
elif servers.pop(args[4], None) is None:
    sys.exit(1)
with open(STATE, "w") as f:
    json.dump(state, f)
