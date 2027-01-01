package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/browser"
)

func browserCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "setup" {
		fmt.Fprintln(stderr, "usage: sessionbay browser setup")
		return 2
	}
	if os.Getuid() == 0 {
		fmt.Fprintln(stderr, "run Browser setup as the account that runs SessionBay")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	dataDir, err := appdir.DataDir()
	if err == nil {
		err = setupBrowser(ctx, dataDir, stdout, browser.InstallRuntime, browser.RuntimeGraphics, func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			// Return Ctrl-C handling to the terminal before entering the interactive prompt.
			stop()
			h, err := host(stdout)
			if err != nil {
				return err
			}
			return h.SetupBrowserGraphics(context.Background())
		})
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func setupBrowser(ctx context.Context, dataDir string, out io.Writer,
	installRuntime func(context.Context, string) error,
	probeGraphics func(context.Context, string) (bool, error),
	offerGraphics func(context.Context) error,
) error {
	if err := installRuntime(ctx, dataDir); err != nil {
		return fmt.Errorf("install Chromium: %w", err)
	}
	hardware, err := probeGraphics(ctx, dataDir)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		fmt.Fprintf(out, "Could not verify hardware acceleration: %v\n", err)
		return nil
	}
	if hardware {
		fmt.Fprintln(out, "Hardware acceleration is active in this terminal session.")
		return nil
	}
	fmt.Fprintln(out, "Chromium is using software rendering.")
	return offerGraphics(ctx)
}
