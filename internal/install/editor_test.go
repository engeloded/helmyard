package install

import (
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditorIsAskedForAndRemembered(t *testing.T) {
	r := newRig(t)
	e := r.withEditor()
	before := r.tree()
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "--vscode or --no-vscode") {
		t.Errorf("nobody to ask: %v", err)
	}
	yes, no := true, false
	r.options.VSCode, e.noAnswer = &yes, true
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "--accept-vscode-license") || !strings.Contains(err.Error(), "--no-vscode") {
		t.Errorf("no license: %v", err)
	}
	if !maps.Equal(before, r.tree()) {
		t.Error("something was written before the answer")
	}
	r.options.DryRun = true
	r.check(r.install())
	if r.called("license")+r.called("editor") != 0 || !strings.Contains(r.out.String(), "install VS Code") {
		t.Errorf("dry run: %q", r.calls)
	}
	r.options.DryRun, e.noAnswer = false, false

	// The default is no, and a refused license is a no.
	r.options.VSCode, r.host.Terminal = nil, true
	for _, answers := range []string{"\n", "y\n"} {
		e.refuses = true
		r.host.In, r.host.lines = strings.NewReader(answers), nil
		r.check(r.install())
		if r.called("editor install") != 0 {
			t.Errorf("%q: %q", answers, r.calls)
		}
	}
	r.host.Terminal = false
	r.check(r.install()) // the earlier answer
	if r.called("editor install") != 0 {
		t.Errorf("%q", r.calls)
	}

	r.options.VSCode, r.options.AcceptLicense = &yes, true
	r.check(r.install())
	if r.called("license true") != 1 || r.called("editor install true") != 1 {
		t.Errorf("%q", r.calls)
	}
	r.options.VSCode, r.options.AcceptLicense, e.refuses = nil, false, false
	r.check(r.install())
	if r.called("editor install false") != 1 {
		t.Errorf("an upgrade: %q", r.calls)
	}
	r.options.VSCode = &no
	r.check(r.install())
	if r.called("editor") != 0 || !strings.Contains(r.out.String(), "helmyard editor uninstall") {
		t.Errorf("%q", r.calls)
	}
	// Taken out by its own command since.
	r.options.VSCode, e.installed = nil, false
	r.check(r.install())
	if r.called("editor") != 0 {
		t.Errorf("%q", r.calls)
	}

	r.check(r.uninstall(Removal{}))
	if r.called("editor uninstall false") != 1 {
		t.Errorf("%q", r.calls)
	}
}

func TestAFailingEditorDoesNotFailTheInstall(t *testing.T) {
	r := newRig(t)
	e := r.withEditor()
	yes := true
	r.options.VSCode, r.options.AcceptLicense, e.fails = &yes, true, errors.New("blocked")
	r.check(r.install())
	if out := r.out.String(); !strings.Contains(out, "blocked") || !strings.Contains(out, "helmyard editor install") || !strings.Contains(out, "is installed.") {
		t.Error(out)
	}
	if err := r.uninstall(Removal{}); err == nil || r.read(r.paths().program) == "" {
		t.Errorf("an editor that stays: %v", err)
	}
}

func TestDataDirOfAnInstallFromAnotherShell(t *testing.T) {
	r := newRig(t)
	r.host.Env["HELMYARD_DATA_DIR"] = filepath.Join(r.home, "my data")
	r.check(r.install())
	if dir, err := DataDir(r.home, nil); err != nil || dir != r.paths().data {
		t.Errorf("%q %v", dir, err)
	}
}
