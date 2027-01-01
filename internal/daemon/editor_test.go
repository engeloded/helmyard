package daemon

import (
	"context"
	"io"
	"testing"

	"github.com/engeloded/sessionbay/internal/editor"
)

func TestTheEditorIsOfferedOnlyWhereItCanBeInstalled(t *testing.T) {
	run := func(context.Context, string, ...string) (string, error) { return "", nil }
	for _, c := range []struct {
		goos, arch string
		uid        int
		want       bool
	}{{"linux", "amd64", 1000, true}, {"linux", "arm64", 1000, true}, {"darwin", "arm64", 501, true}, {"darwin", "amd64", 501, true}, {"linux", "riscv64", 1000, false}, {"freebsd", "amd64", 1000, false}, {"linux", "amd64", 0, false}} {
		if got := editorSetup(c.goos, c.arch, c.uid, run, "/home/u", "/data"); (got != nil) != c.want {
			t.Errorf("%+v", c)
		}
	}
	if editorSetup("linux", "amd64", 1000, nil, "/home/u", "/data") != nil {
		t.Error("offered without a way to run commands")
	}
	if e := editorSetup("linux", "amd64", 1000, run, "/home/u", "/data")(io.Discard); e.Pin.Version != editor.Pinned.Version || e.Downloads != editor.Downloads || e.DataDir != "/data" {
		t.Errorf("%+v", e)
	}
}
