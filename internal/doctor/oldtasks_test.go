package doctor_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/doctor"
)

// The single tasks block of an older version does nothing any more, and the page of the tickets is then just gone.
func TestTheOlderTasksBlockIsWarnedAbout(t *testing.T) {
	home := t.TempDir()
	cfg, err := config.Parse([]byte("tasks: {mode: jira, token: {env: PLANTED_TOKEN_NAME}, email: planted@example.com}\n"), filepath.Join(home, "config.yaml"), home)
	if err != nil {
		t.Fatal(err)
	}
	checks := doctor.Run(context.Background(), doctor.Options{Config: cfg, NoAgents: true})
	i := slices.IndexFunc(checks, func(c doctor.Check) bool { return c.Area == "tickets" })
	if i < 0 || checks[i].Level != doctor.Warn || !slices.Contains(cfg.Warnings, checks[i].Message) || strings.Contains(checks[i].String(), "planted") {
		t.Errorf("%v", checks)
	}
}
