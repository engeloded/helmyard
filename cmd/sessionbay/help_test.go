package main

import (
	"strings"
	"testing"
)

func TestHelpListsWhatThereIs(t *testing.T) {
	daemonIn(t)
	for name, flags := range map[string][]string{
		"launch": {"agent", "model", "effort", "permissions", "cwd", "label", "ticket", "action", "group", "recovery", "no-parent", "prompt-file", "shell", "temporary", "json"},
		"resume": {"agent", "model", "effort", "permissions", "search", "json"},
	} {
		code, out := command(name, "--help")
		if code != exitOK {
			t.Errorf("%s: %d", name, code)
		}
		for _, one := range flags {
			if !strings.Contains(out, "  --"+one) {
				t.Errorf("%s: no --%s in\n%s", name, one, out)
			}
		}
		for _, said := range []string{permissionHelp, "--agent claude (default)", "--model opus  --effort low|max", "--model old\n", "did not tell its models"} {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in\n%s", name, said, out)
			}
		}
	}
	t.Setenv("SESSIONBAY_DATA_DIR", t.TempDir())
	if code, out := command("launch", "-h"); code != exitOK || !strings.Contains(out, "are not listed: no daemon") {
		t.Errorf("without a daemon: %d\n%s", code, out)
	}
}

func TestHelpHasTheModelsOfTheConfiguration(t *testing.T) {
	var out strings.Builder
	printModels(&out, []string{"mine"}, nil)
	if out.String() != "  --model mine\n" {
		t.Errorf("%q", out.String())
	}
}
