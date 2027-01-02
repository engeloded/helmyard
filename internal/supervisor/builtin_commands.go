package supervisor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
)

const (
	// popupTimeout is long, since the program runs with low priority and nobody waits for it.
	popupTimeout = time.Minute
	popupPoll    = 80 * time.Millisecond
	// builtinsLooked is how often an open Chat looks whether there is another build.
	builtinsLooked = time.Minute
)

// builtinCommands keeps the commands that an agent's program has built in, for each build of it,
// also when the daemon starts again. They are read in the background, one program at a time.
type builtinCommands struct {
	path string // "" reads and keeps none

	mu      sync.Mutex
	known   map[string]builtinList // by the program, which several agents can share
	looked  map[string]time.Time
	reading map[string]bool
	turn    sync.Mutex
	// read opens the program's list, another one in tests.
	read func(rules harness.CommandRules, program, path, home string) ([]harness.Command, error)
}

type builtinList struct {
	Program  string            `json:"program"`
	Commands []harness.Command `json:"commands"`
	// failed ones are not kept on disk: the next daemon tries again.
	failed bool
}

// WithBuiltinCommands selects the file that keeps them.
func (s *Supervisor) WithBuiltinCommands(path string) *Supervisor {
	s.builtins.path, s.builtins.read = path, readPopup
	// A daemon that was killed together with all that it had started left this.
	if err := os.RemoveAll(s.builtins.home()); err != nil {
		log.Printf("the home for reading commands stays: %v", err)
	}
	return s
}

// programOf is where the built-in commands of a configured agent are read: its own program, or the
// usual one below a wrapper, which could do anything when it is started with an empty home.
func (s *Supervisor) programOf(spec AgentSpec) (name, path string) {
	name = string(spec.Harness)
	if len(spec.Command) > 0 && filepath.Base(spec.Command[0]) == name {
		name = spec.Command[0]
	}
	return name, s.pathOf(spec)
}

// replaceFile writes a private file in one step, so that nobody reads a part of it.
func replaceFile(path string, content []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*") // mode 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()
	_, err = f.Write(content)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// home is the one of the program while its list is read.
func (b *builtinCommands) home() string { return b.path + ".home" }

// look has the list read when Chat is open and there is a new build.
func (b *builtinCommands) look(rules harness.CommandRules, program func() (name, path string, err error)) {
	if b.path == "" || rules.Popup == nil {
		return
	}
	usual, _ := rules.Popup("/")
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Since(b.looked[usual[0]]) < builtinsLooked {
		return
	}
	if b.looked == nil {
		b.looked = map[string]time.Time{}
	}
	b.looked[usual[0]] = time.Now()
	go func() {
		_ = guard.Do("the look for built-in commands", func() error {
			name, path, err := program()
			if err == nil { // else the agent is no longer configured
				b.get(rules, name, path)
			}
			return nil
		})
	}()
}

// get returns what is known, at once, and whether the list of this build is still being read.
// Until then, and when it cannot be read, there are those of the build before, or none.
func (b *builtinCommands) get(rules harness.CommandRules, agent, path string) (commands []harness.Command, loading bool) {
	if b.path == "" || rules.Popup == nil {
		return nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.known == nil {
		b.known, b.reading = b.load(), map[string]bool{}
	}
	kept := b.known[agent]
	program, err := programBuild(agent, path)
	if err != nil || kept.Program == program {
		return kept.Commands, false
	}
	if !b.reading[agent] {
		b.reading[agent] = true
		go b.readBuild(agent, program, rules, path)
	}
	return kept.Commands, true
}

func (b *builtinCommands) readBuild(agent, program string, rules harness.CommandRules, path string) {
	b.turn.Lock()
	defer b.turn.Unlock()
	var commands []harness.Command
	err := guard.Do("reading built-in commands", func() (err error) {
		commands, err = b.read(rules, agent, path, b.home())
		return err
	})
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.reading, agent)
	if err != nil {
		log.Printf("built-in commands of %s stay unknown: %v", agent, err)
		b.known[agent] = builtinList{Program: program, Commands: b.known[agent].Commands, failed: true}
		return
	}
	b.known[agent] = builtinList{Program: program, Commands: commands}
	good := map[string]builtinList{}
	for agent, list := range b.known {
		if !list.failed {
			good[agent] = list
		}
	}
	raw, err := json.Marshal(good)
	if err == nil {
		err = replaceFile(b.path, raw)
	}
	if err != nil {
		log.Printf("built-in commands are not kept: %v", err)
	}
}

func (b *builtinCommands) load() map[string]builtinList {
	known := map[string]builtinList{}
	raw, err := os.ReadFile(b.path)
	if err == nil {
		err = json.Unmarshal(raw, &known)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("built-in commands are not read: %v", err)
		return map[string]builtinList{}
	}
	return known
}

// popupTerminal runs the program in a tmux server of its own, and removes both and the home when
// its input ends: also when the daemon does, however that happens.
const popupTerminal = `trap : TERM INT HUP PIPE
home=$1; shift
if nice -n 19 tmux -S popup.sock -f /dev/null new-session -d -x 240 -y 60 -c "$home" -- "$@"; then
	echo ready
	cat > /dev/null
fi
tmux -S popup.sock kill-server 2> /dev/null
cd /
for _ in 1 2 3 4 5; do rm -rf -- "$home" && break; sleep 0.2; done`

// readPopup starts the program in a terminal and a home of its own, without a login or a way to
// its API, writes "/" and goes once through the list that it shows. Nothing is sent anywhere.
func readPopup(rules harness.CommandRules, name, path, home string) (found []harness.Command, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), popupTimeout)
	defer cancel()
	argv, files := rules.Popup(home)
	program, err := FindProgram(name, path)
	if err != nil {
		return nil, err
	}
	if err := os.RemoveAll(home); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	for name, text := range files {
		file := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			return nil, err
		}
	}
	env := []string{"PATH=" + path, "HOME=" + home, "TERM=xterm-256color", "LANG=C.UTF-8"}
	terminal := exec.Command("/bin/sh", append([]string{"-c", popupTerminal, "sh", home, program}, argv[1:]...)...)
	terminal.Dir, terminal.Env = home, env
	terminal.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	terminal.WaitDelay = popupTimeout
	alive, err := terminal.StdinPipe()
	if err != nil {
		return nil, err
	}
	said, err := terminal.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := terminal.Start(); err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, alive.Close(), terminal.Wait()) }()
	if _, err := bufio.NewReader(said).ReadString('\n'); err != nil {
		return nil, fmt.Errorf("supervisor: no terminal for the list of commands: %w", err)
	}
	tmux := func(args ...string) (string, error) {
		// By its name in the home, since the path of a socket must be short.
		cmd := exec.CommandContext(ctx, "tmux", append([]string{"-S", "popup.sock"}, args...)...)
		cmd.Dir, cmd.Env = home, env
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("tmux %s: %w", args[0], err)
		}
		return string(out), nil
	}
	return goThrough(tmux)
}

// goThrough writes "/" once the message box is there, and presses Down until the list has come
// round. A program that stalls can show the same for long, so the list is whole only when it shows
// again what it showed before, with something else in between. Else ctx ends it, as a failure.
func goThrough(tmux func(args ...string) (string, error)) (found []harness.Command, err error) {
	rows := func() (plain, styled []string, err error) {
		time.Sleep(popupPoll)
		out, err := tmux("capture-pane", "-p", "-e")
		plain = harness.Screen{Styled: out}.Rows()
		return plain, strings.Split(out, "\n"), err
	}
	for {
		shown, _, err := rows()
		if err != nil {
			return nil, err
		}
		if boxInSight(shown) {
			break
		}
	}
	if _, err := tmux("send-keys", "-l", "/"); err != nil {
		return nil, err
	}
	names, views, last := map[string]bool{}, map[string]bool{}, ""
	for {
		shown, styled, err := rows()
		if err != nil {
			return nil, err
		}
		view := ""
		for i, row := range shown {
			for _, c := range harness.PopupCommands([]string{row}) {
				if i < len(styled) {
					view += styled[i] + "\n"
				}
				if !names[c.Name] {
					names[c.Name] = true
					found = append(found, c)
				}
			}
		}
		if view == "" {
			continue // the list is not there yet
		}
		if view != last && views[view] {
			return found, nil
		}
		views[view], last = true, view
		if _, err := tmux("send-keys", "Down"); err != nil {
			return nil, err
		}
	}
}
