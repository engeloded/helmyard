package service

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
)

// UserEnv is what a job of launchd needs of a user's terminal: launchd gives it a short PATH and no
// locale. The PATH is that of getenv, with the usual folders after it.
func UserEnv(home string, getenv func(string) string) map[string]string {
	env := map[string]string{}
	var path []string
	for _, dir := range append(filepath.SplitList(getenv("PATH")), "/opt/homebrew/bin", "/usr/local/bin",
		filepath.Join(home, ".local", "bin"), "/usr/bin", "/bin", "/usr/sbin", "/sbin") {
		if filepath.IsAbs(dir) && !slices.Contains(path, dir) {
			path = append(path, dir)
		}
	}
	env["PATH"] = strings.Join(path, ":")
	env["LANG"] = cmp.Or(getenv("LANG"), "en_US.UTF-8")
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "SHELL"} {
		if value := getenv(name); value != "" {
			env[name] = value
		}
	}
	return env
}
