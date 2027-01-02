package supervisor

import (
	"slices"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// normalScreen reports that SessionBay is the one to keep the session's agent off the alternate
// screen. What the user chose for the agent wins.
func (s *Supervisor) normalScreen(spec AgentSpec, row store.Session) bool {
	if !s.cfg.NormalScreen {
		return false
	}
	return !harness.ScreenChosen(row.Harness, harness.ScreenSetup{
		ConfigDir: s.configDir(row), Cwd: row.Cwd, Command: spec.Command,
		HasEnv: func(name string) bool {
			for _, own := range []map[string]string{spec.Secrets, spec.Env, s.cfg.Env} {
				if _, ok := own[name]; ok {
					return true
				}
			}
			return s.login.Load().env[name] != "" && !slices.Contains(spec.Unset, name)
		},
	})
}
