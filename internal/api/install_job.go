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
	// maxJobSteps bounds what is kept of a job's output. A failed one of the editor ends with lines of the journal.
	maxJobSteps = 60
	// restartWait is how long no job begins after a restart was asked for. A restart can fail without a word,
	// and then the daemon lives on.
	restartWait = time.Minute
)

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
	done, ok := s.gate.begin()
	if !ok {
		writeError(w, r, errDaemonStopping)
		return false
	}
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	if time.Since(s.restartAsked) < restartWait {
		done()
		writeJSON(w, http.StatusConflict, apiError{Error: "Helmyard restarts: try again in a minute", Reason: "restarting"})
		return false
	}
	if s.cfg.Updates != nil {
		if update := s.cfg.Updates.Status().Job; update != nil && update.Running {
			done()
			writeJSON(w, http.StatusConflict, apiError{Error: "Helmyard is being updated: try again when that is done", Reason: "update_busy"})
			return false
		}
	}
	if !job.begin(action) {
		done()
		writeJSON(w, http.StatusConflict, busy)
		return false
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	release := s.gate.hold(&canceler{cancel}, false)
	go func() {
		defer done()
		defer release()
		defer cancel()
		err := do(ctx)
		if err != nil && ctx.Err() != nil {
			err = errors.New("Helmyard stopped before this was done")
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

// runningJob is why the daemon must not restart now, nil if it may. Hold jobsMu.
func (s *Server) runningJob() *apiError {
	if s.editorJob.isRunning() {
		return &apiError{Error: "VS Code is being installed or removed: try again when that is done", Reason: "editor_busy"}
	}
	if s.tasksJob.isRunning() {
		return &apiError{Error: "Helmyard Tasks is being installed or removed: try again when that is done", Reason: "tasks_busy"}
	}
	return nil
}

// restartUnlessBusy restarts the daemon, which would cut a job off. So it answers a conflict while one runs, and
// from then on none begins.
func (s *Server) restartUnlessBusy(ctx context.Context) (*apiError, error) {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	if busy := s.runningJob(); busy != nil {
		return busy, nil
	}
	if err := s.cfg.Service.Restart(ctx); err != nil {
		return nil, err
	}
	s.restartAsked = time.Now()
	return nil, nil
}
