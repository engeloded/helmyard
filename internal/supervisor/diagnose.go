package supervisor

import (
	"context"
	"os"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// Program is the path of a program as a session would find it.
func (s *Supervisor) Program(name string) (string, error) {
	return FindProgram(name, s.pathOf(AgentSpec{}))
}

// ProgramVersion is the version reported by an agent's program.
func (s *Supervisor) ProgramVersion(ctx context.Context, program string) string {
	return s.versions.Of(ctx, program)
}

// Getenv is os.Getenv, but as a session has it: what the user's login shell says goes first, also
// that a variable is not set.
func (s *Supervisor) Getenv(name string) string {
	if value, asked := s.login.Load().env[name]; asked {
		return value
	}
	return os.Getenv(name)
}

// ProgramEnv is the environment in which a program that belongs to no session is asked something:
// with the PATH of a session, and without what the daemon keeps to itself.
func (s *Supervisor) ProgramEnv() []string {
	return envelope.MergeEnv(s.cfg.Tmux.ClientEnv(), map[string]string{pathName: s.pathOf(AgentSpec{})}, []string{tmux.SessionEnv, tmux.RunEnv})
}
