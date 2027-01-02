package install

import (
	"context"
	"time"

	"github.com/engeloded/sessionbay/internal/browser/hostgraphics"
	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

func (in *installation) askBrowser() error {
	if in.h.Browser == nil {
		return nil
	}
	status := browserruntime.New(in.p.data).Status()
	if !status.Supported || status.Installed {
		if !status.Supported && in.o.Browser != nil && *in.o.Browser {
			in.h.say("warning: Chromium for Browser is unavailable on this machine")
		}
		return nil
	}
	if in.o.Browser != nil {
		in.browser = *in.o.Browser
		return nil
	}
	if in.fresh && in.asks() && !in.o.DryRun {
		var err error
		in.browser, err = in.h.ask("Install Chromium "+status.Offered+" for Browser?", false)
		return err
	}
	return nil
}

func (in *installation) installBrowser(ctx context.Context) {
	if !in.browser {
		return
	}
	in.h.say("Installing Chromium for Browser…")
	if err := in.h.Browser(ctx, in.p.data); err != nil {
		in.h.say("warning: Browser: %v\nTo try again, open Settings → General → Browser.", err)
		return
	}
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if hostgraphics.Check(checkCtx, in.h.Run) != "" {
		in.h.say("Optional hardware acceleration needs host setup. Run: %s browser setup", in.command())
	}
}
