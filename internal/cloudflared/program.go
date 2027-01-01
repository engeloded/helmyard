// Package cloudflared has the installed cloudflared lead an address of the internet to this SessionBay. It runs the
// program with a configuration of its own. It never signs in, never touches another tunnel, and never writes over
// a record of the DNS.
package cloudflared

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/legacy"
)

const (
	timeout   = 30 * time.Second
	maxOutput = 1 << 20
)

var (
	// ErrMissing says that there is no cloudflared on this machine.
	ErrMissing = errors.New("cloudflared is not installed")
	// ErrSignedOut says that no domain of Cloudflare was picked for this user yet.
	ErrSignedOut = errors.New("cloudflared is not signed in to a domain")
	// ErrNameTaken says that the DNS has a record for this name already.
	ErrNameTaken = errors.New("the DNS has a record for this name already")
	// ErrUnclear is an answer that this package does not understand.
	ErrUnclear = errors.New("cloudflared answered in a way that this version of SessionBay does not know")
)

// OtherZoneError says that the name is not in the domain that cloudflared is signed in to. Cloudflare then
// makes a record for another name, which only the user can delete.
type OtherZoneError struct{ Made string }

func (e *OtherZoneError) Error() string {
	return "the name is not in the domain that cloudflared is signed in to: a record was made for " + e.Made
}

// places are where the program is when it is not on the PATH, which a service often has a short one of.
var places = []string{"/usr/bin/cloudflared", "/usr/local/bin/cloudflared", "/opt/homebrew/bin/cloudflared"}

// Program is the installed cloudflared.
type Program struct {
	// Find gives the path of it.
	Find func() (string, error)
	// Certs are where "cloudflared tunnel login" leaves the certificate that can change a domain. It is only
	// named to cloudflared and never read here.
	Certs []string
}

// Installed is the one of this machine. It is looked for at each use, since it can be installed meanwhile.
func Installed(home string) *Program {
	return &Program{Find: find, Certs: []string{
		filepath.Join(home, ".cloudflared", "cert.pem"), "/etc/cloudflared/cert.pem", "/usr/local/etc/cloudflared/cert.pem",
	}}
}

func find() (string, error) {
	if path, err := exec.LookPath("cloudflared"); err == nil {
		return filepath.Abs(path)
	}
	for _, path := range places {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", ErrMissing
}

// Cert is the certificate that is there, or ErrSignedOut.
func (p *Program) Cert() (string, error) {
	for _, path := range p.Certs {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return path, nil
		}
	}
	return "", ErrSignedOut
}

// failure is a run that ended with an error. What the program said is never logged or shown: it can have the
// token of a tunnel.
type failure struct {
	command string
	err     error
}

func (f failure) Error() string { return fmt.Sprintf("cloudflared tunnel %s: %v", f.command, f.err) }
func (f failure) Unwrap() error { return f.err }

// run gives what the program said to each of its two outputs, also when it failed.
func (p *Program) run(ctx context.Context, folder string, args ...string) (out, log string, err error) {
	path, err := p.Find()
	if err != nil {
		return "", "", err
	}
	cert, err := p.Cert()
	if err != nil {
		return "", "", err
	}
	// Without a configuration named to it, it would read the user's own.
	config := filepath.Join(folder, setupFile)
	if err := writePrivate(config, []byte("no-autoupdate: true\n")); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, append([]string{"tunnel", "--config", config, "--origincert", cert}, args...)...)
	cmd.Env = append(slices.DeleteFunc(os.Environ(), isSetting), "LC_ALL=C")
	cmd.Dir = folder
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	said, logged := &bounded{}, &bounded{}
	cmd.Stdout, cmd.Stderr = said, logged
	err = cmd.Run()
	switch {
	case ctx.Err() != nil:
		err = failure{args[0], ctx.Err()}
	case err != nil:
		err = failure{args[0], err}
	}
	return said.buffer.String(), logged.buffer.String(), err
}

// isSetting knows the variables that would count for more than the configuration.
func isSetting(variable string) bool {
	return strings.HasPrefix(variable, "TUNNEL_") || strings.HasPrefix(variable, "NO_AUTOUPDATE=")
}

// bounded keeps the first bytes and takes the rest without a word, so that the program is not held up.
type bounded struct{ buffer bytes.Buffer } // not embedded: it would be filled past Write

func (b *bounded) Write(p []byte) (int, error) {
	b.buffer.Write(p[:min(len(p), maxOutput-b.buffer.Len())])
	return len(p), nil
}

var (
	idShape = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	// A tunnel that was made under the earlier name keeps that name at Cloudflare.
	nameShape = regexp.MustCompile(`^(sessionbay-|` + legacy.Prefix + `)[0-9a-f]{8}$`)
	hostShape = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// Tunnel is one that SessionBay made, or was about to make: then it has no ID yet.
type Tunnel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host is the name that leads to it.
	Host string `json:"host"`
}

// IsValid keeps whatever else stands in a file of ours from being given to the program.
func (t Tunnel) IsValid() bool {
	return (t.ID == "" || idShape.MatchString(t.ID)) && nameShape.MatchString(t.Name) && IsHost(t.Host)
}

// IsHost reports whether a tunnel can have this name.
func IsHost(host string) bool { return len(host) <= 253 && hostShape.MatchString(host) }

func (t Tunnel) handle() string {
	if t.ID != "" {
		return t.ID
	}
	return t.Name
}

// DeleteCommand is what the user runs when SessionBay cannot.
func (t Tunnel) DeleteCommand() string { return "cloudflared tunnel delete -f " + t.handle() }

// Create makes the tunnel at Cloudflare and leaves its credentials in the folder. It gives its ID.
func (p *Program) Create(ctx context.Context, folder string, t Tunnel) (id string, err error) {
	if !t.IsValid() || t.ID != "" {
		return "", errors.New("cloudflared: no name for a new tunnel")
	}
	credentials := filepath.Join(folder, credentialsFile)
	out, _, err := p.run(ctx, folder, "create", "--credentials-file", credentials, "--output", "json", t.Name)
	if err != nil {
		return "", err
	}
	var made struct{ ID, Name string }
	if json.Unmarshal([]byte(out), &made) != nil || !idShape.MatchString(made.ID) || made.Name != t.Name {
		return "", ErrUnclear
	}
	if err := os.Chmod(credentials, 0o600); err != nil {
		return "", fmt.Errorf("cloudflared: %w", err)
	}
	return made.ID, nil
}

// Link says whether a cloudflared is connected to a tunnel now.
type Link string

const (
	LinkUnknown Link = "unknown"
	LinkDown    Link = "down"
	LinkUp      Link = "up"
)

// Look asks Cloudflare whether the tunnel is there and connected. The link is only down when Cloudflare says so:
// what this package does not understand is not known.
func (p *Program) Look(ctx context.Context, folder string, t Tunnel) (there bool, link Link, err error) {
	if !t.IsValid() || t.ID == "" {
		return false, LinkUnknown, errors.New("cloudflared: no tunnel to look for")
	}
	out, _, err := p.run(ctx, folder, "list", "--id", t.ID, "--output", "json")
	if err != nil {
		return false, LinkUnknown, err
	}
	var found []struct{ ID string }
	if json.Unmarshal([]byte(out), &found) != nil {
		return false, LinkUnknown, ErrUnclear
	}
	if !slices.ContainsFunc(found, func(one struct{ ID string }) bool { return one.ID == t.ID }) {
		return false, LinkUnknown, nil
	}
	// The list has said for itself which are connected, and does no longer.
	out, _, err = p.run(ctx, folder, "info", "--output", "json", t.ID)
	if err != nil {
		return true, LinkUnknown, ctx.Err()
	}
	return true, linkOf(out), nil
}

// linkOf reads what the program says of the connectors of a tunnel, each with its connections. Cloudflare still
// names some for a while after they ended. The program prints both lists also when they are empty, which can be a
// null. So only one that is missing says nothing.
func linkOf(info string) Link {
	var said struct {
		Connectors json.RawMessage `json:"conns"`
	}
	var connectors []struct {
		Connections json.RawMessage `json:"conns"`
	}
	if json.Unmarshal([]byte(info), &said) != nil || json.Unmarshal(said.Connectors, &connectors) != nil {
		return LinkUnknown
	}
	for _, connector := range connectors {
		var connections []struct {
			Ended bool `json:"is_pending_reconnect"`
		}
		if json.Unmarshal(connector.Connections, &connections) != nil {
			return LinkUnknown
		}
		for _, connection := range connections {
			if !connection.Ended {
				return LinkUp
			}
		}
	}
	return LinkDown
}

// routed is how the program says which name leads to the tunnel now.
var routed = regexp.MustCompile(`(?:Added CNAME ([^\s"]+) which will route|([^\s"]+) (?:is already configured|updated) to route)`)

// Route has the name lead to the tunnel. One that leads there already is no error, and one that leads
// elsewhere stays.
func (p *Program) Route(ctx context.Context, folder string, t Tunnel) error {
	if !t.IsValid() || t.ID == "" {
		return errors.New("cloudflared: no tunnel to route to")
	}
	_, log, err := p.run(ctx, folder, "route", "dns", t.ID, t.Host)
	if err != nil {
		if strings.Contains(strings.ToLower(log), "already exists") {
			return ErrNameTaken
		}
		return err
	}
	said := routed.FindStringSubmatch(log)
	if said == nil {
		return ErrUnclear
	}
	made := strings.ToLower(strings.TrimSuffix(said[1]+said[2], "."))
	switch {
	case made == t.Host:
		return nil
	case IsHost(made):
		return &OtherZoneError{made}
	}
	return ErrUnclear
}

// Delete takes the tunnel away at Cloudflare. One that is gone already is no error. The record of the DNS stays:
// cloudflared has no command for it.
func (p *Program) Delete(ctx context.Context, folder string, t Tunnel) error {
	if !t.IsValid() {
		return errors.New("cloudflared: no tunnel to delete")
	}
	_, log, err := p.run(ctx, folder, "delete", "-f", t.handle())
	if err != nil && isGone(log) {
		return nil
	}
	return err
}

func isGone(log string) bool {
	return strings.Contains(log, "has already been deleted") || strings.Contains(log, "there should only be 1 non-deleted Tunnel named")
}
