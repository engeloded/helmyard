"""A gh for the browser tests: it answers "gh api -i graphql" from the file that its first argument
names. No run may reach the real gh, which CI machines have in /usr/bin. All of it is made up."""

import json
import sys


def main() -> int:
    try:
        with open(sys.argv[1], encoding="utf-8") as file:
            world = json.load(file)
    except OSError:
        world = {}
    request = json.load(sys.stdin)
    if world.get("logged_out"):
        return 4
    pulls = world.get("pulls", [])
    quota = {"remaining": 4000}
    if "ids" in request["variables"]:
        wanted = request["variables"]["ids"]
        data = {"rateLimit": quota, "nodes": [pull for pull in pulls if pull["id"] in wanted]}
    else:
        reviews = world.get("reviews", [])
        data = {
            "rateLimit": quota,
            "viewer": {
                "login": "someone",
                "pullRequests": {"totalCount": len(pulls), "nodes": [{"id": pull["id"], "repository": {}} for pull in pulls]},
            },
            "asked": {"issueCount": len(reviews), "nodes": reviews},
        }
    sys.stdout.write("HTTP/2.0 200 OK\r\nContent-Type: application/json\r\n\r\n" + json.dumps({"data": data}))
    return 0


sys.exit(main())
