// Package tasks is the ticket engine, a Python program that SessionBay carries inside itself.
package tasks

import "embed"

// Files are the start file, the engine and the list of the MCP server's packages. The tests
// are not part of it.
//
//go:embed taskctl.py requirements.txt requirements-macos.txt sessionbay_tasks/*.py
var Files embed.FS
