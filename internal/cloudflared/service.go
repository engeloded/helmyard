package cloudflared

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
)

const (
	// UnitName is the tunnel's own unit, so that it does not end with the daemon.
	UnitName = "sessionbay-tunnel.service"
	// Label is the same on a Mac, as a job of launchd.
	Label = service.Label + ".tunnel"

	writtenBy   = "sessionbay remote"
	unitHead    = "# Written by " + writtenBy + ", which replaces it."
	stopTimeout = 10 * time.Second
	// grace is how long it lets requests end. It takes all of that time, and a removal or a logout waits for it.
	grace   = "2s"
	logName = "tunnel.log"
)

// settings are variables that would count for more than the configuration: a token or credentials would lead
// another tunnel here.
const settings = "TUNNEL_TOKEN TUNNEL_TOKEN_FILE TUNNEL_CRED_FILE TUNNEL_CRED_CONTENTS TUNNEL_ID TUNNEL_NAME TUNNEL_URL TUNNEL_UNIX_SOCKET TUNNEL_HOSTNAME TUNNEL_LOGFILE TUNNEL_LOGLEVEL"

const unitText = unitHead + ` Changes belong in
# systemctl --user edit sessionbay-tunnel
[Unit]
Description=Cloudflare Tunnel for SessionBay
StartLimitIntervalSec=0

[Service]
Type=exec
ExecStart="%s" tunnel --no-autoupdate --grace-period ` + grace + ` --config "%s" run
UnsetEnvironment=%s
Restart=always
RestartSec=5
NoNewPrivileges=yes
UMask=0077

[Install]
WantedBy=default.target
`

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)

// Service runs the tunnel for this user, from login on and again when it fails.
type Service struct {
	OS, Home, Folder string // Folder is that of the tunnel's files
	UID              int
	Run              service.Runner
}

func (s *Service) mac() bool                { return s.OS == "darwin" }
func (s *Service) manager() service.Manager { return service.Manager{Run: s.Run} }
func (s *Service) launchd() service.Launchd {
	return service.Launchd{Run: s.Run, UID: s.UID, Label: Label}
}

func (s *Service) path() string {
	if s.mac() {
		return filepath.Join(s.Home, "Library", "LaunchAgents", Label+".plist")
	}
	return filepath.Join(s.Home, ".config", "systemd", "user", UnitName)
}

// ServiceFor is the one of this machine and user, for the tunnel whose files are in the folder.
func ServiceFor(home, folder string) *Service {
	return &Service{OS: runtime.GOOS, Home: home, Folder: folder, UID: os.Getuid(), Run: service.Run}
}

// Reachable says why no service can be started, nil when one can.
func (s *Service) Reachable(ctx context.Context) error {
	if s.mac() {
		return s.launchd().Reachable(ctx)
	}
	return s.manager().Reachable(ctx)
}

func (s *Service) text(program string) ([]byte, error) {
	config := ConfigPath(s.Folder)
	if s.mac() {
		return service.Job{Label: Label, By: writtenBy, Log: filepath.Join(s.Folder, logName), ExitTimeout: stopTimeout,
			Args: append(withoutSettings(), program, "tunnel", "--no-autoupdate", "--grace-period", grace, "--config", config, "run")}.Plist()
	}
	if strings.ContainsAny(program+config, "\r\n\x00") {
		return nil, errors.New("cloudflared: a path holds a line break")
	}
	return fmt.Appendf(nil, unitText, escape.Replace(program), escape.Replace(config), settings), nil
}

// withoutSettings begins a command that does not get them. launchd itself can only set variables.
func withoutSettings() []string {
	args := []string{"/usr/bin/env"}
	for _, name := range strings.Fields(settings) {
		args = append(args, "-u", name)
	}
	return args
}

// own reports whether the service is there. The user has one, whichever data folder it is for: one of another
// folder, or that SessionBay did not write, is an error.
func (s *Service) own() (bool, error) {
	info, err := os.Lstat(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cloudflared: %w", err)
	}
	mark, config := unitHead, `--config "`+escape.Replace(ConfigPath(s.Folder))+`"`
	if s.mac() {
		var out bytes.Buffer
		_ = xml.EscapeText(&out, []byte(ConfigPath(s.Folder))) // a buffer takes everything
		mark, config = service.Mark(writtenBy), "<string>"+out.String()+"</string>"
	}
	if info.Mode().IsRegular() {
		content, err := os.ReadFile(s.path())
		if err != nil {
			return false, fmt.Errorf("cloudflared: %w", err)
		}
		if bytes.Contains(content, []byte(mark)) {
			if bytes.Contains(content, []byte(config)) {
				return true, nil
			}
			return false, fmt.Errorf("%s runs the tunnel of a SessionBay with another data folder", s.path())
		}
	}
	return false, fmt.Errorf("%s was not written by SessionBay: move it away", s.path())
}

// Taken says why this machine can have no service for this folder: there is another one. It is nil when it can.
func (s *Service) Taken() error {
	_, err := s.own()
	return err
}

// Start writes the service and starts it anew.
func (s *Service) Start(ctx context.Context, program string) error {
	if _, err := s.own(); err != nil {
		return err
	}
	text, err := s.text(program)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path()), 0o755); err != nil {
		return fmt.Errorf("cloudflared: %w", err)
	}
	if err := os.WriteFile(s.path(), text, 0o644); err != nil {
		return fmt.Errorf("cloudflared: %w", err)
	}
	if s.mac() {
		_ = os.Remove(filepath.Join(s.Folder, logName)) // launchd only adds to it
		return s.launchd().Load(ctx, s.path())
	}
	systemd := s.manager()
	if err := systemd.DaemonReload(ctx); err != nil {
		return err
	}
	if err := systemd.Enable(ctx, UnitName); err != nil {
		return err
	}
	return systemd.Restart(ctx, UnitName)
}

// LogCommand is what shows the user what the tunnel's program says.
func (s *Service) LogCommand() string {
	if s.mac() {
		return "tail " + filepath.Join(s.Folder, logName)
	}
	return "journalctl --user -u " + UnitName
}

// Active reports whether the tunnel's program runs. Whether it reaches Cloudflare is not known by that.
func (s *Service) Active(ctx context.Context) bool {
	if there, err := s.own(); err != nil || !there {
		return false
	}
	if s.mac() {
		return s.launchd().PID(ctx) > 0
	}
	return s.manager().Active(ctx, UnitName)
}

// Remove stops the service and takes it away. None is no error, and one that is not ours stays.
func (s *Service) Remove(ctx context.Context) error {
	there, err := s.own()
	if err != nil || !there {
		return err
	}
	if s.mac() {
		if err := s.launchd().Unload(ctx); err != nil {
			return err
		}
		return s.forget()
	}
	if err := s.manager().DisableNow(ctx, UnitName); err != nil {
		return err
	}
	if err := s.forget(); err != nil {
		return err
	}
	return s.manager().DaemonReload(ctx)
}

func (s *Service) forget() error {
	if err := os.Remove(s.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cloudflared: %w", err)
	}
	return nil
}
