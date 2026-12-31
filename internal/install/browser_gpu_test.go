package install

import (
	"context"
	"errors"
	"io"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/browser/hostgraphics"
)

func TestBrowserGPUSetup(t *testing.T) {
	pkg := []string{"/usr/bin/apt-get", "--no-remove", "--no-upgrade", "--no-install-recommends", "install", "mesa-vulkan-drivers:" + runtime.GOARCH}
	group := []string{"/usr/sbin/usermod", "--append", "--groups", "render", "--", "fixture"}
	for _, tc := range []struct {
		name, release, input                     string
		wrongUID, queryFailed                    bool
		device                                   hostgraphics.Device
		installed, member, terminal, failPackage bool
		want                                     [][]string
	}{
		{name: "Debian setup", release: "ID=debian", input: "y\n", terminal: true, device: hostgraphics.Device{RenderGroup: true}, want: [][]string{pkg, group}},
		{name: "Ubuntu driver only", release: "ID=ubuntu", input: "y\n", terminal: true, device: hostgraphics.Device{Accessible: true, RenderGroup: true}, want: [][]string{pkg}},
		{name: "declined", release: "ID=debian", input: "n\n", terminal: true, device: hostgraphics.Device{RenderGroup: true}},
		{name: "unattended", release: "ID=debian", input: "y\n", device: hostgraphics.Device{RenderGroup: true}},
		{name: "already configured", release: "ID=debian", terminal: true, installed: true, member: true, device: hostgraphics.Device{Accessible: true, RenderGroup: true}},
		{name: "stale group credentials", release: "ID=debian", terminal: true, installed: true, member: true, device: hostgraphics.Device{RenderGroup: true}},
		{name: "custom device permissions", release: "ID=debian", terminal: true, device: hostgraphics.Device{}},
		{name: "distro without package recipe", release: "ID=fedora", terminal: true, device: hostgraphics.Device{RenderGroup: true}},
		{name: "mismatched account is rejected", release: "ID=debian", wrongUID: true, input: "y\n", terminal: true, device: hostgraphics.Device{RenderGroup: true}},
		{name: "package database failure is rejected", release: "ID=debian", queryFailed: true, input: "y\n", terminal: true, device: hostgraphics.Device{RenderGroup: true}},
		{name: "failed package leaves group alone", release: "ID=debian", input: "y\n", terminal: true, failPackage: true, device: hostgraphics.Device{RenderGroup: true}, want: [][]string{pkg}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls [][]string
			h := &Host{OS: "linux", OSRelease: tc.release, UID: 1000, User: "fixture", Terminal: tc.terminal, In: strings.NewReader(tc.input), Out: io.Discard,
				Run: func(_ context.Context, name string, args ...string) (string, error) {
					if name == "/usr/bin/id" {
						if args[0] == "-u" {
							if tc.wrongUID {
								return "1001", nil
							}
							return "1000", nil
						}
						if tc.member {
							return "fixture render", nil
						}
						return "fixture", nil
					}
					if tc.installed {
						return "installed", nil
					}
					if args[len(args)-1] != "mesa-vulkan-drivers:"+runtime.GOARCH {
						t.Fatalf("queried wrong package: %v", args)
					}
					if tc.queryFailed {
						return "", errors.New("database unreadable")
					}
					return "", missingGPUPackage{}
				},
				Interactive: func(_ context.Context, name string, args ...string) error {
					if name != "/usr/bin/sudo" {
						t.Errorf("unexpected privileged command %q", name)
					}
					calls = append(calls, args)
					if tc.failPackage {
						return errors.New("package manager failed")
					}
					return nil
				},
			}
			err := h.setupBrowserGPU(t.Context(), tc.device)
			if (err != nil) != (tc.failPackage || tc.wrongUID || tc.queryFailed) || !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("commands %v, error %v, want commands %v", calls, err, tc.want)
			}
		})
	}
}

type missingGPUPackage struct{}

func (missingGPUPackage) Error() string { return "package absent" }
func (missingGPUPackage) ExitCode() int { return 1 }
