package procfs

import (
	"path/filepath"
	"slices"
	"strings"
)

// Variables reads the named variables from the environment that a process was started with, and
// nothing else of it. macOS keeps back that of its own programs, such as /bin/sh: they have none.
func Variables(pid int, names ...string) (map[string]string, error) {
	read, err := readProcargs(pid)
	if err != nil {
		return nil, err
	}
	found := map[string]string{}
	for _, variable := range read.Env {
		if name, value, _ := strings.Cut(variable, "="); slices.Contains(names, name) {
			found[name] = value
		}
	}
	return found, nil
}

// Args are the arguments of a process, its name first.
func Args(pid int) ([]string, error) {
	read, err := readProcargs(pid)
	return read.Argv, err
}

// Program is the name of the file that a process runs.
func Program(pid int) (string, error) {
	read, err := readProcargs(pid)
	if err != nil {
		return "", err
	}
	return filepath.Base(read.Exec), nil
}
