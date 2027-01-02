package install

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"strings"
	"testing"
)

// tmuxRig is a host whose tmux is missing or old until the fake package manager has run.
func tmuxRig(t *testing.T, old bool) (*rig, *[]string) {
	t.Helper()
	r := newRig(t)
	installed, ran := false, []string{}
	if old {
		r.answers["tmux -V"] = "tmux 3.0a\n"
	}
	r.host.OSRelease = "ID=ubuntu\n"
	r.host.LookPath = func(name string) (string, error) {
		if name == "tmux" && !old && !installed {
			return "", fs.ErrNotExist
		}
		return "/usr/bin/" + name, nil
	}
	r.host.Interactive = func(_ context.Context, name string, args ...string) error {
		ran = append(ran, strings.Join(append([]string{name}, args...), " "))
		installed, r.answers["tmux -V"] = true, "tmux 3.4\n"
		return nil
	}
	return r, &ran
}

func (r *rig) types(answer string) {
	r.host.Terminal = true
	r.host.In, r.host.lines = strings.NewReader(answer), nil
}

func TestTmuxIsInstalledWithPermissionOnly(t *testing.T) {
	for _, c := range []struct {
		os, release string
		old         bool
		command     string
	}{
		{"linux", "ID=ubuntu\n", false, "sudo apt install tmux"},
		{"linux", "ID=debian\n", true, "sudo apt install tmux"},
		{"linux", "ID=fedora\n", false, "sudo dnf install tmux"},
		{"linux", "ID=fedora\n", true, "sudo dnf upgrade tmux"},
		{"linux", "ID=arch\n", false, "sudo pacman -S tmux"},
		{"darwin", "", false, "brew install tmux"},
		{"darwin", "", true, "brew install tmux"},
	} {
		r, ran := tmuxRig(t, c.old)
		r.host.OS, r.host.OSRelease = c.os, c.release
		if c.os == "darwin" {
			no := false
			r.options.Service = &no
			r.host.FindAgent = func(context.Context, string, string) error { return nil }
		}
		before := r.tree()

		// Nobody to ask, and the default, change nothing.
		for _, answer := range []*string{nil, new("\n"), new("n\n")} {
			r.out.Reset()
			if answer != nil {
				r.types(*answer)
			}
			err := r.install()
			if err == nil || !strings.Contains(err.Error(), c.command) {
				t.Errorf("%s: %v", c.command, err)
			}
			asked := strings.Contains(r.out.String(), "[y/N]")
			if asked != (answer != nil) || asked && !strings.Contains(r.out.String(), "  "+c.command+"\n") {
				t.Errorf("%s: %q", c.command, r.out)
			}
		}
		if len(*ran) != 0 || !maps.Equal(before, r.tree()) {
			t.Fatalf("%s: without a yes: %q", c.command, *ran)
		}

		r.types("y\n")
		r.check(r.install())
		if len(*ran) != 1 || (*ran)[0] != c.command {
			t.Errorf("%s: ran %q", c.command, *ran)
		}
	}
}

func TestTmuxThatCannotBeOffered(t *testing.T) {
	// Homebrew is never installed, and other package managers are only named.
	for _, c := range []struct{ os, release, says string }{
		{"darwin", "", "https://brew.sh"},
		{"linux", "ID=alpine\n", "sudo apk add tmux"},
		{"linux", "ID=unheard\n", "package manager"},
	} {
		r, ran := tmuxRig(t, false)
		r.host.OS, r.host.OSRelease = c.os, c.release
		look := r.host.LookPath
		r.host.LookPath = func(name string) (string, error) {
			if name == "brew" {
				return "", fs.ErrNotExist
			}
			return look(name)
		}
		no := false
		r.options.Service = &no
		r.host.FindAgent = func(context.Context, string, string) error { return nil }
		r.types("y\n")
		if err := r.install(); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", c.says, err)
		}
		if len(*ran) != 0 || strings.Contains(r.out.String(), "[y/N]") {
			t.Errorf("%s: %q %q", c.says, *ran, r.out)
		}
	}
}

func TestTmuxIsNotOfferedByADryRun(t *testing.T) {
	r, ran := tmuxRig(t, false)
	r.types("y\n")
	r.options.DryRun = true
	if err := r.install(); err == nil || len(*ran) != 0 {
		t.Errorf("%v %q", err, *ran)
	}
}

func TestAFailedTmuxInstallEndsTheInstall(t *testing.T) {
	r, _ := tmuxRig(t, false)
	before := r.tree()
	r.host.Interactive = func(context.Context, string, ...string) error { return errors.New("exit status 100") }
	r.types("y\n")
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "exit status 100") {
		t.Errorf("%v", err)
	}
	// A command that ends well and leaves no tmux behind is no install of it.
	r.host.Interactive = func(context.Context, string, ...string) error { return nil }
	r.types("y\n")
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "tmux is missing") {
		t.Errorf("%v", err)
	}
	if !maps.Equal(before, r.tree()) {
		t.Error("something was written")
	}
}
