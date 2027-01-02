package tasks

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	oldestMinor = 11
	newestMinor = 20 // names to look for, not a limit
)

// The base of a virtual environment is asked for, since the environment can be gone tomorrow.
const askVersion = `import sys; print(sys.version_info[0], sys.version_info[1], getattr(sys, "_base_executable", "") or sys.executable)`

type python struct{ path, version string }

// probe asks a Python who it is.
func (t *Tasks) probe(ctx context.Context, path string) (python, error) {
	out, err := t.Run(ctx, path, "-I", "-c", askVersion)
	if err != nil {
		return python{}, fmt.Errorf("%s does not run: %w", path, err)
	}
	words := strings.SplitN(strings.TrimSpace(out), " ", 3)
	if len(words) != 3 || !filepath.IsAbs(words[2]) {
		return python{}, fmt.Errorf("%s does not answer as Python does", path)
	}
	major, majorErr := strconv.Atoi(words[0])
	minor, minorErr := strconv.Atoi(words[1])
	if err := errors.Join(majorErr, minorErr); err != nil {
		return python{}, fmt.Errorf("%s does not answer as Python does", path)
	}
	found := python{words[2], fmt.Sprintf("%d.%d", major, minor)}
	if major != 3 || minor < oldestMinor {
		return python{}, fmt.Errorf("%s is Python %s", path, found.version)
	}
	return found, nil
}

// find is the user's own python3, else the newest that has a version in its name.
func (t *Tasks) find(ctx context.Context) (python, error) {
	names := []string{"python3"}
	for minor := newestMinor; minor >= oldestMinor; minor-- {
		names = append(names, fmt.Sprintf("python3.%d", minor))
	}
	var reasons []string
	for _, name := range names {
		path, err := t.LookPath(name)
		if err != nil {
			continue
		}
		found, err := t.probe(ctx, path)
		if err == nil && !t.hasSQLite(ctx, found.path) {
			err = fmt.Errorf("%s has no SQLite module", path)
		}
		if err == nil {
			return found, nil
		}
		if ctx.Err() != nil {
			return python{}, ctx.Err()
		}
		reasons = append(reasons, err.Error())
	}
	found := "none was found"
	if len(reasons) > 0 {
		found = strings.Join(reasons, ", ")
	}
	return python{}, fmt.Errorf("tasks: Python 3.%d or later is needed (%s): install it with your package manager", oldestMinor, found)
}
