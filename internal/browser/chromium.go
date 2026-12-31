package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	browserruntime "github.com/engeloded/helmyard/internal/browser/runtime"
)

type chromium struct {
	pipe      *cdpPipe
	proxy     *childProxy
	cmd       *exec.Cmd
	done      chan struct{}
	closeOnce sync.Once
	events    <-chan cdpEvent
	root      *pageTarget
}

type pageTarget struct {
	ID      string
	Session string
}

func launchChromium(ctx context.Context, pair browserruntime.Pair, profile, scratch string, policy scope) (*chromium, error) {
	proxy, err := newChildProxy(policy)
	if err != nil {
		return nil, err
	}
	child, err := startChromium(pair.Executable, profile, scratch, proxy)
	if err != nil {
		proxy.close()
		return nil, err
	}
	if err := child.initialize(ctx, pair); err != nil {
		child.close()
		return nil, err
	}
	return child, nil
}

func startChromium(executable, profile, scratch string, proxy *childProxy) (*chromium, error) {
	for _, dir := range []string{profile, scratch} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	extension, err := proxyExtension(scratch, proxy)
	if err != nil {
		return nil, err
	}
	readCommand, writeCommand, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer readCommand.Close()
	readEvent, writeEvent, err := os.Pipe()
	if err != nil {
		_ = writeCommand.Close()
		return nil, err
	}
	defer writeEvent.Close()

	cmd := exec.Command(executable, chromiumArgs(profile, extension, proxy.address)...)
	cmd.ExtraFiles = []*os.File{readCommand, writeEvent}
	cmd.Dir = scratch
	cmd.Env = []string{"HOME=" + scratch, "TMPDIR=" + scratch, "XDG_CONFIG_HOME=" + scratch,
		"XDG_CACHE_HOME=" + scratch, "XDG_DATA_HOME=" + scratch, "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	if err := cmd.Start(); err != nil {
		_ = writeCommand.Close()
		_ = readEvent.Close()
		return nil, errors.New("Could not start the installed Chromium")
	}
	child := &chromium{pipe: newCDPPipe(writeCommand, readEvent), proxy: proxy, cmd: cmd, done: make(chan struct{})}
	child.events, _ = child.pipe.listenFor(browserEvent)
	go func() {
		_ = cmd.Wait()
		child.pipe.close()
		proxy.close()
		close(child.done)
	}()
	return child, nil
}

// Chromium puts a UNIX socket under TMPDIR, with a fixed small path limit.
func newChromiumScratch() (string, error) { return os.MkdirTemp("/tmp", "hy-chromium-") }

func chromiumArgs(profile, extension, proxy string) []string {
	args := []string{
		"--headless", "--enable-gpu", "--remote-debugging-pipe", "--user-data-dir=" + profile,
		"--proxy-server=http://" + proxy, "--proxy-bypass-list=<-loopback>",
		"--disable-quic", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--disable-extensions-except=" + extension, "--load-extension=" + extension,
		"--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--use-mock-keychain",
		"--disable-component-update", "--disable-sync", "--no-pings",
		"--disable-features=MediaRouter,OptimizationHints,AutofillServerCommunication,Prerender2",
		"--window-size=1000,700", "--disable-blink-features=FileSystemAccessLocal,DocumentPictureInPictureAPI",
	}
	// The isolated Linux child has no X display for GL autodetection.
	if runtime.GOOS == "linux" {
		args = append(args, "--use-angle=vulkan")
	}
	return append(args, "about:blank")
}

// Chromium only accepts proxy credentials through a challenge. This private extension answers
// challenges from the owned proxy and leaves a website's ordinary authentication alone.
func proxyExtension(scratch string, p *childProxy) (string, error) {
	dir := filepath.Join(scratch, "proxy-auth")
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	const manifest = `{"manifest_version":3,"name":"Helmyard Browser proxy","version":"1.0","permissions":["webRequest","webRequestAuthProvider"],"host_permissions":["<all_urls>"],"background":{"service_worker":"auth.js"}}`
	_, port, _ := net.SplitHostPort(p.address)
	source := fmt.Sprintf(`chrome.webRequest.onAuthRequired.addListener((details, respond) => {
		if (details.isProxy && details.challenger.host === '127.0.0.1' && details.challenger.port === %s) {
			respond({authCredentials:{username:'browser',password:%q}})
		} else {
			respond({})
		}
	}, {urls:['<all_urls>']}, ['asyncBlocking']);`, port, p.password)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.js"), []byte(source), 0600); err != nil {
		return "", err
	}
	return dir, nil
}

func (c *chromium) close() {
	c.closeOnce.Do(func() {
		c.proxy.close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = c.pipe.call(ctx, "", "Browser.close", nil, nil)
		select {
		case <-c.done:
		case <-ctx.Done():
			_ = c.cmd.Process.Kill()
			<-c.done
		}
		c.pipe.close()
	})
}

type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	URL      string `json:"url"`
	OpenerID string `json:"openerId"`
}

type attachment struct {
	Session string     `json:"sessionId"`
	Info    targetInfo `json:"targetInfo"`
	Waiting bool       `json:"waitingForDebugger"`
}

func (c *chromium) initialize(ctx context.Context, pair browserruntime.Pair) error {
	var version struct{ Product, Revision string }
	if err := c.pipe.call(ctx, "", "Browser.getVersion", nil, &version); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("Chromium timed out opening its private debugger pipe")
		}
		return errors.New("Chromium ended before opening its private debugger pipe")
	}
	if version.Product != "Chrome/"+pair.Version ||
		strings.TrimPrefix(version.Revision, "@") != strings.TrimPrefix(pair.Revision, "@") {
		return errors.New("The installed Chromium does not match its pinned revision")
	}
	if err := c.waitProxyAuth(ctx); err != nil {
		return err
	}
	if err := c.pipe.call(ctx, "", "Browser.setDownloadBehavior", map[string]any{"behavior": "deny", "eventsEnabled": true}, nil); err != nil {
		return err
	}
	if err := c.pipe.call(ctx, "", "Target.setDiscoverTargets", map[string]any{
		"discover": true, "filter": []map[string]any{{"type": "page"}, {"exclude": true}},
	}, nil); err != nil {
		return err
	}
	if err := c.autoAttach(ctx, "", "page"); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-c.events:
			if !ok {
				return errCDPClosed
			}
			if event.Method != "Target.attachedToTarget" || event.Session != "" {
				continue
			}
			var a attachment
			if json.Unmarshal(event.Params, &a) != nil || a.Info.Type != "page" {
				continue
			}
			if err := c.prepareTarget(ctx, a); err != nil {
				return err
			}
			c.root = &pageTarget{ID: a.Info.TargetID, Session: a.Session}
			return nil
		}
	}
}

func (c *chromium) autoAttach(ctx context.Context, session, targetType string) error {
	return c.pipe.call(ctx, session, "Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true,
		"filter": []map[string]any{{"type": targetType}, {"exclude": true}},
	}, nil)
}

func (c *chromium) prepareTarget(ctx context.Context, a attachment) error {
	session := a.Session
	if err := c.pipe.call(ctx, session, "Page.setInterceptFileChooserDialog", map[string]any{"enabled": true, "cancel": true}, nil); err != nil {
		return err
	}
	if err := c.autoAttach(ctx, session, "iframe"); err != nil {
		return err
	}
	if err := c.pipe.call(ctx, session, "Page.enable", nil, nil); err != nil {
		return err
	}
	if a.Waiting {
		return c.pipe.call(ctx, session, "Runtime.runIfWaitingForDebugger", nil, nil)
	}
	return nil
}

// createPage uses a separate window so resizing and input focus stay local to
// the page. The process-wide auto-attach pauses it until protections are enabled.
func (c *chromium) createPage(ctx context.Context) (*pageTarget, error) {
	events, stop := c.pipe.listenFor(func(e cdpEvent) bool {
		return e.Method == "Target.attachedToTarget" && e.Session == ""
	})
	defer stop()
	var result struct {
		ID string `json:"targetId"`
	}
	err := c.pipe.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "newWindow": true}, &result)
	if err != nil {
		return nil, err
	}
	target, err := c.awaitPage(ctx, events, result.ID)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = c.closeTarget(cleanup, result.ID)
	}
	return target, err
}

func (c *chromium) awaitPage(ctx context.Context, events <-chan cdpEvent, id string) (*pageTarget, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case event, ok := <-events:
			if !ok {
				return nil, errCDPClosed
			}
			var a attachment
			if json.Unmarshal(event.Params, &a) != nil || a.Info.TargetID != id {
				continue
			}
			if err := c.prepareTarget(ctx, a); err != nil {
				return nil, err
			}
			return &pageTarget{ID: a.Info.TargetID, Session: a.Session}, nil
		}
	}
}

func (c *chromium) closeTarget(ctx context.Context, id string) error {
	var result struct{ Success bool }
	if err := c.pipe.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": id}, &result); err != nil {
		return err
	}
	if !result.Success {
		return errors.New("Chromium could not close this page")
	}
	return nil
}
