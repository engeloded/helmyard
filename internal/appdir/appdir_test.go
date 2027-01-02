package appdir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPaths(t *testing.T) {
	t.Setenv("HOME", "/h")
	for _, tc := range []struct{ data, xdgData, config, xdgConfig, wantData, wantConfig string }{
		{wantData: "/h/.local/share/sessionbay", wantConfig: "/h/.config/sessionbay/config.yaml"},
		{xdgData: "/x", xdgConfig: "/y", wantData: "/x/sessionbay", wantConfig: "/y/sessionbay/config.yaml"},
		{xdgData: "rel", xdgConfig: "rel", wantData: "/h/.local/share/sessionbay", wantConfig: "/h/.config/sessionbay/config.yaml"},
		{data: "/d", xdgData: "/x", config: "/c.yaml", xdgConfig: "/y", wantData: "/d", wantConfig: "/c.yaml"},
	} {
		t.Setenv(DataEnv, tc.data)
		t.Setenv(ConfigEnv, tc.config)
		t.Setenv("XDG_DATA_HOME", tc.xdgData)
		t.Setenv("XDG_CONFIG_HOME", tc.xdgConfig)
		data, err := DataDir()
		if err != nil || data != tc.wantData {
			t.Errorf("data %q %v, want %q", data, err, tc.wantData)
		}
		config, named, err := ConfigFile()
		if err != nil || config != tc.wantConfig || named != (tc.config != "") {
			t.Errorf("config %q %v, want %q", config, err, tc.wantConfig)
		}
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestPrepareMakesTheFolderPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Prepare(dir); err != nil || mode(t, dir) != 0o700 {
		t.Fatal(err, mode(t, dir))
	}
}

func TestEveryStartMakesAPrivateToken(t *testing.T) {
	dir := t.TempDir()
	first, err := NewToken(dir)
	if err != nil || len(first) != 64 || mode(t, filepath.Join(dir, "token")) != 0o600 {
		t.Fatal(err, len(first))
	}
	if err := os.Chmod(filepath.Join(dir, "token"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A token that once reached a foreign listener is worth nothing after the next start.
	again, err := NewToken(dir)
	if err != nil || again == first || mode(t, filepath.Join(dir, "token")) != 0o600 {
		t.Fatal("the token stayed or stayed readable", err)
	}
	if got, err := ReadToken(dir); err != nil || got != again {
		t.Fatal(err)
	}
	if _, err := NewToken(filepath.Join(dir, "none")); err == nil {
		t.Fatal("no error without a folder")
	}
}

func TestTheDraftKeyIsPrivateAndStays(t *testing.T) {
	dir := t.TempDir()
	first, err := DraftKey(dir)
	if err != nil || len(first) != 32 || mode(t, filepath.Join(dir, "draft-key")) != 0o600 {
		t.Fatalf("%d bytes, %v", len(first), err)
	}
	if again, err := DraftKey(dir); err != nil || string(again) != string(first) {
		t.Errorf("a second start: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "draft-key"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DraftKey(dir); err == nil {
		t.Error("an empty file is no key")
	}
}

func TestTheBrowserHostIsPrivateAndStays(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	first, err := BrowserHost(dir)
	if err != nil || !browserHost.MatchString(first) || mode(t, filepath.Join(dir, "browser-host")) != 0o600 {
		t.Fatal(err, len(first))
	}
	if again, err := BrowserHost(dir); err != nil || again != first {
		t.Fatal("the name changed", err)
	}
	if read, err := ReadBrowserHost(dir); err != nil || read != first {
		t.Fatal("another name was read", err)
	}
	if elsewhere, err := BrowserHost(other); err != nil || elsewhere == first {
		t.Fatal("two installs have one name", err)
	}
	// A name that others can guess is not taken from the file.
	if err := os.WriteFile(filepath.Join(dir, "browser-host"), []byte("sessionbay.localhost"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BrowserHost(dir); err == nil || strings.Contains(err.Error(), "sessionbay.localhost") {
		t.Fatal(err)
	}
}

func TestInfoAndHookFolders(t *testing.T) {
	dir := t.TempDir()
	want := Info{Address: "127.0.0.1:1", PID: 7}
	if err := WriteInfo(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadInfo(dir); err != nil || got != want {
		t.Fatal(got, err)
	}
	if err := RemoveInfo(dir); err != nil {
		t.Fatal(err)
	}
	if err := RemoveInfo(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadInfo(dir); err == nil {
		t.Fatal("read what was removed")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteHookFolders(dir, []string{link, "/no/such"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "hooks.json"))
	real, _ := filepath.EvalSymlinks(dir)
	if err != nil || !strings.Contains(string(raw), `"`+real+`"`) || !strings.Contains(string(raw), `"/no/such"`) ||
		mode(t, filepath.Join(dir, "hooks.json")) != 0o600 {
		t.Fatal(string(raw), err)
	}
}

func TestHookFoldersAreReadBack(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadHookFolders(dir); err == nil {
		t.Fatal("no file, no error")
	}
	want := filepath.Join(dir, "not-yet")
	if err := WriteHookFolders(dir, []string{want}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHookFolders(dir)
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatal(got, err)
	}
}

// daemon.json of an earlier version holds the kernel's boot id alone.
func TestADaemonRecordedWithTheOlderBootIDIsAlive(t *testing.T) {
	info, err := OwnInfo("127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	info.Boot, _, _ = strings.Cut(info.Boot, "/")
	if alive, err := info.Alive(); err != nil || !alive {
		t.Errorf("%v %v", alive, err)
	}
}

func TestServerIDStays(t *testing.T) {
	dir := t.TempDir()
	first, err := ServerID(dir)
	if err != nil || len(first) != 32 {
		t.Fatalf("%q %v", first, err)
	}
	if again, err := ServerID(dir); err != nil || again != first {
		t.Errorf("%q %v", again, err)
	}
	if other, err := ServerID(t.TempDir()); err != nil || other == first {
		t.Errorf("%q %v", other, err)
	}
	if err := os.WriteFile(filepath.Join(dir, serverFile), []byte("nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ServerID(dir); err == nil {
		t.Errorf("took %q", got)
	}
}
