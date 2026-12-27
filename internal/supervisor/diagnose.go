package supervisor

// Program is the path of a program as a session would find it.
func (s *Supervisor) Program(name string) (string, error) {
	return FindProgram(name, s.pathOf(AgentSpec{}))
}
