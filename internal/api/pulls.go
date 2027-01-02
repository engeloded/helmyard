package api

import (
	"net/http"
	"time"

	"github.com/engeloded/sessionbay/internal/github"
)

// pullsStaleAfter is the age from which the list of pull requests is shown as old.
const pullsStaleAfter = 20 * time.Minute

// Pulls is what the API needs of github.Cache. No method waits for GitHub.
type Pulls interface {
	State() github.State
	// Installed says that gh is there.
	Installed() bool
	// Open says that the user looks at the list.
	Open()
	// Retry asks for a read now.
	Retry()
	// Turn starts or stops asking GitHub.
	Turn(on bool)
}

// What the pages are told of the integration.
const (
	pullsMissing = "missing"
	pullsOff     = "off"
	pullsOn      = "on"
)

type pullList struct {
	Status     string          `json:"status"`
	Login      string          `json:"login,omitempty"`
	FetchedAt  *time.Time      `json:"fetched_at,omitempty"`
	Stale      bool            `json:"stale"`
	Refreshing bool            `json:"refreshing"`
	Truncated  bool            `json:"truncated"`
	Partial    bool            `json:"partial"`
	Error      *github.Problem `json:"error,omitempty"`
	Items      []github.Pull   `json:"items"`
}

// PullCounts is what the live list says of the pull requests, only while they are read.
type PullCounts struct {
	Failed  int `json:"failed"`
	Ready   int `json:"ready"`
	Running int `json:"running"`
	Waiting int `json:"waiting"`
	Review  int `json:"review"`
	// UpdatedAt moves when the list or a problem did; a page then reads them again.
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Server) pullStatus() string {
	switch {
	case s.cfg.Pulls == nil:
		return pullsMissing
	case s.cfg.Pulls.State().On:
		return pullsOn
	case s.cfg.Pulls.Installed():
		return pullsOff
	}
	return pullsMissing
}

func (s *Server) pullCounts() *PullCounts {
	if s.cfg.Pulls == nil {
		return nil
	}
	state := s.cfg.Pulls.State()
	if !state.On {
		return nil
	}
	out := &PullCounts{UpdatedAt: state.ChangedAt}
	for _, p := range state.Items {
		switch {
		case p.Role == github.RoleReview:
			out.Review++
		case p.Group == github.GroupFailed:
			out.Failed++
		case p.Group == github.GroupReady:
			out.Ready++
		case p.Group == github.GroupRunning:
			out.Running++
		default:
			out.Waiting++
		}
	}
	return out
}

func (s *Server) writePulls(w http.ResponseWriter, status int) {
	out := pullList{Status: s.pullStatus(), Items: []github.Pull{}}
	if out.Status == pullsOn {
		state := s.cfg.Pulls.State()
		out.Login, out.Refreshing, out.Truncated, out.Partial, out.Error = state.Account(), state.Refreshing, state.Truncated, state.Partial, state.Problem
		out.Items = append(out.Items, state.Items...)
		if at := state.FetchedAt; !at.IsZero() {
			out.FetchedAt = &at
			out.Stale = s.now().Sub(at) > pullsStaleAfter
		}
		out.Stale = out.Stale || state.Problem != nil
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, out)
}

func (s *Server) listPulls(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.Pulls != nil {
		s.cfg.Pulls.Open()
	}
	s.writePulls(w, http.StatusOK)
}

func (s *Server) refreshPulls(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.Pulls != nil {
		s.cfg.Pulls.Retry()
	}
	s.writePulls(w, http.StatusAccepted)
}

func (s *Server) connectPulls(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On *bool `json:"on"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if in.On == nil {
		writeError(w, r, invalidRequest("on must be true or false"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if s.cfg.Pulls == nil {
		writeError(w, r, invalidRequest("pull requests are not read here"))
		return
	}
	value := "off"
	if *in.On {
		value = "on"
	}
	// The ledger first: what is in force is also what a restart finds.
	if err := s.cfg.Store.SetPreference(github.Preference, value); err != nil {
		writeError(w, r, err)
		return
	}
	s.cfg.Pulls.Turn(*in.On)
	s.writePulls(w, http.StatusOK)
}
