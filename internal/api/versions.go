package api

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/harness"
)

// agentVersions are the programs of Claude Code and Codex that the configured agents run, each
// with its version and the newest one that SessionBay was tested with. An agent that runs another
// program, such as a wrapper, is taken to start the one of this machine.
func (s *Server) agentVersions(ctx context.Context) []doctor.AgentVersion {
	out := []doctor.AgentVersion{}
	if s.cfg.AgentVersion == nil || s.cfg.Programs == nil {
		return out
	}
	for _, a := range s.cfg.Config.Agents {
		if a.Harness.IsShell() || !s.onMachine(a) {
			continue
		}
		name := programOf(a)
		if filepath.Base(name) != string(a.Harness) {
			name = string(a.Harness)
		}
		program, err := s.cfg.Programs(name)
		if err != nil {
			continue
		}
		if i := slices.IndexFunc(out, func(v doctor.AgentVersion) bool { return v.Program == program }); i >= 0 {
			out[i].Agents = append(out[i].Agents, a.Name)
			continue
		}
		version := s.cfg.AgentVersion(ctx, program)
		if version == "" {
			continue
		}
		out = append(out, doctor.AgentVersion{Harness: a.Harness, Program: program, Version: version,
			Tested: harness.Tested(a.Harness), Newer: harness.NewerThanTested(a.Harness, version), Agents: []string{a.Name}})
	}
	return out
}

func (s *Server) versions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.agentVersions(r.Context())})
}
