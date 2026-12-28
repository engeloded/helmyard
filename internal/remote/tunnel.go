package remote

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"

	"github.com/engeloded/helmyard/internal/access"
)

const (
	// TunnelFolder is in the data folder and holds what belongs to the tunnel of Cloudflare.
	TunnelFolder = "tunnel"

	socketName = "http.sock"
	// maxSocketPath is what fits in the address of a socket on macOS. Linux has 4 bytes more.
	maxSocketPath = 103
)

// Tunnelled is a tunnel of Cloudflare, and whom Access lets through it.
type Tunnelled struct {
	access.Rule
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
	folder := filepath.Dir(path)
	if err := os.Mkdir(folder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("remote: %w", err)
	}
	// Not through a link: it would lead to a folder that is not known to be private.
	if at, err := os.Lstat(folder); err != nil || !at.IsDir() {
		return nil, fmt.Errorf("remote: %s is no folder", folder)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		return nil, fmt.Errorf("remote: %w", err)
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
