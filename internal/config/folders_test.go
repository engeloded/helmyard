package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAProjectCanHaveMoreFolders(t *testing.T) {
	dir := t.TempDir()
	main, api, lib, link := filepath.Join(dir, "main"), filepath.Join(dir, "api"), filepath.Join(dir, "lib"), filepath.Join(dir, "link")
	for _, err := range []error{os.Mkdir(main, 0o700), os.Mkdir(api, 0o700), os.Mkdir(lib, 0o700), os.Symlink(api, link)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	// The main folder can come after the others, and one that is not there stays.
	gone := filepath.Join(dir, "gone")
	c := loaded(t, "projects: {shop: {folders: ["+api+"/., "+gone+"], folder: "+main+"}, old: {folder: "+lib+"}}\n")
	if got := c.Projects["shop"].All(); !slices.Equal(got, []string{main, api, gone}) {
		t.Error(got)
	}
	if len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], "projects.shop.folders: there is no folder "+gone) {
		t.Errorf("%q", c.Warnings)
	}
	for _, p := range c.Settings().Projects {
		if p.Folders == nil || p.Name == "old" && len(p.Folders) != 0 || p.Name == "shop" && len(p.Folders) != 2 {
			t.Errorf("%+v", p)
		}
	}
	for text, want := range map[string]string{
		"{folders: [" + api + "]}":                                    "needs projects.a.folder, the main one",
		"{folder: " + main + ", folders: [" + main + "/.]}":           "is there twice",
		"{folder: " + main + ", folders: [" + api + ", " + api + "]}": "is there twice",
		"{folder: " + main + ", folders: [api]}":                      "needs an absolute path or ~/",
		"{folder: " + main + ", folders: " + api + "}":                "needs a list",
	} {
		if _, err := load(t, "projects: {a: "+text+"}\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	two := func(a, b, mode string) (*Config, error) {
		return load(t, "projects:\n  a: {folder: "+main+", folders: ["+a+"]}\n  b: {folder: "+lib+", folders: ["+b+"], tasks: {mode: "+mode+"}}\n")
	}
	// With tickets in both, no folder can be in both, also by another name.
	_, err := load(t, "projects:\n  a: {folder: "+main+", folders: ["+api+"], tasks: {mode: builtin}}\n  b: {folder: "+lib+", folders: ["+link+"], tasks: {mode: builtin}}\n")
	if err == nil || !strings.Contains(err.Error(), `projects.b.folders: is the folder of project "a" too`) {
		t.Error(err)
	}
	_, err = load(t, "projects:\n  a: {folder: "+main+", tasks: {mode: builtin}}\n  b: {folder: "+main+", tasks: {mode: builtin}}\n")
	if err == nil || !strings.Contains(err.Error(), `projects.b.folder: is the folder of project "a" too`) {
		t.Error(err)
	}
	_, err = load(t, "projects:\n  a: {folder: "+main+", tasks: {mode: builtin}}\n  b: {folders: ["+main+"], tasks: {mode: builtin}}\n")
	if err == nil || !strings.Contains(err.Error(), "needs projects.b.folder, the main one") {
		t.Error(err)
	}
	// Else it is said where the sessions there go.
	for mode, winner := range map[string]string{"off": "a", "builtin": "b"} {
		c, err := two(api, link, mode)
		if err != nil || len(warned(c)) != 1 || !strings.HasSuffix(warned(c)[0], "is a folder of a and b: sessions there belong to "+winner) {
			t.Errorf("%s: %v %q", mode, err, c.Warnings)
		}
	}
	// A name twice in one project is fine with tickets too.
	if _, err := load(t, "projects: {a: {folder: "+api+", folders: ["+link+"], tasks: {mode: builtin}}}\n"); err != nil {
		t.Error(err)
	}
}
