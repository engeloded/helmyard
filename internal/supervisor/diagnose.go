package supervisor

// Program is the path of a program as a session would find it.
func (s *Supervisor) Program(name string) (string, error) {
	return FindProgram(name, s.pathOf(AgentSpec{}))
}

// ProgramEnv is the environment in which a program that belongs to no session is asked something:
// with the PATH of a session, and without what the daemon keeps to itself.
func (s *Supervisor) ProgramEnv() []string {
	return append(s.cfg.Tmux.ClientEnv(), pathName+"="+s.pathOf(AgentSpec{}))
}
