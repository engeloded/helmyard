// Package remote is how the user's own devices reach this SessionBay from elsewhere: the record of what was
// set up, and the check that an address leads here.
package remote

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/tailscale"
)

const (
	// RecordFile is in the data folder. It holds no secret.
	RecordFile = "remote.json"
	// TemporaryPrefix begins the names of files that a write which was cut off leaves.
	TemporaryPrefix = "." + RecordFile + "-"

	recordVersion = 1
	maxRecord     = 64 << 10
)

// Way is how an address leads here.
type Way string

const (
	// Other is an address that the user made without SessionBay.
	Other Way = "other"
	// Tailscale is an address in the user's own network, which the installed tailscale leads here.
	Tailscale Way = "tailscale"
	// Cloudflare is an address on the internet, for which Cloudflare Access asks who comes.
	Cloudflare Way = "cloudflare"
)

// Ways are those that a record can have.
var Ways = []Way{Tailscale, Cloudflare, Other}

// ErrNewer is a record of a later version of this program, which alone knows what is to be undone.
var ErrNewer = errors.New("the record of the remote access was made by a newer version of SessionBay")

// Record is what SessionBay set up. It is not in the configuration, which is the user's own file.
type Record struct {
	Version int `json:"version"`
	Way     Way `json:"way"`
	// Origin is the address, as a browser names it.
	Origin string `json:"origin"`
	// Unproven says that no check found this SessionBay at the address, and the user saved it all the same.
	Unproven bool `json:"unproven,omitempty"`
	// Tailscale is what is served for that way, nil for every other one.
	Tailscale *Served `json:"tailscale,omitempty"`
	// Cloudflare is the tunnel for that way, nil for every other one.
	Cloudflare *Tunnelled `json:"cloudflare,omitempty"`
}

// Served is an entry of tailscale.
type Served struct {
	tailscale.Place
	// Made says that SessionBay made it. One that the user had before is never taken away.
	Made bool `json:"made"`
}

func (r *Record) isWhole() bool {
	if (r.Way == Tailscale) != (r.Tailscale != nil) || (r.Way == Cloudflare) != (r.Cloudflare != nil) {
		return false
	}
	return (r.Tailscale == nil || r.Tailscale.IsValid() && r.Tailscale.Origin() == r.Origin) &&
		(r.Cloudflare == nil || r.Cloudflare.isWhole(r.Origin))
}

// Load reads the record, nil when there is none. One that this program does not understand is an error, and
// never a part of a record.
func Load(dir string) (*Record, error) {
	raw, err := os.ReadFile(filepath.Join(dir, RecordFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("remote: %w", err)
	}
	// The version first: a newer one can have fields that are not known here.
	var version struct {
		Version int `json:"version"`
	}
	if len(raw) > maxRecord || json.Unmarshal(raw, &version) != nil || version.Version < 1 {
		return nil, errBroken("is no record")
	}
	if version.Version > recordVersion {
		return nil, ErrNewer
	}
	var record Record
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, errBroken("is no record")
	}
	if !slices.Contains(Ways, record.Way) {
		return nil, errBroken("names a way that this version does not know")
	}
	if origin, err := ParseOrigin(record.Origin); err != nil || origin != record.Origin {
		return nil, errBroken("has no valid address")
	}
	if !record.isWhole() {
		return nil, errBroken("does not say what leads to its address")
	}
	return &record, nil
}

func errBroken(why string) error {
	return fmt.Errorf("the record of the remote access (%s) %s", RecordFile, why)
}

// Save replaces the record.
func Save(dir string, record Record) error {
	record.Version = recordVersion
	return write(dir, RecordFile, record)
}

// write replaces a file so that at every moment, also after a power loss, the old or the new one is there
// whole.
func write(dir, name string, what any) (err error) {
	raw, err := json.Marshal(what)
	if err != nil {
		return fmt.Errorf("remote: %w", err)
	}
	f, err := os.CreateTemp(dir, TemporaryPrefix+"*") // mode 0600
	if err != nil {
		return fmt.Errorf("remote: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(fmt.Errorf("remote: %w", err), os.Remove(f.Name()))
		}
	}()
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	if folder, err := os.Open(dir); err == nil { // the file is there; this only makes it last
		_ = folder.Sync()
		_ = folder.Close()
	}
	return nil
}

// Remove forgets the record. None is no error.
func Remove(dir string) error { return remove(dir, RecordFile) }

func remove(dir, name string) error {
	if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remote: %w", err)
	}
	return nil
}

// Origins are all addresses at which browsers log in besides this machine's own: those of the
// configuration, in their order, and then the record's.
func Origins(allowed []string, record *Record) []string {
	out := slices.Clone(allowed)
	if record != nil && !slices.ContainsFunc(out, func(one string) bool { return strings.EqualFold(one, record.Origin) }) {
		out = append(out, record.Origin)
	}
	return out
}

// HTTPS are those of the origins that a phone can use for everything, each once and in lower case.
func HTTPS(origins []string) []string {
	out := []string{}
	for _, origin := range origins {
		origin = strings.ToLower(origin)
		if strings.HasPrefix(origin, "https://") && !slices.Contains(out, origin) {
			out = append(out, origin)
		}
	}
	return out
}

// hostName is a name as it stands in a certificate. One with other letters has its xn-- form here.
var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// oldNumber is the end of what a browser takes for an IPv4 address in one of its old forms, such as 127.1
// or 0x7f.1, and so reads as another address than the one that was typed.
var oldNumber = regexp.MustCompile(`(^|\.)([0-9]+|0x[0-9a-f]*)$`)

// checkHost gives the host as it stands in an address, or says why it is none that others can reach. It lets
// through nothing but the numbers of an IP address and the plain name of a host. Those of the user's own
// network are right: the address is the user's choice.
func checkHost(name string) (string, error) {
	ip := net.ParseIP(name)
	switch {
	case name == "localhost" || strings.HasSuffix(name, ".localhost") || ip != nil && (ip.IsLoopback() || ip.IsUnspecified()):
		return "", errors.New("this name means the device itself on every device: give the one that others reach")
	case ip == nil && oldNumber.MatchString(name), ip != nil && ip.To4() != nil && strings.Contains(name, ":"):
		return "", errors.New("write an IPv4 address as four numbers, such as https://192.0.2.7")
	case ip != nil && ip.To4() == nil:
		return "[" + ip.String() + "]", nil
	case ip != nil:
		return ip.String(), nil
	}
	if len(name) > 253 || !hostName.MatchString(name) {
		return "", errors.New("this is no full name of a host. Write one with other letters in its xn-- form")
	}
	return name, nil
}

// ParseOrigin makes the address that a user typed what a browser sends as Origin, or says what is wrong
// with it.
func ParseOrigin(typed string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(typed))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return "", errors.New("the address begins with https://, such as https://sessionbay.example.com")
	}
	if u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || strings.Contains(typed, "#") {
		return "", errors.New("the address is a name only, with nothing behind it")
	}
	host, err := checkHost(strings.ToLower(u.Hostname()))
	if err != nil {
		return "", err
	}
	if text := u.Port(); text != "" {
		port, err := strconv.Atoi(text)
		if err != nil || port < 1 || port > 65535 {
			return "", errors.New("the port is a number up to 65535")
		}
		if port != 443 {
			host += ":" + strconv.Itoa(port)
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("a port is missing behind the colon")
	}
	return "https://" + host, nil
}
