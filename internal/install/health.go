package install

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

func (in *installation) health(ctx context.Context) error {
	return in.h.runs(ctx, in.p, in.o.Version, in.o.Commit)
}

// runs is nil when the daemon of this version answers.
func (h *Host) runs(ctx context.Context, p paths, version, commit string) error {
	api, err := h.Open(p.data)
	if err != nil {
		return err
	}
	raw, err := api.Do(ctx, http.MethodGet, "/api/healthz", nil)
	if err != nil {
		return err
	}
	var got struct{ Version, Commit string }
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	if got.Version != version || got.Commit != commit {
		return fmt.Errorf("the daemon says it is %q (%s)", got.Version, got.Commit)
	}
	return nil
}
