package supervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/store"
)

// paneScript runs in the pane. It keeps the terminal open after the agent ends, so its last
// words can be read, and records the exit. Its arguments are the record's file, the run, the user's shell and
// its flag, and the command that becomes the agent. Any POSIX shell runs it the same.
//
// The agent is no part of the script's text, so nothing of it is ever read by the shell. The
// trap keeps Ctrl+C from ending the script along with an agent that ends on it.
const paneScript = recordScript + `
printf '\n[sessionbay] The agent ended with status %d. This shell stays until the session is stopped.\n' "$status"
exec "$shell" ${flag:+"$flag"}`

// recordScript is all of it for a shell: when that ends, the session is over.
const recordScript = `trap : INT
record=$1 run=$2 shell=$3 flag=$4
shift 4
"$@"
status=$?
if printf '{"run_id":"%s","status":%d}\n' "$run" "$status" > "$record.tmp"; then mv -f "$record.tmp" "$record"; fi`

// paneArgv is what runs in the pane. command is the daemon's own program, which asks the login shell before
// it becomes the agent. Without a login shell that works, neither it nor the user gets to see that one.
func paneArgv(h store.Harness, login loginshell.Shell, record, runID string, command []string) []string {
	script := paneScript
	if h.IsShell() {
		script = recordScript
	}
	stays, flag := login.Interactive()
	if h.IsShell() {
		login = login.Plain() // the shell of the session reads the rest itself
	}
	argv := append([]string{loginshell.Sh, "-c", script, "sessionbay-session", record, runID, stays, flag}, command...)
	return append(argv, login.Args()...)
}

// exitRecord is what the pane's script writes. It holds nothing of the agent's.
type exitRecord struct {
	RunID  string `json:"run_id"`
	Status int    `json:"status"`
}

// ExitFolder is where the end of each run's agent is recorded, in a file of its own.
func (s *Supervisor) ExitFolder() string { return s.exits }

func (s *Supervisor) exitFile(runID string) string { return filepath.Join(s.exits, runID+".json") }

// readExit returns the exit record of a run. ok is false while its agent runs.
func (s *Supervisor) readExit(runID string) (record exitRecord, ok bool, err error) {
	f, err := os.Open(s.exitFile(runID))
	if errors.Is(err, fs.ErrNotExist) {
		return exitRecord{}, false, nil
	}
	if err != nil {
		return exitRecord{}, false, fmt.Errorf("supervisor: exit record: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4<<10))
	if err != nil {
		return exitRecord{}, false, fmt.Errorf("supervisor: exit record: %w", err)
	}
	if err := json.Unmarshal(raw, &record); err != nil || record.RunID != runID {
		// A power loss can leave this. It must not keep the session from being resumed.
		log.Printf("run %s: its exit record is damaged", runID)
		return exitRecord{}, false, nil
	}
	return record, true, nil
}

// noteExit puts the run's exit record in the ledger, once, and tells whether there is one.
func (s *Supervisor) noteExit(sessionID, runID string) (ended bool, err error) {
	record, ok, err := s.readExit(runID)
	if err != nil || !ok {
		return false, err
	}
	return true, s.cfg.Store.RecordEvent(store.Event{
		SessionID: sessionID, RunID: runID, Kind: store.EventAgentExit, ExitCode: &record.Status, Signal: signalOf(record.Status),
	})
}

func (s *Supervisor) dropExit(runID string) error {
	for _, file := range []string{s.exitFile(runID), s.exitFile(runID) + ".tmp"} { // the script's, cut off
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("supervisor: remove exit record: %w", err)
		}
	}
	return nil
}

// signalOf names the signal behind a shell's exit status, "" for none. It is a guess: a
// program can also exit with such a status itself.
func signalOf(status int) string {
	if status <= 128 || status > 128+64 {
		return ""
	}
	sig := syscall.Signal(status - 128)
	if name := unix.SignalName(sig); name != "" {
		return name
	}
	return "SIG" + strconv.Itoa(int(sig))
}
