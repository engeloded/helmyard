package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// What the engine is told by variables. It has the same names in its projects.py.
const (
	settingsEnv   = "SESSIONBAY_TASKS_SETTINGS"
	ownFoldersEnv = "SESSIONBAY_TASKS_OWN_FOLDERS"
	boardsEnv     = "SESSIONBAY_TASKS_BOARDS"
	serverEnv     = "SESSIONBAY_TASKS_SERVER"
)

// Start is the command that runs the engine.
type Start struct {
	Program   string
	Args, Env []string
}

// ownFolders says what is wrong with the names of the folders, which the engine gets in one list.
func (t *Tasks) ownFolders() error {
	for _, folder := range []string{t.ConfigDir, t.DataDir} {
		if strings.ContainsRune(folder, os.PathListSeparator) {
			return fmt.Errorf("tasks: the folder %s has a %q in its name", folder, os.PathListSeparator)
		}
	}
	return nil
}

// Start prepares the engine of this program with the arguments. After an upgrade of the
// program its engine is unpacked first, with the Python of the last one.
func (t *Tasks) Start(ctx context.Context, args, environ []string) (Start, error) {
	engine, list, err := t.hashes()
	if err != nil {
		return Start{}, err
	}
	r, err := t.read(engine)
	if err == nil && r == nil {
		r, err = t.adopt(ctx, engine)
	}
	if err != nil {
		return Start{}, err
	}
	if err := t.ownFolders(); err != nil {
		return Start{}, err
	}
	own := []string{t.ConfigDir, t.DataDir}
	// The environment of the MCP server is a full Python, so it serves all commands. Without it
	// the engine refuses to start the server: another Python may have other packages.
	program, server := t.environment(list, r.Version).python(), "1"
	if _, err := os.Stat(program); err != nil {
		program, server = r.Python, "0"
	}
	if _, err := os.Stat(program); err != nil {
		return Start{}, fmt.Errorf("tasks: the Python that ran it is gone (%s): %s", r.Python, installAdvice)
	}
	start := Start{Program: program, Args: append([]string{program, "-I", filepath.Join(t.enginePath(engine), startFile)}, args...)}
	for _, variable := range environ {
		name, _, _ := strings.Cut(variable, "=")
		if name != settingsEnv && name != ownFoldersEnv && name != boardsEnv && name != serverEnv {
			start.Env = append(start.Env, variable)
		}
	}
	start.Env = append(start.Env, settingsEnv+"="+SettingsDir(t.ConfigDir),
		ownFoldersEnv+"="+strings.Join(own, string(os.PathListSeparator)), boardsEnv+"="+t.path(boardsDir), serverEnv+"="+server)
	return start, nil
}

// adopt installs the engine of this program where another program's is installed.
func (t *Tasks) adopt(ctx context.Context, engine string) (r *record, err error) {
	if last, err := t.latest(); err != nil {
		return nil, err
	} else if last == nil {
		return nil, errors.New("SessionBay Tasks is not installed: " + installAdvice)
	}
	err = t.locked(ctx, func() error {
		if r, err = t.read(engine); err != nil || r != nil {
			return err // another process was faster
		}
		last, err := t.latest()
		if err != nil {
			return err
		}
		if last == nil {
			return errors.New("SessionBay Tasks was just removed")
		}
		found, err := t.probe(ctx, last.Python)
		if err != nil {
			return fmt.Errorf("tasks: %w: %s", err, installAdvice)
		}
		if err := t.unpack(engine); err != nil {
			return err
		}
		if err := t.save(engine, found); err != nil {
			return err
		}
		r, err = t.read(engine)
		return err
	})
	return r, err
}
