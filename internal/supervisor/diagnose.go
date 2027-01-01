package supervisor

import (
	"github.com/engeloded/helmyard/internal/envelope"
	"github.com/engeloded/helmyard/internal/tmux"
)

// Program is the path of a program as a session would find it.
func (s *Supervisor) Program(name string) (string, error) {
	return FindProgram(name, s.pathOf(AgentSpec{}))
}

// ProgramEnv is the environment of a program that belongs to no session and no agent, such as one
// that is asked for tickets.
func (s *Supervisor) ProgramEnv() []string {
	return envelope.MergeEnv(s.cfg.Tmux.ClientEnv(), map[string]string{"PATH": s.cfg.SessionPath}, []string{tmux.SessionEnv, tmux.RunEnv})
}
