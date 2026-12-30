package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstallMacStagesVerifiedAppAndDetachesImage(t *testing.T) {
	for _, notarized := range []bool{true, false} {
		name := "notarized"
		if !notarized {
			name = "notarization rejected"
		}
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			image := filepath.Join(base, "archive")
			destination := filepath.Join(base, "release")
			r, _ := offeredRelease("darwin", "arm64")
			if err := os.WriteFile(image, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			var calls []string
			var mount string
			run := func(_ context.Context, tool string, args ...string) ([]byte, error) {
				calls = append(calls, filepath.Base(tool)+" "+args[0])
				switch tool {
				case "/usr/bin/hdiutil":
					if args[0] == "attach" {
						mount = args[len(args)-1]
					} else if args[len(args)-1] != mount {
						t.Fatalf("detach used an unexpected mount: %v", args)
					} else if !slices.Contains(args, "-force") {
						return nil, errors.New("fixture detach was busy")
					}
				case "/usr/bin/ditto":
					path := filepath.Join(destination, r.executable)
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						t.Fatal(err)
					}
					return nil, os.WriteFile(path, []byte("fixture"), 0700)
				case "/usr/bin/codesign":
					if !strings.Contains(strings.Join(args, " "), chromiumMacTeam) {
						t.Fatal("missing pinned signing team")
					}
				case "/usr/sbin/spctl":
					if notarized {
						return []byte("fixture: accepted\nsource=Notarized Developer ID\n"), nil
					}
					return []byte("fixture: accepted\nsource=Developer ID\n"), nil
				default:
					t.Fatalf("unexpected tool: %s", tool)
				}
				return nil, nil
			}
			err := installMac(t.Context(), r, image, destination, run)
			if (err == nil) != notarized {
				t.Fatalf("installMac = %v (notarized = %v)", err, notarized)
			}
			want := []string{"hdiutil attach", "ditto --norsrc", "codesign --verify", "spctl --assess", "hdiutil detach", "hdiutil detach"}
			if !slices.Equal(calls, want) {
				t.Fatalf("commands = %v, want %v", calls, want)
			}
			if _, err := os.Stat(mount); !os.IsNotExist(err) {
				t.Fatalf("detached mountpoint = %v", err)
			}
		})
	}
}
