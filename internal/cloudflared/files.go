package cloudflared

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	configFile      = "config.yml"
	setupFile       = "setup.yml"
	credentialsFile = "credentials.json"
)

// ConfigPath is the configuration with which the tunnel runs.
func ConfigPath(folder string) string { return filepath.Join(folder, configFile) }

// HasCredentials reports that a tunnel that was made can be run from the folder.
func HasCredentials(folder string) bool {
	info, err := os.Lstat(filepath.Join(folder, credentialsFile))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// WriteConfig says what the tunnel leads to: the one name to the one socket, and nothing else anywhere.
func WriteConfig(folder, socket string, t Tunnel) error {
	if !t.IsValid() || t.ID == "" {
		return errors.New("cloudflared: no tunnel to write a configuration for")
	}
	text := "# Written by sessionbay remote, which replaces it.\n" +
		"tunnel: " + t.ID + "\n" +
		"credentials-file: " + quote(filepath.Join(folder, credentialsFile)) + "\n" +
		"no-autoupdate: true\n" +
		"ingress:\n" +
		"  - hostname: " + t.Host + "\n" +
		"    service: " + quote("unix:"+socket) + "\n" +
		"  - service: http_status:404\n"
	return writePrivate(ConfigPath(folder), []byte(text))
}

// quote is a text of YAML in single quotes, in which only the quote itself means something.
func quote(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

// RemoveFiles takes away what belongs to a tunnel, its credentials above all.
func RemoveFiles(folder string) error {
	var failed error
	for _, name := range []string{configFile, setupFile, credentialsFile, logName} {
		if err := os.Remove(filepath.Join(folder, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, fmt.Errorf("cloudflared: %w", err))
		}
	}
	return failed
}

func writePrivate(path string, content []byte) error {
	if strings.ContainsAny(path, "\r\n\x00") {
		return errors.New("cloudflared: the data folder's name holds a line break")
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return fmt.Errorf("cloudflared: %w", err)
	}
	return nil
}
