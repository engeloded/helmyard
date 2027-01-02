package tasks

import (
	"context"
	"os"
	"strings"
)

// Ready is whether a board can be used now, and what is missing.
type Ready struct {
	// Installed says that there is an install, and Usable that it starts.
	Installed, Usable bool
	// MCP says that the MCP server can start too.
	MCP bool
	// Version is the Python's that runs it or that an install would take, "" without one.
	Version string
	// Problem says why an install would be refused, in words for the user.
	Problem string
}

// Ready asks the Python that Start would run, and without a usable install the one that Install would
// take. It changes nothing.
func (t *Tasks) Ready(ctx context.Context) (Ready, error) {
	engine, list, err := t.hashes()
	if err != nil {
		return Ready{}, err
	}
	out := Ready{}
	// A record that cannot be read counts as none: an install writes it anew.
	r, err := t.read(engine)
	own := r != nil
	if err == nil && !own {
		r, _ = t.latest()
	}
	if r != nil {
		out.Installed = true
		server := t.environment(list, r.Version).python()
		_, noServer := os.Stat(server)
		program := r.Python
		if own && noServer == nil {
			program = server
		}
		// Another program's engine is replaced at the first start, which asks the recorded Python.
		if found, err := t.probe(ctx, program); err == nil && t.ownFolders() == nil && (!own || t.complete(t.enginePath(engine))) && t.hasSQLite(ctx, program) {
			out.Usable, out.Version = true, found.version
			if noServer == nil {
				_, err := t.Run(ctx, server, "-I", "-c", askServer)
				out.MCP = err == nil
			}
			if ctx.Err() != nil {
				return Ready{}, ctx.Err()
			}
			return out, nil
		}
	}
	found, err := t.find(ctx)
	if ctx.Err() != nil {
		return Ready{}, ctx.Err()
	}
	if err != nil {
		out.Problem = strings.TrimPrefix(err.Error(), "tasks: ")
		return out, nil
	}
	out.Version = found.version
	if err := t.ownFolders(); err != nil {
		out.Problem = strings.TrimPrefix(err.Error(), "tasks: ")
	} else if !t.hasSQLite(ctx, found.path) {
		if ctx.Err() != nil {
			return Ready{}, ctx.Err()
		}
		out.Problem = "Python " + found.version + " has no SQLite module (" + found.path + "): install the one of your package manager"
	}
	return out, nil
}

// hasSQLite says whether a Python has the one part of its library that the engine needs and that can be missing.
func (t *Tasks) hasSQLite(ctx context.Context, program string) bool {
	_, err := t.Run(ctx, program, "-I", "-c", askSQLite)
	return err == nil
}
