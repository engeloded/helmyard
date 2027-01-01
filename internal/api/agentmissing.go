package api

import (
	"cmp"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
)

// restartToUse is said of an agent that the file has and the daemon has not loaded.
const restartToUse = "restart SessionBay to use it"

// unavailableAgent is a configured agent that cannot be started now, and why.
type unavailableAgent struct {
	Name    string        `json:"name"`
	Harness store.Harness `json:"harness"`
	Reason  string        `json:"reason"`
	// pending means that only a restart is missing.
	pending bool
}

func programOf(a config.Agent) string {
	if len(a.Command) > 0 {
		return a.Command[0]
	}
	return string(a.Harness)
}

func notFound(program string) string {
	if words := strings.Fields(program); len(words) > 1 && (!filepath.IsAbs(program) || strings.Contains(program, " -")) {
		return fmt.Sprintf("%q is written as one program name, and there is no such program: give the program and its arguments apart, as command: [%s], or type the command line again in Settings", program, strings.Join(words, ", "))
	}
	if filepath.IsAbs(program) {
		return program + " was not found or cannot be run"
	}
	return program + " was not found in the PATH of your login shell; use its full path (an alias or a shell function cannot be run)"
}

// fileConfig is the configuration as the file has it now, nil when it cannot be read.
func (s *Server) fileConfig() *config.Config {
	file, err := config.ReadFile(s.cfg.ConfigPath)
	if err != nil {
		return nil // the Settings say what is wrong with the file
	}
	c, err := config.Parse(file.Text, s.cfg.ConfigPath, s.cfg.Home)
	if err != nil {
		return nil
	}
	return c
}

// unavailable are the agents of the daemon and of the file that cannot be started, and the name of
// the default one when it is among them. The plain claude and codex, which are there without being
// asked for, are left out while they are not installed.
func (s *Server) unavailable() (out []unavailableAgent, defaultMissing string) {
	loaded, file := s.cfg.Config, s.fileConfig()
	if file == nil {
		file = loaded
	}
	chosen := ""
	if slices.Contains(file.Given, "default_agent") {
		chosen = file.DefaultAgent
	}
	add := func(a config.Agent, reason string, pending bool) {
		out = append(out, unavailableAgent{a.Name, a.Harness, reason, pending})
	}
	for _, a := range loaded.Agents {
		if s.onMachine(a) {
			continue
		}
		next, kept := file.Agent(a.Name)
		switch {
		case kept && programOf(next) != programOf(a) && s.onMachine(next):
			add(next, restartToUse, true)
		case a.Name != string(a.Harness) || len(a.Command) > 0 || a.Name == chosen:
			add(a, notFound(programOf(a)), false)
		}
	}
	for _, a := range file.Agents {
		if _, ok := loaded.Agent(a.Name); ok {
			continue
		}
		if s.onMachine(a) {
			add(a, restartToUse, true)
		} else if a.Name != string(a.Harness) || len(a.Command) > 0 || a.Name == chosen {
			add(a, notFound(programOf(a)), false)
		}
	}
	name := cmp.Or(chosen, loaded.DefaultAgent)
	if slices.ContainsFunc(out, func(a unavailableAgent) bool { return a.Name == name }) {
		defaultMissing = name
	}
	return out, defaultMissing
}

// refuseBrokenAgents makes a check fail for each agent that is new or changed against before and
// whose program is not found. One that was left as it is does not hold back other changes.
func (s *Server) refuseBrokenAgents(check *configCheck, next, before *config.Config) {
	for _, a := range next.Agents {
		was, ok := before.Agent(a.Name)
		plain := a.Name == string(a.Harness) && len(a.Command) == 0
		if plain || ok && reflect.DeepEqual(a, was) || s.onMachine(a) {
			continue
		}
		check.Valid, check.Settings, check.Changed = false, nil, []string{}
		check.Problems = append(check.Problems, configProblem{Path: "agents." + a.Name + ".command", Reason: notFound(programOf(a))})
	}
}

// refuseMissingDefault is for a start that names no agent: the chosen default is not replaced
// without saying so.
func (s *Server) refuseMissingDefault() error {
	c := s.cfg.Config
	if !slices.Contains(c.Given, "default_agent") {
		return nil
	}
	if a, ok := c.Agent(c.DefaultAgent); ok && !s.onMachine(a) {
		return invalidRequest("the default agent " + a.Name + " cannot be used: " + notFound(programOf(a)) + ". Name another agent")
	}
	return nil
}
