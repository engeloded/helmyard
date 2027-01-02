package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Phase is how far an update is.
type Phase string

// The phases. Those after GoingBack are ends.
const (
	Downloading Phase = "downloading"
	Installing  Phase = "installing"
	GoingBack   Phase = "going_back"
	Done        Phase = "done"
	// WentBack means that the new version did not work and the one before runs again.
	WentBack Phase = "went_back"
	Failed   Phase = "failed"
)

// Job is the update that was begun last.
type Job struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Phase     Phase     `json:"phase"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"started_at"`
	// Running is told from the lock and not kept.
	Running bool `json:"running"`
}

func (j Job) ended() bool { return j.Phase == Done || j.Phase == WentBack || j.Phase == Failed }

const (
	// FolderName is the folder of updates in the data folder.
	FolderName = "update"
	// LogName is the file in it with what an update that the app began printed.
	LogName = "log"

	jobName  = "job.json"
	lockName = "lock"
	// lockTries outlasts the moment in which somebody only looks.
	lockTries = 20
	lockPause = 50 * time.Millisecond
)

// ErrBusy means that an update goes on.
var ErrBusy = errors.New("an update is under way already")

// Record is the record of an update that goes on. It is in files, since the daemon that shows it is
// restarted meanwhile. The lock ends with the process.
type Record struct {
	dir       string
	lock      *os.File
	operation *os.File
	job       Job
}

// Begin starts a record in the data folder.
func Begin(dataDir, from, to string) (*Record, error) {
	operation, err := LockApp(dataDir)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(dataDir, FolderName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errors.Join(err, operation.Close())
	}
	file, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, errors.Join(err, operation.Close())
	}
	lock, err := takeLock(file, syscall.LOCK_EX)
	if err != nil {
		return nil, errors.Join(err, operation.Close())
	}
	r := &Record{dir: dir, lock: lock, operation: operation, job: Job{From: from, To: to, Phase: Downloading, StartedAt: time.Now().UTC()}}
	if err := r.save(); err != nil {
		return nil, errors.Join(err, lock.Close(), operation.Close())
	}
	return r, nil
}

// Lock coordinates app upgrades with changes to the Editor, including CLI callers.
func Lock(dataDir string) (*os.File, error) {
	return lockOperation(dataDir, syscall.LOCK_EX)
}

// LockApp excludes Editor mutations while an app installer runs. App upgrades
// can call a nested installer while still holding this read lock.
func LockApp(dataDir string) (*os.File, error) {
	return lockOperation(dataDir, syscall.LOCK_SH)
}

func lockOperation(dataDir string, mode int) (*os.File, error) {
	// Lock the directory inode so an Editor install leaves no app update record behind.
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.Open(dataDir)
	if err != nil {
		return nil, err
	}
	return takeLock(dir, mode)
}

func takeLock(lock *os.File, mode int) (*os.File, error) {
	var err error
	for try := 1; ; try++ {
		if err = syscall.Flock(int(lock.Fd()), mode|syscall.LOCK_NB); err == nil {
			break
		}
		if try == lockTries || !errors.Is(err, syscall.EWOULDBLOCK) {
			if errors.Is(err, syscall.EWOULDBLOCK) {
				err = ErrBusy
			}
			return nil, errors.Join(err, lock.Close())
		}
		time.Sleep(lockPause)
	}
	return lock, nil
}

// StartedAt is when it began.
func (r *Record) StartedAt() time.Time { return r.job.StartedAt }

// Enter notes the next phase.
func (r *Record) Enter(p Phase) error {
	r.job.Phase = p
	return r.save()
}

// End notes how it ended, and why when it did not work.
func (r *Record) End(p Phase, cause error) error {
	r.job.Phase = p
	if cause != nil {
		r.job.Error = cause.Error()
	}
	return errors.Join(r.save(), r.lock.Close(), r.operation.Close())
}

func (r *Record) save() (err error) {
	raw, err := json.Marshal(r.job)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(r.dir, "."+jobName+"-*")
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), filepath.Join(r.dir, jobName))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Last is the update that was begun last, nil without one. One that was cut off has failed.
func Last(dataDir string) (*Job, error) {
	dir := filepath.Join(dataDir, FolderName)
	// Looked at first: one that ends right after this has noted how.
	running, err := locked(filepath.Join(dir, lockName))
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, jobName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	job := &Job{}
	if err == nil {
		err = json.Unmarshal(raw, job)
	}
	if err != nil {
		return nil, fmt.Errorf("update: the record of the last one: %w", err)
	}
	job.Running = running && !job.ended()
	if !running && !job.ended() {
		job.Phase, job.Error = Failed, "it was cut off: run sessionbay doctor, and update again"
	}
	return job, nil
}

func locked(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}
