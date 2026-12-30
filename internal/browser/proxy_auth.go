package browser

import (
	"context"
	"errors"
	"strings"
	"time"
)

func (c *chromium) waitProxyAuth(ctx context.Context) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		var targets struct{ TargetInfos []targetInfo }
		if err := c.pipe.call(ctx, "", "Target.getTargets", nil, &targets); err != nil {
			return errors.New("Chromium could not initialize private proxy authentication")
		}
		for _, target := range targets.TargetInfos {
			if target.Type == "service_worker" && strings.HasPrefix(target.URL, "chrome-extension://") &&
				strings.HasSuffix(target.URL, "/auth.js") && c.proxyAuthReady(ctx, target.TargetID) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("Chromium did not enable private proxy authentication")
		case <-tick.C:
		}
	}
}

func (c *chromium) proxyAuthReady(ctx context.Context, id string) bool {
	var attached struct{ SessionID string }
	err := c.pipe.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &attached)
	if err != nil {
		return false
	}
	defer func() {
		_ = c.pipe.call(ctx, "", "Target.detachFromTarget", map[string]string{"sessionId": attached.SessionID}, nil)
	}()
	var result struct{ Result struct{ Value bool } }
	err = c.pipe.call(ctx, attached.SessionID, "Runtime.evaluate", map[string]string{
		"expression": "globalThis.chrome?.webRequest?.onAuthRequired?.hasListeners() ?? false",
	}, &result)
	return err == nil && result.Result.Value
}
