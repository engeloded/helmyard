package tasks

import "runtime"

// packageList names the MCP server's packages for this system. Each system has a list of its own, so that
// a change for one does not make the others install theirs again.
var packageList = packageListOn(runtime.GOOS)

func packageListOn(goos string) string {
	if goos == "darwin" {
		return "requirements-macos.txt"
	}
	return "requirements.txt"
}
