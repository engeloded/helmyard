package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/install"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/update"
)

// errSourceBuild refuses to replace a program that somebody built.
var errSourceBuild = errors.New("this is a build from the source (" + version + "), which is never updated by itself: run install.sh of a release")

// updateCommand updates to the newest release after asking. The app runs it too, with --to.
func updateCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	check := flags.Bool("check", false, "")
	yes := flags.Bool("yes", false, "")
	to := flags.String("to", "", "")
	return installer(flags, args, stdout, stderr, func(ctx context.Context, h *install.Host) error {
		if !update.IsRelease(version) {
			return errSourceBuild
		}
		source, err := update.NewSource(os.Getenv(update.SourceEnv))
		if err != nil {
			return err
		}
		if *to == "" {
			if *to, err = source.Latest(ctx); err != nil {
				return fmt.Errorf("the newest release could not be read: %w", err)
			}
			if !update.Newer(*to, version) {
				fmt.Fprintf(stdout, "SessionBay %s is up to date.\n", version)
				return nil
			}
			fmt.Fprintf(stdout, "SessionBay %s is available, %s is installed.\nRelease notes: %s\n", *to, version, source.Notes(*to))
		}
		if *check {
			return nil
		}
		if !*yes {
			if err := approve(h, stdout, *to); err != nil {
				return err
			}
		}
		program, err := os.Executable()
		if err != nil {
			return err
		}
		h.Run = runApart
		return install.Update(ctx, h, install.Upgrade{
			Program: program, Version: version, Commit: commit, To: *to,
			Fetch: func(ctx context.Context, path string) error {
				return source.Fetch(ctx, *to, goos, runtime.GOARCH, path)
			},
		})
	})
}

func approve(h *install.Host, stdout io.Writer, to string) error {
	if !h.Terminal {
		return errors.New("no terminal to ask: give --yes")
	}
	fmt.Fprintf(stdout, "Update to %s? Your sessions keep running. [y/N] ", to)
	line, err := bufio.NewReader(h.In).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" {
		return errors.New("cancelled, nothing was changed")
	}
	return nil
}

// runApart is service.Run in a process group of its own, which the keys of the terminal do not reach.
func runApart(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// releases looks for newer releases for the daemon. It is nil for a build from the source.
func releases(cfg *config.Config, dataDir string) (*update.Watcher, error) {
	if !update.IsRelease(version) {
		return nil, nil
	}
	source, err := update.NewSource(os.Getenv(update.SourceEnv))
	if err != nil {
		return nil, err
	}
	h, err := host(io.Discard)
	if err != nil {
		return nil, err
	}
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	self := service.Self{Manager: service.Manager{Run: service.Run}, PID: os.Getpid()}
	if goos == "darwin" {
		self.Launchd = &service.Launchd{Run: service.Run, UID: os.Getuid()}
	}
	return update.NewWatcher(update.Options{
		Current: version, Check: cfg.Updates.Check, Source: source, DataDir: dataDir,
		Ready: func(ctx context.Context) error {
			if err := install.Updatable(h, program); err != nil {
				return err
			}
			if err := self.Supervised(ctx); err != nil {
				return fmt.Errorf("%w: run sessionbay update in a terminal", err)
			}
			return nil
		},
		Launch: func(to string, ended func(error)) error { return launchUpdate(program, dataDir, to, ended) },
	}), nil
}

// launchUpdate runs the update as a process in a session of its own, since it restarts this daemon.
// Neither systemd (KillMode=process) nor launchd (AbandonProcessGroup) ends it with the daemon.
func launchUpdate(program, dataDir, to string, ended func(error)) error {
	folder := filepath.Join(dataDir, update.FolderName)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(folder, update.LogName), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close() // the process has its own
	cmd := exec.Command(program, "update", "--yes", "--to", to)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dataDir, log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { ended(cmd.Wait()) }()
	return nil
}
