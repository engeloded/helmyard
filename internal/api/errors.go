package api

import (
	"errors"
	"log"
	"net/http"
	"syscall"

	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/servers"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

var errDaemonStopping = errors.New("the daemon is stopping")

// errParentEnded refuses a helper of a session that is over.
var errParentEnded = errors.New("the parent session has ended")

// apiError is the body of every refusal.
type apiError struct {
	Error     string      `json:"error"`
	Reason    string      `json:"reason,omitempty"`
	SessionID string      `json:"session_id,omitempty"`
	State     store.State `json:"state,omitempty"`
	// Folders are the repositories to choose from when one could not be read.
	Folders []string `json:"folders,omitempty"`
	// Unsure says that a change of a ticket was sent and no answer came: it may have happened.
	Unsure bool `json:"unsure,omitempty"`
	// Fields are a source's own reasons for the fields of a ticket that it refused, by field. They
	// are for the reader alone: never logged, and not kept.
	Fields map[string]string `json:"fields,omitempty"`
	// Command is what the user runs so that it works the next time.
	Command string `json:"command,omitempty"`
}

// invalidRequest is a fault of the request that the API itself found.
type invalidRequest string

func (e invalidRequest) Error() string { return string(e) }
func (e invalidRequest) Unwrap() error { return supervisor.ErrInvalid }

var conflicts = []struct {
	err    error
	reason string
}{
	{store.ErrBusy, "busy"},
	{supervisor.ErrStarting, "starting"},
	{supervisor.ErrStartQuestion, "start_question"},
	{supervisor.ErrStopping, "stopping"},
	{supervisor.ErrNotDead, "not_dead"},
	{supervisor.ErrNoConversation, "no_conversation"},
	{supervisor.ErrConversationOpen, "conversation_open"},
	{store.ErrConversationClaimed, "conversation_open"},
	{supervisor.ErrKeepsMode, "permission_mode"},
	{store.ErrStateChanged, "state_changed"},
	{store.ErrRunChanged, "state_changed"},
	{store.ErrLeaseLost, "state_changed"},
	{supervisor.ErrStopped, "stopped"},
	{supervisor.ErrNoTerminal, "no_attachable_terminal"},
	{supervisor.ErrNoStream, "view_unavailable"},
	{supervisor.ErrForeignTerminal, "foreign_terminal"},
	{errParentEnded, "parent_ended"},
	{mail.ErrEnded, "ended"},
	{mail.ErrIDTaken, "id_taken"},
	{store.ErrMailMoved, "too_late"},
	{store.ErrMailFull, "queue_full"},
}

// classify turns an error into the answer. What is not known to be harmless stays in the log.
func classify(err error) (int, apiError) {
	switch {
	case errors.Is(err, supervisor.ErrInvalid), errors.Is(err, mail.ErrInvalid):
		return http.StatusBadRequest, apiError{Error: err.Error()}
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound, apiError{Error: "not found"}
	case errors.Is(err, supervisor.ErrTooManyViewers):
		return http.StatusTooManyRequests, apiError{Error: err.Error(), Reason: "too_many_attaches"}
	case errors.Is(err, servers.ErrUnknown):
		return http.StatusNotFound, apiError{Error: "there is no such server", Reason: "no_server"}
	case errors.Is(err, servers.ErrOffline):
		return http.StatusServiceUnavailable, apiError{Error: "this server is not connected now", Reason: "server_offline"}
	case errors.Is(err, servers.ErrVersion):
		return http.StatusConflict, apiError{Error: "the two SessionBays do not fit each other: update the older one", Reason: "server_version"}
	case errors.Is(err, servers.ErrSelf):
		return http.StatusConflict, apiError{Error: "that is this SessionBay itself", Reason: "server_self"}
	case errors.Is(err, store.ErrServerKnown):
		return http.StatusConflict, apiError{Error: "this server or its name is there already", Reason: "server_known"}
	case errors.Is(err, errDaemonStopping):
		return http.StatusServiceUnavailable, apiError{Error: err.Error(), Reason: "daemon_stopping"}
	case errors.Is(err, supervisor.ErrHostStopping):
		return http.StatusServiceUnavailable, apiError{Error: err.Error(), Reason: "host_stopping"}
	}
	for _, c := range conflicts {
		if errors.Is(err, c.err) {
			return http.StatusConflict, apiError{Error: err.Error(), Reason: c.reason}
		}
	}
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || store.IsFull(err) {
		// Not 507: a page takes what is above 501 after a wish for a restart for a daemon that is away.
		return http.StatusInternalServerError, apiError{Error: "the disk is full, or holds as many files as it can: make room and try again", Reason: "disk_full"}
	}
	return http.StatusInternalServerError, apiError{Error: "internal error: see the daemon's log"}
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	writeSessionError(w, r, store.Session{}, err)
}

// writeSessionError also names the session that a failed start left, so that the caller
// looks at it and does not start another.
func writeSessionError(w http.ResponseWriter, r *http.Request, row store.Session, err error) {
	status, body := classify(err)
	if status == http.StatusInternalServerError {
		// The route's pattern, not the path as sent.
		log.Printf("api: %s: %v", r.Pattern, err)
	}
	body.SessionID, body.State = row.ID, row.State
	writeJSON(w, status, body)
}
