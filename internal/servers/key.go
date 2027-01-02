package servers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	// folder holds, in the data folder, one folder for each server with its private key.
	folder  = "servers"
	keyFile = "id_ed25519"

	letters = "abcdefghjkmnpqrstuvwxyz"
	digits  = "23456789"
)

// keyPattern is what this SessionBay calls a server in addresses of its pages.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9]{5}$`)

// ValidKey reports whether key can be that of a server.
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// NewKey makes the short name by which a server is known here for good. None of its characters looks
// like another.
func NewKey() string {
	random := make([]byte, 6)
	_, _ = rand.Read(random) // never fails
	out := []byte{letters[int(random[0])%len(letters)]}
	for _, b := range random[1:] {
		out = append(out, (letters + digits)[int(b)%len(letters+digits)])
	}
	return string(out)
}

// NewPeerID makes the id under which the other machine knows a connection.
func NewPeerID() string {
	random := make([]byte, 8)
	_, _ = rand.Read(random) // never fails
	return hex.EncodeToString(random)
}

// Pair is a new pair of keys that is in no file yet.
type Pair struct {
	Public  string // as a line of authorized_keys has it
	private []byte
}

// NewPair makes the keys of one connection.
func NewPair() (Pair, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Pair{}, fmt.Errorf("servers: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(private, "sessionbay")
	if err != nil {
		return Pair{}, fmt.Errorf("servers: %w", err)
	}
	line, err := ssh.NewPublicKey(public)
	if err != nil {
		return Pair{}, fmt.Errorf("servers: %w", err)
	}
	return Pair{Public: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(line))), private: pem.EncodeToMemory(block)}, nil
}

// KeyFolder is where the private key of a server is.
func KeyFolder(dataDir, key string) string { return filepath.Join(dataDir, folder, key) }

// KeyFile is the private key of a server.
func KeyFile(dataDir, key string) string { return filepath.Join(KeyFolder(dataDir, key), keyFile) }

// Save writes the private key, for the user alone.
func (p Pair) Save(dataDir, key string) error {
	if !ValidKey(key) {
		return errors.New("servers: not a key of a server")
	}
	if err := os.MkdirAll(filepath.Dir(KeyFolder(dataDir, key)), 0o700); err != nil {
		return fmt.Errorf("servers: %w", err)
	}
	if err := os.Mkdir(KeyFolder(dataDir, key), 0o700); err != nil {
		return fmt.Errorf("servers: %w", err)
	}
	if err := os.WriteFile(KeyFile(dataDir, key), p.private, 0o600); err != nil {
		return errors.Join(fmt.Errorf("servers: %w", err), Forget(dataDir, key))
	}
	return nil
}

// Forget removes the private key of a server.
func Forget(dataDir, key string) error {
	if !ValidKey(key) {
		return errors.New("servers: not a key of a server")
	}
	if err := os.RemoveAll(KeyFolder(dataDir, key)); err != nil {
		return fmt.Errorf("servers: %w", err)
	}
	return nil
}
