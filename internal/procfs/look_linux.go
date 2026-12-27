package procfs

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Variables reads the named variables from the environment that a process was started with. All
// else in there, which can be secret, is dropped at once, and no error quotes any of it.
func Variables(pid int, names ...string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	found := map[string]string{}
	for variable := range bytes.SplitSeq(raw, []byte{0}) {
		name, value, _ := bytes.Cut(variable, []byte("="))
		if slices.Contains(names, string(name)) {
			found[string(name)] = string(value)
		}
	}
	return found, nil
}

// Args are the arguments of a process, its name first.
func Args(pid int) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00"), nil
}

// Program is the name of the file that a process runs.
func Program(pid int) (string, error) {
	path, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err != nil {
		return "", err
	}
	return filepath.Base(strings.TrimSuffix(path, " (deleted)")), nil
}
