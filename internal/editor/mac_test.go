package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Nothing here runs on a Mac: launchctl is a fake, and the program is no program of Microsoft's.
func newMac(t *testing.T, names ...string) *rig {
	r := newRig(t)
	r.e.OS, r.e.Arch, r.e.UID, r.e.RuntimeDir = "darwin", "arm64", 501, ""
	r.e.Env = map[string]string{"PATH": "/opt/homebrew/bin:/usr/bin", "SHELL": "/bin/zsh"}
	r.e.DataDir = filepath.Join(r.home, "d & <d>")
	var raw bytes.Buffer
	files := zip.NewWriter(&raw)
	for _, name := range append(names, "../evil", "code") {
		f, err := files.Create(name)
		r.check(err)
		_, err = f.Write([]byte("fake"))
		r.check(err)
	}
	r.check(files.Close())
	r.setArchive(raw.Bytes())
	return r
}

func TestInstallAndUninstallOnAMac(t *testing.T) {
	r := newMac(t)
	r.check(r.install(true))
	program := filepath.Join(r.e.cliDir(), "1.2.3", "code")
	if info, err := os.Stat(program); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", info, err)
	}
	if s := r.state(); !s.Running() || s.Socket != filepath.Join(r.e.DataDir, "run", "vs", "editor.sock") {
		t.Errorf("%+v", s)
	}
	plist := filepath.Join(r.home, "Library", "LaunchAgents", "local.sessionbay.editor.plist")
	if _, err := os.Stat(plist); err != nil {
		t.Fatal(err)
	}
	if status, err := r.e.Status(context.Background()); err != nil || !status.Active {
		t.Errorf("%+v %v", status, err)
	}
	// Again, it is left alone; one that was stopped starts, and a new version replaces it.
	r.check(r.install(false))
	if r.count("launchctl boot") != 0 || r.downloads != 1 {
		t.Errorf("%q", r.calls)
	}
	r.stop()
	r.check(r.install(false))
	if r.count("launchctl bootstrap") != 1 {
		t.Errorf("%q", r.calls)
	}
	r.e.Pin.Commit = "other"
	r.check(r.install(false))
	if r.count("launchctl bootout") != 1 || r.count("launchctl bootstrap") != 1 || r.count("systemctl") != 0 {
		t.Errorf("%q", r.calls)
	}

	r.check(r.e.Uninstall(context.Background(), false))
	if got := r.files(); len(got) != 0 {
		t.Errorf("left %q", got)
	}
	if _, err := os.Stat(filepath.Join(r.e.DataDir, "run")); !os.IsNotExist(err) {
		t.Error("the folder of the sockets is left")
	}
}

func (r *rig) count(prefix string) (n int) {
	for _, call := range r.calls {
		if strings.HasPrefix(call, prefix) {
			n++
		}
	}
	return n
}

func TestWhatIsRefusedOnAMac(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(*rig)
		says  string
	}{
		"no license": {func(*rig) {}, "--accept-vscode-license"},
		"no desktop": {func(r *rig) { r.fails["launchctl print gui/501"] = true }, "desktop"},
		"long path":  {func(r *rig) { r.e.DataDir = filepath.Join(r.home, strings.Repeat("x", 90)) }, "too long"},
		"foreign plist": {func(r *rig) {
			r.check(os.MkdirAll(filepath.Dir(r.e.unitPath()), 0o700))
			r.check(os.WriteFile(r.e.unitPath(), []byte("<plist/>"), 0o600))
		}, "not of this installer"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newMac(t)
			c.spoil(r)
			if err := r.install(name != "no license"); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v", err)
			}
			if r.downloads != 0 {
				t.Error("downloaded")
			}
		})
	}
	r := newMac(t)
	r.setArchive(archive(t, "code"))
	if err := r.install(true); err == nil || len(r.files()) != 0 {
		t.Errorf("a tar was taken for a zip: %v, %q", err, r.files())
	}
}

func TestPinsOfEveryPlatform(t *testing.T) {
	for _, name := range platforms {
		if sum := Pinned.SHA256[name]; len(sum) != 64 || strings.ToLower(sum) != sum {
			t.Errorf("%s: %q", name, sum)
		}
	}
}

// argsOf are the ProgramArguments of a property list.
func argsOf(t *testing.T, plist []byte) (args []string) {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(plist))
	for within := false; ; {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return args
		}
		if err != nil {
			t.Fatal(err)
		}
		switch e := token.(type) {
		case xml.StartElement:
			within = within || e.Name.Local == "array"
			if within && e.Name.Local == "string" {
				var arg string
				if err := d.DecodeElement(&arg, &e); err != nil {
					t.Fatal(err)
				}
				args = append(args, arg)
			}
		case xml.EndElement:
			within = within && e.Name.Local != "array"
		}
	}
}

func TestTheJobOnAMac(t *testing.T) {
	r := newMac(t)
	plist, err := r.e.plist(r.e.Env)
	r.check(err)
	args := argsOf(t, plist)
	if args[0] != "/bin/zsh" || !strings.Contains(string(plist), "<key>AbandonProcessGroup</key>\n\t<false/>") {
		t.Errorf("%s", plist)
	}
	// It starts the same as the unit on Linux.
	text, err := unit(Dir(r.e.DataDir), r.e.Pin)
	r.check(err)
	for _, arg := range args {
		if strings.HasPrefix(arg, "--") && !strings.Contains(string(text), " "+arg) {
			t.Errorf("Linux has no %s", arg)
		}
	}
	if n := strings.Count(string(text)[strings.Index(string(text), "serve-web"):], " --"); n != len(slices.DeleteFunc(slices.Clone(args), func(a string) bool { return !strings.HasPrefix(a, "--") })) {
		t.Errorf("Linux has %d options: %q", n, args)
	}

	// The command line as launchd hands it on, with a program that prints what it gets.
	r.check(os.MkdirAll(filepath.Dir(args[4]), 0o700))
	r.check(os.WriteFile(args[4], []byte("#!/bin/sh\necho \"$SESSIONBAY_X|$OTHER|$TMPDIR|$1|$2|$3\"\n"), 0o700))
	r.check(os.MkdirAll(r.e.socketDir(), 0o755))
	r.check(os.WriteFile(filepath.Join(r.e.socketDir(), socketName), nil, 0o600)) // of an editor that was killed
	shells := []string{"/bin/bash"}
	if zsh, err := exec.LookPath("zsh"); err == nil {
		shells = append(shells, zsh)
	}
	for _, shell := range shells {
		cmd := exec.Command(shell, args[1:]...)
		cmd.Env = []string{"HOME=" + r.home, "PATH=/usr/bin:/bin", "SESSIONBAY_X=secret", "OTHER=kept"}
		want := "|kept|" + r.e.socketDir() + "|serve-web|--socket-path|" + filepath.Join(r.e.socketDir(), socketName) + "\n"
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("%s: %v %q", shell, err, out)
		}
		if entries, err := os.ReadDir(r.e.socketDir()); err != nil || len(entries) != 0 {
			t.Errorf("%s: old sockets stay: %v %v", shell, entries, err)
		}
		if info, err := os.Stat(r.e.socketDir()); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", shell, info, err)
		}
	}
}
