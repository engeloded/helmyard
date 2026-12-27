package hooks

import (
	"context"
	"io/fs"
	"path/filepath"
)

// What package agentconf needs too: it changes the same agents' files, by the same rules.

// ReadJSON reads a file that holds a JSON object. A missing one is an empty object, and raw is nil.
func ReadJSON(path string) (raw []byte, mode fs.FileMode, doc map[string]any, err error) {
	return load(path)
}

// PatchJSON is raw changed to hold doc. All that did not change stays byte for byte.
func PatchJSON(raw []byte, doc map[string]any) ([]byte, error) { return write(raw, doc) }

// Replace writes the file in one step, after a backup beside it, and only while it still holds
// old, which is nil for a file that is not there.
func Replace(path string, old, content []byte, mode fs.FileMode) error {
	return replace(path, old, content, mode)
}

// Backup copies the file beside it, and returns "" when there is none.
func Backup(path string) (string, error) { return keep(path) }

// Ask is one request to Codex's app-server.
type Ask func(method string, params, into any) error

// Talk runs Codex's app-server for the folder of its configuration while do asks it.
func (c Codex) Talk(ctx context.Context, dir string, do func(Ask) error) error {
	return c.talk(ctx, File{Path: filepath.Join(dir, "config.toml")}, func(s *codexTalk) error { return do(s.call) })
}

// EnvFor is env with the program's own folder in front of the PATH: an agent can be a script whose
// interpreter is beside it.
func EnvFor(program string, env []string) []string { return pathFirst(program, env) }
