package doctor

import "github.com/engeloded/sessionbay/internal/tasks"

// tasks says nothing without the ticket engine, which is an option.
func (h *Host) tasks() []Check {
	if h.Tasks == nil {
		return nil
	}
	status, err := h.Tasks.Status()
	switch {
	case h.TasksOff:
		// Whatever state it is in: nothing runs it, so nothing of it is a fault.
		if err != nil || !status.Installed {
			return nil
		}
		return []Check{{Area: "tasks", Level: OK,
			Message: "installed, but switched off in config.yaml; sessionbay tasks uninstall removes it"}}
	case err != nil:
		return []Check{{"tasks", Fail, err.Error(), "sessionbay tasks install"}}
	case !status.Installed:
		return nil
	case status.Missing:
		return []Check{{"tasks", Fail, "the Python that runs it is gone: " + status.Python, "sessionbay tasks install"}}
	}
	message := "installed, with Python " + status.Version
	if status.MCP {
		message += " and the MCP server"
	}
	return []Check{{Area: "tasks", Level: OK, Message: message}}
}

// TasksStatus tells how the ticket engine is.
type TasksStatus interface{ Status() (tasks.Status, error) }
