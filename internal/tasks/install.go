package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	startFile = "taskctl.py"
	askServer = "import mcp.server.stdio"
	askSQLite = "import sqlite3"
)

// hashes name the engine that the program carries and its list of packages.
func (t *Tasks) hashes() (engine, list string, err error) {
	sum := sha256.New()
	err = t.eachFile(func(name string, content []byte) error {
		fmt.Fprintf(sum, "%s %d\n%s", name, len(content), content)
		if name == packageList {
			list = shortHash(content)
		}
		return nil
	})
	if err == nil && list == "" {
		err = errors.New("tasks: this program carries no engine")
	}
	return hex.EncodeToString(sum.Sum(nil))[:32], list, err
}

func shortHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])[:32]
}

// eachFile goes through the engine's files in the order of their names.
func (t *Tasks) eachFile(do func(name string, content []byte) error) error {
	return fs.WalkDir(t.Engine, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(t.Engine, name)
		if err != nil {
			return err
		}
		return do(name, content)
	})
}

// Install puts the engine in place, again too, and with mcp also the packages of the MCP
// server, which is the only part that uses the network.
func (t *Tasks) Install(ctx context.Context, mcp bool) error {
	engine, list, err := t.hashes()
	if err != nil {
		return err
	}
	found, err := t.find(ctx)
	if err != nil {
		return err
	}
	server := t.environment(list, found.version)
	err = t.locked(ctx, func() error {
		if err := t.unpack(engine); err != nil {
			return err
		}
		if err := t.save(engine, found); err != nil {
			return err
		}
		if !mcp {
			return nil
		}
		return t.installServer(ctx, server, found, filepath.Join(t.enginePath(engine), packageList))
	})
	if err != nil {
		return err
	}
	t.say("SessionBay Tasks is installed, with Python %s (%s).", found.version, found.path)
	if _, err := os.Stat(server.python()); err != nil {
		t.say("For the MCP server, which needs packages from the network: sessionbay tasks install --mcp")
	}
	return nil
}

func (t *Tasks) enginePath(engine string) string { return t.path(engineDir, engine) }

// unpack writes the engine into its folder, which exists only when it is complete. The lock is
// held. A folder that was changed since is replaced.
func (t *Tasks) unpack(engine string) error {
	target := t.enginePath(engine)
	if t.complete(target) {
		return nil
	}
	return t.stage(engineDir, target, func(stage string) error {
		return t.eachFile(func(name string, content []byte) error {
			path := filepath.Join(stage, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return os.WriteFile(path, content, 0o600)
		})
	})
}

func (t *Tasks) complete(folder string) bool {
	return t.eachFile(func(name string, content []byte) error {
		found, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name)))
		if err == nil && string(found) != string(content) {
			err = errors.New("changed")
		}
		return err
	}) == nil
}

// stage lets fill make a folder and puts it at target in one step. A failure leaves nothing,
// and what a cut left earlier goes now.
func (t *Tasks) stage(parent, target string, fill func(stage string) error) (err error) {
	folder := t.path(parent)
	if err := t.makeFolder(folder); err != nil {
		return err
	}
	left, err := filepath.Glob(filepath.Join(globEscape(folder), stagePattern))
	if err != nil {
		return err
	}
	for _, path := range left {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	stage, err := os.MkdirTemp(folder, stagePattern)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(fmt.Errorf("tasks: %w", err), os.RemoveAll(stage))
		}
	}()
	if err := fill(stage); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return os.Rename(stage, target)
}

var globEscape = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace

// save writes the record, which makes the engine count as installed.
func (t *Tasks) save(engine string, with python) error {
	if err := t.makeFolder(t.path(installedDir)); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(record{Python: with.path, Version: with.version, InstalledAt: time.Now().UTC()}, "", "  ")
	if err != nil {
		return err
	}
	path := t.recordPath(engine)
	temporary := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)) // the lock is held
	if err := os.WriteFile(temporary, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	return nil
}

// environment is a folder with the packages of the MCP server for one Python version.
type environment string

func (e environment) python() string { return filepath.Join(string(e), "bin", "python") }

func (t *Tasks) environment(list, version string) environment {
	return environment(t.path(mcpDir, shortHash([]byte(list+" "+version))))
}

// installServer downloads the packages. Each has to have the checksum of the list, and none is
// built here. One that works already is kept, without the network.
func (t *Tasks) installServer(ctx context.Context, at environment, with python, list string) error {
	if _, err := t.Run(ctx, at.python(), "-I", "-c", askServer); err == nil {
		return nil
	}
	t.say("Downloading the packages of the MCP server ...")
	return t.stage(mcpDir, string(at), func(stage string) error {
		noVenv := "Python " + with.version + " cannot make a virtual environment (on Debian and Ubuntu it needs the package python3-venv)"
		if out, err := t.Run(ctx, with.path, "-I", "-m", "venv", "--without-pip", stage); err != nil {
			return failed(ctx, noVenv, out, err)
		}
		in := environment(stage).python()
		// By itself, since venv keeps to itself why this fails.
		if out, err := t.Run(ctx, in, "-I", "-m", "ensurepip", "--upgrade", "--default-pip"); err != nil {
			return failed(ctx, noVenv, out, err)
		}
		if out, err := t.Run(ctx, in, "-I", "-m", "pip", "install", "--quiet", "--no-input", "--disable-pip-version-check",
			"--require-hashes", "--only-binary", ":all:", "--no-deps", "--requirement", list); err != nil {
			return failed(ctx, "the packages of the MCP server were not installed", out, err)
		}
		if out, err := t.Run(ctx, in, "-I", "-c", askServer); err != nil {
			return failed(ctx, "the packages of the MCP server do not work", out, err)
		}
		return nil
	})
}

// CommandError is a command of the install that failed. What the command printed can hold a login, such as one
// in the address of a package index, so only the command line shows it.
type CommandError struct {
	What    string
	Err     error
	printed string
}

func (e *CommandError) Error() string { return fmt.Sprintf("%s: %v: %s", e.What, e.Err, e.printed) }

func (e *CommandError) Unwrap() error { return e.Err }

// isFull finds the error of Python for a full disk or quota by its number, as its words can be in another language.
func isFull(out string) bool {
	return slices.ContainsFunc([]syscall.Errno{syscall.ENOSPC, syscall.EDQUOT}, func(one syscall.Errno) bool {
		return strings.Contains(out, fmt.Sprintf("[Errno %d]", int(one)))
	})
}

// failed is an error with the last lines that the command printed. A full disk is said in place of what.
func failed(ctx context.Context, what, out string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isFull(out) {
		what = "the disk is full, or holds as many files as it can: make room and install again"
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return &CommandError{What: what, Err: err, printed: strings.Join(lines[max(0, len(lines)-5):], "\n")}
}
