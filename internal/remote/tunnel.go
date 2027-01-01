package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/cloudflared"
)

const (
	// TunnelFolder is in the data folder and holds what belongs to the tunnel of Cloudflare.
	TunnelFolder = "tunnel"

	socketName = "http.sock"
	madeFile   = "tunnel.json"
	// maxSocketPath is what fits in the address of a socket on macOS. Linux has 4 bytes more.
	maxSocketPath = 103
)

// Tunnelled is a tunnel of Cloudflare, and whom Access lets through it.
type Tunnelled struct {
	Rule   access.Rule        `json:"rule"`
	Tunnel cloudflared.Tunnel `json:"tunnel"`
}

func (t *Tunnelled) isWhole(origin string) bool {
	return t.Rule.IsValid() && t.Tunnel.IsValid() && t.Tunnel.ID != "" && "https://"+t.Tunnel.Host == origin
}

// TunnelDir is the folder of the tunnel.
func TunnelDir(dir string) string { return filepath.Join(dir, TunnelFolder) }

// PrepareTunnel makes the folder of the tunnel, for this user only.
func PrepareTunnel(dir string) error {
	folder := TunnelDir(dir)
	if err := os.Mkdir(folder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("remote: %w", err)
	}
	// Not through a link: it would lead to a folder that is not known to be private.
	if at, err := os.Lstat(folder); err != nil || !at.IsDir() {
		return fmt.Errorf("remote: %s is no folder", folder)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		return fmt.Errorf("remote: %w", err)
	}
	return nil
}

// MadeTunnel is the one tunnel that SessionBay made or was about to make, nil for none. It is written before
// anything is made at Cloudflare. So whatever stops a setup half way, the next one goes on with the same
// tunnel, or takes it away.
func MadeTunnel(dir string) (*cloudflared.Tunnel, error) {
	raw, err := os.ReadFile(filepath.Join(TunnelDir(dir), madeFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("remote: %w", err)
	}
	var made cloudflared.Tunnel
	if len(raw) > maxRecord || json.Unmarshal(raw, &made) != nil || !made.IsValid() {
		return nil, fmt.Errorf("the file that names the tunnel of the remote access (%s/%s) cannot be read", TunnelFolder, madeFile)
	}
	return &made, nil
}

// SaveTunnel notes the tunnel. The folder is there.
func SaveTunnel(dir string, made cloudflared.Tunnel) error {
	return write(TunnelDir(dir), madeFile, made)
}

// ForgetTunnel takes away what this machine has of the tunnel. Its credentials go first.
func ForgetTunnel(dir string) error {
	if err := cloudflared.RemoveFiles(TunnelDir(dir)); err != nil {
		return err
	}
	return remove(TunnelDir(dir), madeFile)
}

// TunnelSocket is where the tunnel leads. It is an error when no socket can have this path.
func TunnelSocket(dir string) (string, error) {
	path := filepath.Join(dir, TunnelFolder, socketName)
	if over := len(path) - maxSocketPath; over > 0 {
		return "", fmt.Errorf("the path of the data folder %s is %d bytes too long for the socket of a tunnel", dir, over)
	}
	return path, nil
}

// ListenTunnel opens the socket for this user only. The caller is the only daemon of the data folder, so a
// socket that is there is one that an earlier daemon left.
func ListenTunnel(dir string) (net.Listener, error) {
	path, err := TunnelSocket(dir)
	if err != nil {
		return nil, err
	}
	if err := PrepareTunnel(dir); err != nil {
		return nil, err
	}
	switch old, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("remote: %w", err)
	case old.Mode().Type() != fs.ModeSocket:
		return nil, fmt.Errorf("remote: %s is there and is no socket", path)
	default:
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("remote: %w", err)
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("remote: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("remote: %w", err), listener.Close())
	}
	return listener, nil
}
