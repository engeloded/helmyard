package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"runtime"

	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/install"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/update"
)

// editorOf is VS Code of the user that h describes.
func editorOf(h *install.Host) (*editor.Editor, error) {
	dataDir, err := install.DataDir(h.Home, h.Env)
	if err != nil {
		return nil, err
	}
	return &editor.Editor{
		Home: h.Home, DataDir: dataDir, RuntimeDir: h.Env["XDG_RUNTIME_DIR"], OS: goos, Arch: runtime.GOARCH,
		UID: h.UID, Env: service.UserEnv(h.Home, func(name string) string { return h.Env[name] }),
		Run: h.Run, Out: h.Out, Terminal: h.Terminal, Line: h.Line,
		Pin: editor.Pinned, Downloads: editor.Downloads, Client: http.DefaultClient,
	}, nil
}

// editorCommand installs VS Code for the browser, removes it or says how it is.
func editorCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	flags := flag.NewFlagSet("editor "+args[0], flag.ContinueOnError)
	var do func(context.Context, *editor.Editor) error
	switch args[0] {
	case "install":
		accept := flags.Bool("accept-vscode-license", false, "")
		do = func(ctx context.Context, e *editor.Editor) error { return installOrRepairEditor(ctx, e, *accept) }
	case "uninstall":
		do = func(ctx context.Context, e *editor.Editor) error {
			if err := e.Uninstall(ctx, false); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "VS Code is not installed.")
			return nil
		}
	case "status":
		do = func(ctx context.Context, e *editor.Editor) error { return editorStatus(ctx, e, stdout) }
	default:
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	return installer(flags, args[1:], stdout, stderr, func(ctx context.Context, h *install.Host) error {
		if h.UID == 0 {
			return fmt.Errorf("do not run this as root: it is for the user who runs it")
		}
		if args[0] != "status" {
			if err := h.OutsideEditor(); err != nil {
				return err
			}
		}
		e, err := editorOf(h)
		if err != nil {
			return err
		}
		return do(ctx, e)
	})
}

func installOrRepairEditor(ctx context.Context, e *editor.Editor, accept bool) error {
	state, err := editor.Read(e.DataDir)
	if err != nil {
		return err
	}
	if update.Newer(state.Version, e.Pin.Version) {
		return e.Repair(ctx, state.Version)
	}
	return e.Install(ctx, accept)
}

func editorStatus(ctx context.Context, e *editor.Editor, stdout io.Writer) error {
	status, err := e.Status(ctx)
	if err != nil {
		return err
	}
	if !status.Installed {
		fmt.Fprintln(stdout, "VS Code is not installed. To install it: sessionbay editor install")
		return nil
	}
	state := "running"
	if !status.Active || !status.Running() {
		state = "not running: see " + e.Look()
	}
	fmt.Fprintf(stdout, "VS Code %s: %s\n", status.Version, state)
	if update.Newer(status.Version, status.Pinned) {
		fmt.Fprintln(stdout, "To repair this version: sessionbay editor install")
	} else if status.Version != status.Pinned {
		fmt.Fprintf(stdout, "This SessionBay comes with %s: run sessionbay editor install\n", status.Pinned)
	}
	return nil
}
