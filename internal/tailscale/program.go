// Package tailscale has the installed tailscale lead an https address of the user's own network to this
// SessionBay. It runs the program and reads what it says. It never signs in or out, never turns Funnel on, and
// changes only the one entry that it is told to.
package tailscale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	readTimeout  = 10 * time.Second
	writeTimeout = 30 * time.Second
	maxOutput    = 4 << 20 // a big network has many machines in its status
)

var (
	// ErrMissing says that there is no tailscale on this machine.
	ErrMissing = errors.New("tailscale is not installed")
	// ErrDenied says that this user may not change what tailscale serves.
	ErrDenied = errors.New("tailscale does not let this user change what it serves")
	// ErrUnclear is an answer that this package does not understand. Nothing is changed after one.
	ErrUnclear = errors.New("tailscale answered in a way that this version of SessionBay does not know")
)

// places are where the program is when it is not on the PATH, which a service often has a short one of.
var places = []string{
	"/usr/bin/tailscale", "/usr/local/bin/tailscale", "/opt/homebrew/bin/tailscale",
	"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
}

// Program is the installed tailscale.
type Program struct {
	// Find gives the path of it.
	Find func() (string, error)
}

// Installed is the one of this machine. It is looked for at each use, since it can be installed meanwhile.
func Installed() *Program { return &Program{Find: find} }

func find() (string, error) {
	if path, err := exec.LookPath("tailscale"); err == nil {
		return path, nil
	}
	for _, path := range places {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", ErrMissing
}

// failure is a run that ended with an error. What the program said is never logged or shown: it can have a
// link that signs a machine in.
type failure struct {
	command string
	err     error
}

func (f failure) Error() string { return fmt.Sprintf("tailscale %s: %v", f.command, f.err) }
func (f failure) Unwrap() error { return f.err }

func (p *Program) run(ctx context.Context, limit time.Duration, args ...string) ([]byte, error) {
	path, err := p.Find()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	// The program inside the app of a Mac is the app itself unless it is told.
	cmd.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1", "LC_ALL=C")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, complaint := &bounded{max: maxOutput}, &bounded{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, complaint
	err = cmd.Run()
	switch {
	case ctx.Err() != nil:
		return nil, failure{args[0], ctx.Err()}
	case err != nil && isDenied(complaint.buffer.String()+out.buffer.String()):
		return nil, ErrDenied
	case err != nil:
		return nil, failure{args[0], err}
	case out.over:
		return nil, ErrUnclear
	}
	return out.buffer.Bytes(), nil
}

func isDenied(said string) bool {
	said = strings.ToLower(said)
	return strings.Contains(said, "access denied") || strings.Contains(said, "permission denied")
}

// bounded keeps the first max bytes and takes the rest without a word, so that the program is not held up.
type bounded struct {
	buffer bytes.Buffer // not embedded: it would be filled past Write
	max    int
	over   bool
}

func (b *bounded) Write(p []byte) (int, error) {
	keep := min(len(p), b.max-b.buffer.Len())
	b.over = b.over || keep < len(p)
	b.buffer.Write(p[:keep])
	return len(p), nil
}

// State is how far this machine is with Tailscale.
type State string

const (
	Missing   State = "missing"
	SignedOut State = "signed_out"
	Stopped   State = "stopped"
	// NoHTTPS is a network in which machines get no certificates yet.
	NoHTTPS State = "no_https"
	Ready   State = "ready"
)

// Machine is this machine in its network.
type Machine struct {
	State State
	// Name is the full one, without a dot at the end. IPs are its addresses there.
	Name string
	IPs  []string
}

// machineName is one in lower case that a certificate can have.
var machineName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

func isMachineName(name string) bool { return len(name) <= 253 && machineName.MatchString(name) }

// Machine asks how far this machine is. Only what is needed is read: the format is subject to change.
func (p *Program) Machine(ctx context.Context) (Machine, error) {
	raw, err := p.run(ctx, readTimeout, "status", "--json", "--peers=false")
	if errors.Is(err, ErrMissing) {
		return Machine{State: Missing}, nil
	}
	if err != nil {
		return Machine{}, err
	}
	var said struct {
		BackendState string
		CertDomains  []string
		Self         *struct {
			DNSName      string
			TailscaleIPs []string
		}
	}
	if json.Unmarshal(raw, &said) != nil {
		return Machine{}, ErrUnclear
	}
	switch said.BackendState {
	case "NeedsLogin", "NeedsMachineAuth", "NoState":
		return Machine{State: SignedOut}, nil
	case "Stopped", "Starting":
		return Machine{State: Stopped}, nil
	case "Running":
	default:
		return Machine{}, ErrUnclear
	}
	if said.Self == nil {
		return Machine{}, ErrUnclear
	}
	m := Machine{State: NoHTTPS, Name: strings.ToLower(strings.TrimSuffix(said.Self.DNSName, ".")), IPs: said.Self.TailscaleIPs}
	if m.Name == "" { // no names in this network
		return m, nil
	}
	if !isMachineName(m.Name) {
		return Machine{}, ErrUnclear
	}
	for _, domain := range said.CertDomains {
		if strings.EqualFold(domain, m.Name) {
			m.State = Ready
		}
	}
	return m, nil
}
