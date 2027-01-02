package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// maxJobSteps bounds what is kept of a job's output.
	maxJobSteps = 60
	// restartWait is how long no job begins after a restart was asked for. A restart can fail without a word,
	// and then the daemon lives on.
	restartWait = time.Minute
	// jobTimeout ends a job that hangs, such as one that waits for a lock. Until then nothing can restart.
	jobTimeout = 15 * time.Minute
)

var errRestarting = apiError{Error: "SessionBay restarts: try again in a minute", Reason: "restarting"}

// installJob is one install or removal. It outlives the request that began it: it can take minutes, and the
// page can be left meanwhile.
type installJob struct {
	mu      sync.Mutex
	action  string
	running bool
	steps   []string
	failure string
}

// installJobView is the job as the page has it.
type installJobView struct {
	Action  string   `json:"action"`
	Running bool     `json:"running"`
	Steps   []string `json:"steps"`
	Error   string   `json:"error,omitempty"`
}

func (j *installJob) begin(action string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		return false
	}
	j.action, j.running, j.steps, j.failure = action, true, nil, ""
	return true
}

func (j *installJob) end(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.running = false
	if err != nil {
		j.failure = err.Error()
	}
}

func (j *installJob) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running
}

// view is nil before the first job.
func (j *installJob) view() *installJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.action == "" {
		return nil
	}
	return &installJobView{Action: j.action, Running: j.running, Steps: append([]string{}, j.steps...), Error: j.failure}
}

// Write takes what the installer says, which it writes in whole lines.
func (j *installJob) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for line := range strings.Lines(string(p)) {
		if line = strings.TrimSpace(line); line != "" {
			j.steps = append(j.steps, line)
		}
	}
	j.steps = j.steps[max(0, len(j.steps)-maxJobSteps):]
	return len(p), nil
}

// runJob begins a job and reports whether it did; else it has answered. The end of the daemon cuts the job off; an
// install that is asked for again completes it.
func (s *Server) runJob(w http.ResponseWriter, r *http.Request, job *installJob, what, action string, busy apiError, do func(context.Context) error) bool {
	done, ok := s.begin(w, r)
	if !ok {
		return false
	}
	if why := s.beginJob(job, action, busy); why != nil {
		done()
		writeJSON(w, http.StatusConflict, why)
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), jobTimeout)
	release := s.gate.hold(&canceler{cancel}, "")
	go func() {
		defer done()
		defer release()
		defer cancel()
		err := do(ctx)
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = errors.New("it took too long and was ended")
		} else if err != nil && ctx.Err() != nil {
			err = errors.New("SessionBay stopped before this was done")
		}
		if err != nil {
			log.Printf("api: %s: %v", what, err)
		} else {
			log.Printf("api: %s: done", what)
		}
		job.end(err)
	}()
	return true
}

// beginJob says why the job cannot begin, nil once it did. A restart or an update would cut it off.
func (s *Server) beginJob(job *installJob, action string, busy apiError) *apiError {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	switch {
	case s.isRestarting():
		return &errRestarting
	case s.appUpdateRunning():
		return &apiError{Error: "SessionBay is updating: try again when it is done", Reason: "update_busy"}
	case !job.begin(action):
		return &busy
	}
	return nil
}

// reserveRestart lets no install of the ticket engine begin from now on, or answers that one runs. releaseRestart
// takes it back when nothing restarts.
func (s *Server) reserveRestart(w http.ResponseWriter) bool {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	// Another one could take back what is not its own.
	if s.isRestarting() {
		writeJSON(w, http.StatusConflict, errRestarting)
		return false
	}
	if s.refuseBusyEditor(w) {
		return false
	}
	s.restartAsked = time.Now()
	return true
}

// isRestarting says whether a restart was asked for and may still come. Hold updateMu.
func (s *Server) isRestarting() bool { return time.Since(s.restartAsked) < restartWait }

func (s *Server) restartPending() bool {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	return s.isRestarting()
}

func (s *Server) releaseRestart() {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	s.restartAsked = time.Time{}
}
