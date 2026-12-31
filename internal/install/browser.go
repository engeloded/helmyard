package install

import (
	"context"

	browserruntime "github.com/engeloded/helmyard/internal/browser/runtime"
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
	}
}

// A fresh terminal install can prepare graphics for a later installation from
// the setup wizard or Settings. An explicit --no-browser skips the offer.
func (in *installation) offerBrowserGraphics(ctx context.Context) {
	if in.h.Browser == nil || in.h.mac() || !in.h.Terminal || in.o.Browser != nil && !*in.o.Browser {
		return
	}
	if !in.fresh && !in.browser {
		return
	}
	if err := in.h.SetupBrowserGraphics(ctx); err != nil {
		in.h.say("warning: Browser graphics setup: %v", err)
	}
}
