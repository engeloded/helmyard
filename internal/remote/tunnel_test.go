package remote

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/cloudflared"
)

// short is a folder whose path leaves room for a socket.
func short(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestTheSocketOfTheTunnelIsPrivate(t *testing.T) {
	dir := short(t)
	folder := filepath.Join(dir, TunnelFolder)
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := TunnelSocket(dir)
	if err != nil {
		t.Fatal(err)
	}
	// One that a daemon left which was killed.
	old, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	old.SetUnlinkOnClose(false)
	_ = old.Close()
	listener, err := ListenTunnel(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	for name, want := range map[string]os.FileMode{folder: 0o700, path: 0o600} {
		if at, err := os.Lstat(name); err != nil || at.Mode().Perm() != want {
			t.Errorf("%s: %v %v", name, at.Mode(), err)
		}
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
}

func TestTheSocketTakesNobodysPlace(t *testing.T) {
	dir := short(t)
	path, _ := TunnelSocket(dir)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if l, err := ListenTunnel(dir); err == nil {
		_ = l.Close()
		t.Error("it took the place of a folder")
	}
	other := short(t)
	if err := os.Symlink(short(t), filepath.Join(other, TunnelFolder)); err != nil {
		t.Fatal(err)
	}
	if l, err := ListenTunnel(other); err == nil {
		_ = l.Close()
		t.Error("it followed a link")
	}
	deep := filepath.Join(short(t), strings.Repeat("x", 100))
	if _, err := ListenTunnel(deep); err == nil || !strings.Contains(err.Error(), "bytes too long") {
		t.Errorf("a path that is too long: %v", err)
	}
}

func TestARecordOfATunnel(t *testing.T) {
	dir := t.TempDir()
	rule := access.Rule{Team: "my-team", Audience: strings.Repeat("ab12", 16), Email: "me@example.com"}
	tunnel := cloudflared.Tunnel{ID: "11111111-2222-4333-8444-555555555555", Name: "sessionbay-0123abcd", Host: "yard.example.com"}
	want := Record{Way: Cloudflare, Origin: "https://yard.example.com", Cloudflare: &Tunnelled{rule, tunnel}}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(dir); err != nil || got == nil || *got.Cloudflare != *want.Cloudflare {
		t.Fatalf("%+v %v", got, err)
	}
	// Without a whole rule there is no door, so there may be no record either.
	other, unmade, elsewhere := rule, tunnel, tunnel
	other.Email, unmade.ID, elsewhere.Host = "", "", "other.example.com"
	for name, record := range map[string]Record{
		"no rule":               {Way: Cloudflare, Origin: want.Origin},
		"nobody":                {Way: Cloudflare, Origin: want.Origin, Cloudflare: &Tunnelled{other, tunnel}},
		"no tunnel yet":         {Way: Cloudflare, Origin: want.Origin, Cloudflare: &Tunnelled{rule, unmade}},
		"another name":          {Way: Cloudflare, Origin: want.Origin, Cloudflare: &Tunnelled{rule, elsewhere}},
		"a rule of another way": {Way: Other, Origin: want.Origin, Cloudflare: want.Cloudflare},
	} {
		if err := Save(dir, record); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(dir); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTheTunnelThatWasMade(t *testing.T) {
	dir := t.TempDir()
	if made, err := MadeTunnel(dir); made != nil || err != nil {
		t.Fatalf("%v %v", made, err)
	}
	if err := PrepareTunnel(dir); err != nil {
		t.Fatal(err)
	}
	want := cloudflared.Tunnel{Name: "sessionbay-0123abcd", Host: "yard.example.com"} // about to be made
	if err := SaveTunnel(dir, want); err != nil {
		t.Fatal(err)
	}
	if made, err := MadeTunnel(dir); err != nil || made == nil || *made != want {
		t.Fatalf("%v %v", made, err)
	}
	for _, name := range []string{"credentials.json", "config.yml"} {
		if err := os.WriteFile(filepath.Join(TunnelDir(dir), name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ForgetTunnel(dir); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(TunnelDir(dir)); err != nil || len(left) != 0 {
		t.Errorf("%v left, %v", left, err)
	}
	for _, raw := range []string{"", "{}", `{"name":"--config","host":"yard.example.com"}`, `{"name":"sessionbay-0123abcd","id":"-f","host":"yard.example.com"}`} {
		if err := os.WriteFile(filepath.Join(TunnelDir(dir), madeFile), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if made, err := MadeTunnel(dir); err == nil {
			t.Errorf("%q: %v", raw, made)
		}
	}
}
