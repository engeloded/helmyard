package loginshell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ReportCommand is the subcommand of our own program that runs Report.
const ReportCommand = "login-report"

// own are the variables that each shell sets for itself.
var own = []string{"PWD", "OLDPWD", "SHLVL", "_", scriptEnv, programEnv}

// limits are those of ulimit that a profile sets, next to that of open files. Go changes that one in its own
// process and not in those it starts, so a shell is asked for it.
var limits = append([]int{unix.RLIMIT_CORE, unix.RLIMIT_DATA, unix.RLIMIT_FSIZE, unix.RLIMIT_STACK, unix.RLIMIT_AS, unix.RLIMIT_CPU},
	unix.RLIMIT_NPROC, unix.RLIMIT_MEMLOCK)

// State is what a login shell hands on to the programs that it starts.
type State struct {
	// Env are all variables.
	Env    []string
	umask  int
	limits map[int]unix.Rlimit
}

// Report prints the state of this process, for the one that asked the login shell.
func Report(to io.Writer) error {
	umask := syscall.Umask(0)
	syscall.Umask(umask)
	files, err := exec.Command(Sh, "-c", `echo "$(ulimit -S -n) $(ulimit -H -n)"`).Output()
	if err != nil {
		return err
	}
	said := []string{strconv.Itoa(umask), strings.TrimSpace(string(files))}
	for _, which := range limits {
		var limit unix.Rlimit
		if err := unix.Getrlimit(which, &limit); err != nil {
			return err
		}
		said = append(said, fmt.Sprint(limit.Cur, limit.Max))
	}
	said = append(said, without(os.Environ(), own...)...)
	_, err = io.WriteString(to, beginMark+strings.Join(said, "\x00")+"\x00"+endMark)
	return err
}

// Ask asks the login shell for all that it hands on. Of a shell that answered before, only that way is tried;
// the zero one is looked for. program is ours, which runs ReportCommand.
func Ask(ctx context.Context, program string, shell Shell, timeout time.Duration) (State, Shell, error) {
	from := []Shell{shell}
	if shell.Path == "" {
		from = ways(Find(os.Getenv("SHELL")))
	}
	answer, by, err := ask(ctx, from, question{program: program, env: os.Environ(), timeout: timeout})
	if err != nil {
		return State{}, Shell{}, err
	}
	state, err := parse(answer)
	return state, by, err
}

func parse(answer string) (State, error) {
	said := strings.Split(strings.TrimSuffix(answer, "\x00"), "\x00")
	if len(said) < 2+len(limits) {
		return State{}, errNoAnswer
	}
	umask, err := strconv.Atoi(said[0])
	if err != nil {
		return State{}, errNoAnswer
	}
	s := State{umask: umask, limits: map[int]unix.Rlimit{}, Env: said[2+len(limits):]}
	for i, which := range append([]int{unix.RLIMIT_NOFILE}, limits...) {
		if limit, ok := readLimit(said[1+i]); ok {
			s.limits[which] = limit
		}
	}
	for _, kv := range os.Environ() { // those of this process stay
		if name, _, _ := strings.Cut(kv, "="); slices.Contains(own[:4], name) {
			s.Env = append(s.Env, kv)
		}
	}
	return s, nil
}

func readLimit(text string) (limit unix.Rlimit, ok bool) {
	soft, hard, _ := strings.Cut(text, " ")
	read := func(s string) uint64 {
		if s == "unlimited" {
			return unix.RLIM_INFINITY
		}
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			ok = false
		}
		return n
	}
	ok = true
	limit.Cur, limit.Max = read(soft), read(hard)
	return limit, ok
}

// UntilSignal runs do for a process that nothing else tells of signals: one that ends it ends what do started first.
func UntilSignal(do func(context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals, over := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(signals, unix.SIGINT, unix.SIGTERM, unix.SIGHUP)
	var got os.Signal
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case got = <-signals:
			cancel()
		case <-over:
		}
	}()
	do(ctx)
	close(over)
	<-watched
	signal.Stop(signals)
	if got == nil { // one that came just now
		select {
		case got = <-signals:
		default:
		}
	}
	if which, ok := got.(syscall.Signal); ok {
		_ = syscall.Kill(os.Getpid(), which)
		time.Sleep(time.Second) // it ends here
	}
}

// SetEnv gives this process the variables and the umask. The limits are for programs that it becomes.
func (s State) SetEnv() error {
	os.Clearenv()
	for _, kv := range s.Env {
		if name, value, ok := strings.Cut(kv, "="); ok && name != "" {
			if err := os.Setenv(name, value); err != nil {
				return err
			}
		}
	}
	syscall.Umask(s.umask)
	return nil
}

// SetAll gives this process everything. It is for one that is about to become another program.
func (s State) SetAll() error {
	errs := []error{s.SetEnv()}
	for which, want := range s.limits {
		var now syscall.Rlimit
		if err := syscall.Getrlimit(which, &now); err != nil {
			errs = append(errs, err)
			continue
		}
		next := now
		setLimit(&next.Cur, want.Cur)
		setLimit(&next.Max, want.Max)
		next.Max = min(next.Max, now.Max) // only root may raise it
		next.Cur = min(next.Cur, next.Max)
		if which == unix.RLIMIT_NOFILE || next != now { // Go has changed the first, and would undo it otherwise
			errs = append(errs, syscall.Setrlimit(which, &next))
		}
	}
	return errors.Join(errs...)
}

// setLimit is for systems on which the numbers have a sign.
func setLimit[T int64 | uint64](to *T, n uint64) {
	if T(n) < 0 {
		n = math.MaxInt64
	}
	*to = T(n)
}
