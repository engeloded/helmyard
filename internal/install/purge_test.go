package install

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/remote"
)

const tagged = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"'/old/sessionbay' hook claude # sessionbay-hook"}]}]}}`

func (r *rig) purge(words string) error {
	r.host.In, r.host.lines = strings.NewReader(words), nil
	r.out.Reset()
	return r.uninstall(Removal{Purge: true})
}

func (r *rig) exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestPurgeLeavesWhatIsNotSessionBays(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	p := r.paths()
	for _, name := range []string{"ledger.db", "ledger.db-wal", "ledger.db.lock", "token", ".token-123", "photos/a.png", "claude-mod/0123/hooks/report.ts", "markers/m.json"} {
		r.write(filepath.Join(p.data, name), "x")
	}
	r.write(p.config, "")
	r.write(filepath.Join(p.configDir, "jira-token"), "secret")
	r.write(p.config+".backup-20260102T030405.000000001Z", "old")
	mine := []string{filepath.Join(p.data, "my notes"), filepath.Join(p.configDir, "mine", "a")}
	for _, path := range mine {
		r.write(path, "mine")
	}
	r.check(r.purge("delete\n"))
	for _, path := range mine {
		if r.read(path) != "mine" || !strings.Contains(r.out.String(), path) && !strings.Contains(r.out.String(), filepath.Dir(path)) {
			t.Errorf("%s is gone or not named:\n%s", path, r.out)
		}
	}
	for dir, want := range map[string]string{p.data: "my notes", p.configDir: "mine"} {
		if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != want {
			t.Errorf("%s holds %v", dir, entries)
		}
	}
}

func TestPurgeFollowsLinkedFolders(t *testing.T) {
	r := newRig(t)
	p := r.paths()
	disk := filepath.Join(r.home, "disk")
	r.write(filepath.Join(disk, "data", "token"), "secret")
	r.write(filepath.Join(disk, "config", "config.yaml"), "")
	r.write(filepath.Join(disk, "config", "jira-token"), "secret")
	r.write(filepath.Join(disk, "dotfiles", "hook token"), "secret")
	for link, target := range map[string]string{p.data: "data", p.configDir: "config"} {
		r.check(os.MkdirAll(filepath.Dir(link), 0o700))
		r.check(os.Symlink(filepath.Join(disk, target), link))
	}
	r.check(os.Symlink(filepath.Join(disk, "dotfiles", "hook token"), filepath.Join(p.data, "webpush.json")))
	r.check(r.install())
	r.check(r.purge("delete\n"))
	for _, path := range []string{p.data, p.configDir, filepath.Join(disk, "data"), filepath.Join(disk, "config")} {
		if r.exists(path) {
			t.Errorf("%s is left", path)
		}
	}
	// What one entry links to can be anybody's: it stays and is named.
	if left := filepath.Join(disk, "dotfiles", "hook token"); !r.exists(left) || !strings.Contains(r.out.String(), "left: "+left) {
		t.Errorf("%s", r.out)
	}
}

// What the daemon keeps of sessions and of Browser is data too, logins of websites among it.
func TestPurgeDeletesWhatTheDaemonKeeps(t *testing.T) {
	r := newRig(t)
	data := filepath.Join(r.home, ".local", "share", "sessionbay")
	r.check(agentname.Write(data, "one", agentname.Handover{Name: "a name"}))
	for _, name := range []string{
		"names/.name-1", "browser/profiles/1.2.3/work/Cookies", "browser/runtime/lock", "context-limits.json", "builtin-commands.json",
		"builtin-commands.json.home/.claude/a", "pulls-cache.json", ".pulls-cache-1", ".context-limits.json-1", ".builtin-commands.json-1",
	} {
		r.write(filepath.Join(data, filepath.FromSlash(name)), "x")
	}
	r.check(r.install())
	r.check(r.purge("delete\n"))
	if r.exists(data) {
		t.Errorf("left %q", names(r.tree()))
	}
}

// The data folder can be one that the user has other things in, also under the same plain words.
func TestPurgeInASharedFolder(t *testing.T) {
	r := newRig(t)
	data, away := filepath.Join(r.home, "project"), filepath.Join(r.home, "away")
	r.host.Env["SESSIONBAY_DATA_DIR"] = data
	mine := []string{
		"project/browser/src/main.ts", "project/names/girls.json", "project/names/list.txt", "project/names.txt", "project/browser-old/a",
		"project/.pulls-cache", "project/context-limits.json.bak", "away/profiles/a",
	}
	for _, name := range mine {
		r.write(filepath.Join(r.home, filepath.FromSlash(name)), `{"name": 1, "mine": true}`)
	}
	r.write(filepath.Join(data, "names", "alice.json"), `{"name": "Alice"}`)
	r.check(agentname.Write(data, "one", agentname.Handover{Name: "a name"}))
	r.write(filepath.Join(data, "browser", "profiles", "1.2.3", "work", "Cookies"), "x")
	r.check(os.Symlink(away, filepath.Join(data, "browser", "profiles", "1.2.3", "linked")))
	r.check(r.install())
	r.check(r.purge("delete\n"))
	for _, name := range mine {
		if !r.exists(filepath.Join(r.home, filepath.FromSlash(name))) {
			t.Errorf("%s is gone", name)
		}
	}
	for _, name := range []string{"browser/profiles", "names/one.json"} {
		if r.exists(filepath.Join(data, filepath.FromSlash(name))) {
			t.Errorf("%s is left", name)
		}
	}
	if !strings.Contains(r.out.String(), "in "+filepath.Join(data, "browser")+": profiles") || !strings.Contains(r.out.String(), "stays: alice.json, girls.json, list.txt") {
		t.Errorf("%s", r.out)
	}
}

// A link can lead to anybody's folder, and a file is no folder of SessionBay's.
func TestPurgeLeavesALinkInPlaceOfAFolder(t *testing.T) {
	r := newRig(t)
	data, away := r.paths().data, filepath.Join(r.home, "away")
	r.write(filepath.Join(away, "profiles", "a"), "mine")
	r.write(filepath.Join(data, "names"), "mine")
	r.check(os.Symlink(away, filepath.Join(data, "browser")))
	r.check(r.install())
	r.check(r.purge("delete\n"))
	if !r.exists(filepath.Join(away, "profiles", "a")) || !r.exists(filepath.Join(data, "names")) || !strings.Contains(r.out.String(), "stays: browser, names") || !strings.Contains(r.out.String(), "left: "+away+", which was linked to") {
		t.Errorf("%s", r.out)
	}
}

// The token stands in the usual folder also when the configuration does not.
func TestPurgeWithAConfigurationElsewhere(t *testing.T) {
	r := newRig(t)
	config := filepath.Join(r.home, "etc", "work.yaml")
	r.host.Env["SESSIONBAY_CONFIG"] = config
	token, mine := filepath.Join(r.home, ".config", "sessionbay", "jira-token"), filepath.Join(r.home, "etc", "other")
	backup := config + ".backup-20260102T030405.000000001Z"
	for _, path := range []string{config, token, mine, backup} {
		r.write(path, "x")
	}
	r.check(r.install())
	r.check(r.purge("delete\n"))
	if r.exists(config) || r.exists(backup) || r.exists(token) || !r.exists(mine) {
		t.Errorf("left %q", names(r.tree()))
	}
}

func TestPurgeWithoutAManifest(t *testing.T) {
	r := newRig(t)
	r.withEditor()
	p := r.paths()
	r.write(filepath.Join(p.data, "token"), "x")
	r.write(p.socket, "")
	r.answers["tmux -S "+p.socket+" list-sessions -F #{session_name}"] = "one\n"
	if err := r.purge("delete\n"); err == nil || !strings.Contains(err.Error(), "--stop-sessions") || !r.exists(filepath.Join(p.data, "token")) {
		t.Fatalf("%v", err)
	}
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	r.check(r.uninstall(Removal{Purge: true, StopSessions: true}))
	if r.called("editor uninstall true") != 1 || r.called("tmux -S "+p.socket+" kill-server") != 1 || r.exists(p.data) {
		t.Errorf("%q", r.calls)
	}
}

func TestHooksThatNoManifestListsGoToo(t *testing.T) {
	r := newRig(t)
	no := false
	r.options.Hooks = &no
	r.check(r.install())
	usual, chosen := filepath.Join(r.home, ".claude", "settings.json"), filepath.Join(r.home, "chosen", "settings.json")
	r.host.Env["CLAUDE_CONFIG_DIR"] = filepath.Dir(chosen)
	r.write(usual, tagged)
	r.write(chosen, tagged)
	r.check(r.uninstall(Removal{}))
	for _, path := range []string{usual, chosen} {
		if strings.Contains(r.read(path), "sessionbay-hook") {
			t.Errorf("%s has our hook", path)
		}
	}
	// Also when nothing is installed any more.
	r.write(usual, tagged)
	r.check(r.uninstall(Removal{}))
	if strings.Contains(r.read(usual), "sessionbay-hook") {
		t.Error("the hook stays without a manifest")
	}
}

// Nobody answers the question for linger: that must not leave half an install.
func TestLingerIsAskedFirstAndNeverStopsTheUninstall(t *testing.T) {
	for name, c := range map[string]struct {
		in    string
		fails bool
	}{"no answer": {"", false}, "refused": {"y\n", true}} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.check(r.install())
			r.host.Terminal, r.host.In, r.host.lines = true, strings.NewReader(c.in), nil
			r.fails["loginctl disable-linger"] = c.fails
			asked := false
			r.check(r.uninstall(Removal{After: func(step string) error {
				if step == "unit" {
					asked = strings.Contains(r.out.String(), "turned linger on")
				}
				return nil
			}}))
			if !asked {
				t.Error("linger was not asked for before the first change")
			}
			if !strings.Contains(r.out.String(), "warning") || !r.linger {
				t.Errorf("%s", r.out)
			}
			if got := names(r.tree()); !slices.Equal(got, []string{".", ".local", ".local/share", ".local/share/sessionbay"}) {
				t.Errorf("left %q", got)
			}
		})
	}
}

func TestTheProgramGoesLast(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.write(filepath.Join(r.paths().data, "token"), "x")
	var steps []string
	r.host.In = strings.NewReader("delete\n")
	r.check(r.uninstall(Removal{Purge: true, After: func(step string) error {
		steps = append(steps, step)
		if step != "program" && !r.exists(r.paths().program) {
			t.Errorf("the program is gone after %s", step)
		}
		return nil
	}}))
	if len(steps) == 0 || steps[len(steps)-1] != "program" {
		t.Errorf("%q", steps)
	}
}

func TestUninstallInsideASessionIsRefused(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	before := r.tree()
	r.host.Env["SESSIONBAY_SESSION_ID"] = "abc"
	err := r.uninstall(Removal{StopSessions: true})
	if err == nil || !strings.Contains(err.Error(), "inside a SessionBay session") || len(r.calls) != 0 || !maps.Equal(before, r.tree()) {
		t.Errorf("%v %q", err, r.calls)
	}
}

// A test with a HOME of its own can still have the data folder of the session that it runs in.
func TestTheDataOfAnotherHomeIsRefused(t *testing.T) {
	for name, do := range map[string]func(*rig) error{
		"install":   (*rig).install,
		"uninstall": func(r *rig) error { return r.uninstall(Removal{}) },
		"purge":     func(r *rig) error { return r.uninstall(Removal{Purge: true}) },
		// As when an older version was installed from the private home before.
		"purge, and both are listed": func(r *rig) error {
			m, err := readManifest(r.paths().manifest())
			r.check(err)
			m.Files[r.paths().program] = "x"
			r.check(m.save(r.paths().manifest()))
			r.write(r.paths().program, "program one")
			return r.uninstall(Removal{Purge: true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.check(r.install())
			token := filepath.Join(r.paths().data, "token")
			r.write(token, "x")
			r.host.Env["SESSIONBAY_DATA_DIR"] = r.paths().data
			installed := r.home
			r.host.Home = filepath.Join(filepath.Dir(r.home), "private")
			r.check(os.MkdirAll(r.host.Home, 0o700))
			before := r.tree(filepath.Join(".local", "share"))
			r.host.In = strings.NewReader("delete\n")
			err := do(r)
			if err == nil || !strings.Contains(err.Error(), "belongs to the SessionBay at "+installed) || len(r.calls) != 0 ||
				!r.exists(token) || !maps.Equal(before, r.tree(filepath.Join(".local", "share"))) {
				t.Errorf("%v %q", err, r.calls)
			}
		})
	}
}

// twoHomes is an install with a service and hooks, whose data a second home without a service uses too. The
// host is that of the second.
func twoHomes(t *testing.T) (r *rig, first, second string) {
	t.Helper()
	r = newRig(t)
	r.check(r.install())
	first, second = r.home, filepath.Join(filepath.Dir(r.home), "second")
	r.write(filepath.Join(r.paths().data, "token"), "x")
	r.host.Env["SESSIONBAY_DATA_DIR"] = r.paths().data
	r.host.Home = second
	r.check(os.MkdirAll(second, 0o700))
	service := false
	r.options.Service, r.options.OtherHome = &service, true
	r.check(r.install())
	if !strings.Contains(r.out.String(), "belongs to the SessionBay at "+filepath.Join(first, ".local", "bin", "sessionbay")+" too") {
		t.Errorf("it does not say whose data it is:\n%s", r.out)
	}
	r.options.Service, r.options.OtherHome = nil, false
	return r, first, second
}

// An update cannot give the flag again, and each home keeps its own answer about the service.
func TestTwoHomesWithOneDataFolderCanBothBeUpgraded(t *testing.T) {
	r, first, second := twoHomes(t)
	for home, service := range map[string]bool{first: true, second: false} {
		r.host.Home = home
		r.check(r.install())
		if got := slices.ContainsFunc(r.calls, func(call string) bool { return strings.HasPrefix(call, "systemctl --user restart") }); got != service {
			t.Errorf("%s: restarted the service: %v, want %v", home, got, service)
		}
	}
}

func TestAnUninstallLeavesTheOtherHomeWithTheSameData(t *testing.T) {
	r, first, second := twoHomes(t)
	r.host.Home = first
	hooks := r.tree(filepath.Join(".local", "share"))
	// The usual folder of the first home is not its own alone any more.
	for _, home := range []string{first, second} {
		r.host.Home = home
		if err := r.uninstall(Removal{}); err == nil || !strings.Contains(err.Error(), "sessionbay uninstall --other-home") {
			t.Errorf("%s: without the flag: %v", home, err)
		}
	}
	r.check(r.uninstall(Removal{OtherHome: true}))
	if r.exists(filepath.Join(second, ".local", "bin", "sessionbay")) {
		t.Error("the program of the second home stays")
	}
	if after := r.tree(filepath.Join(".local", "share")); !maps.Equal(hooks, after) {
		t.Errorf("the first home was changed:\n%v\n%v", hooks, after)
	}
	// It goes on as before the second one came, without a flag.
	r.host.Home = first
	r.write(r.source, "program two")
	r.check(r.install())
	if !slices.ContainsFunc(r.calls, func(call string) bool { return strings.HasPrefix(call, "systemctl --user restart") }) {
		t.Errorf("its service was not restarted: %q", r.calls)
	}
	r.check(r.uninstall(Removal{}))
	if r.exists(filepath.Join(first, ".local", "bin", "sessionbay")) || r.exists(r.paths().unit) {
		t.Error("the first home cannot be uninstalled")
	}
}

// Its settings can be anywhere, also in the home that is uninstalled.
func TestTheHooksOfTheOtherProgramStay(t *testing.T) {
	r, first, second := twoHomes(t)
	r.host.Home = first
	r.options.Hooks = nil
	settings := filepath.Join(filepath.Dir(first), "settings", "settings.json")
	hook := fmt.Sprintf(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"'%s' hook# sessionbay-hook"}]}]}}`, filepath.Join(first, ".local", "bin", "sessionbay"))
	r.write(settings, hook)
	r.host.Env["CLAUDE_CONFIG_DIR"] = filepath.Dir(settings)
	r.host.Home = second
	r.check(r.uninstall(Removal{OtherHome: true}))
	if got, err := os.ReadFile(settings); err != nil || string(got) != hook {
		t.Errorf("%v, %s", err, got)
	}
}

// The skill does not say whose it is, so one outside the usual folders of this home stays and is named.
func TestTheSkillThatCanBeOfTheOtherHomeStays(t *testing.T) {
	r, first, second := twoHomes(t)
	shared := filepath.Join(filepath.Dir(first), "settings")
	r.host.Env["CLAUDE_CONFIG_DIR"] = shared
	none := func(string) string { return "" }
	named := agentskill.DefaultFiles(second, func(string) string { return shared })[0]
	stay := append(agentskill.DefaultFiles(first, none), named)
	gone := agentskill.DefaultFiles(second, none)
	for _, file := range slices.Concat(stay, gone) {
		r.check(agentskill.Install(file))
	}
	r.host.Home = second
	r.check(r.uninstall(Removal{OtherHome: true}))
	for _, file := range stay {
		if !r.exists(file.Path) {
			t.Errorf("%s is gone", file.Path)
		}
	}
	for _, file := range gone {
		if r.exists(file.Path) {
			t.Errorf("%s stays", file.Path)
		}
	}
	if !strings.Contains(r.out.String(), named.Path+" stays") {
		t.Errorf("it does not name the skill that stays:\n%s", r.out)
	}
}

func TestTheSkillOfTheOtherHomeStaysBehindALink(t *testing.T) {
	r, first, second := twoHomes(t)
	none := func(string) string { return "" }
	r.check(agentskill.Install(agentskill.DefaultFiles(first, none)[0]))
	r.check(os.RemoveAll(filepath.Join(second, ".claude")))
	r.check(os.Symlink(filepath.Join(first, ".claude"), filepath.Join(second, ".claude")))
	r.host.Home = second
	r.check(r.uninstall(Removal{OtherHome: true}))
	if !r.exists(agentskill.DefaultFiles(first, none)[0].Path) {
		t.Error("the skill of the first home is gone")
	}
	if !strings.Contains(r.out.String(), agentskill.DefaultFiles(second, none)[0].Path+" stays") {
		t.Errorf("it does not name the skill that stays:\n%s", r.out)
	}
}

func TestTheHooksOfTheHomeThatWasCopiedStay(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	from, to := r.home, filepath.Join(filepath.Dir(r.home), "new home")
	r.check(os.CopyFS(to, os.DirFS(from)))
	before := r.tree()
	r.host.Home = to
	r.check(r.uninstall(Removal{}))
	if after := r.tree(); !maps.Equal(before, after) {
		t.Errorf("the old home was changed:\n%v\n%v", before, after)
	}
}

// A copy of a home lists the program of the old one, and has its own answer all the same.
func TestACopiedHomeKeepsItsAnswerAboutTheService(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	to := filepath.Join(filepath.Dir(r.home), "new home")
	r.check(os.CopyFS(to, os.DirFS(r.home)))
	r.check(os.Remove(filepath.Join(to, ".config", "systemd", "user", "sessionbay.service")))
	r.host.Home = to
	r.check(r.install())
	service := false
	r.options.Service = &service
	r.check(r.install())
	r.options.Service = nil
	r.check(r.install())
	if slices.ContainsFunc(r.calls, func(call string) bool { return strings.HasPrefix(call, "systemctl --user restart") }) {
		t.Errorf("--no-service was forgotten: %q", r.calls)
	}
}

func TestAPurgeOfSharedDataStillAsks(t *testing.T) {
	r, first, _ := twoHomes(t)
	token := filepath.Join(r.paths().data, "token")
	r.host.In = strings.NewReader("no\ndelete\n") // the host reads all its answers from one reader
	if err := r.uninstall(Removal{Purge: true, OtherHome: true}); err == nil || !r.exists(token) {
		t.Errorf("the flag answers the question: %v", err)
	}
	if !strings.Contains(r.out.String(), "only be removed by hand") {
		t.Error("it does not say what the other install loses")
	}
	r.check(r.uninstall(Removal{Purge: true, OtherHome: true}))
	if r.exists(token) || !r.exists(filepath.Join(first, ".local", "bin", "sessionbay")) {
		t.Error("the purge left the data, or took the program of the other home")
	}
}

// The same home by another name, one that was moved, and a copy with data of its own are no other home.
func TestUninstallFromAHomeThatWasLinkedMovedOrCopied(t *testing.T) {
	for name, change := range map[string]func(from, to string) error{
		"link": os.Symlink, "moved": os.Rename, "copied": func(from, to string) error { return os.CopyFS(to, os.DirFS(from)) },
	} {
		for _, custom := range []bool{false, true} {
			if custom && name == "copied" {
				continue // both would use the one folder
			}
			t.Run(fmt.Sprintf("%s, custom %v", name, custom), func(t *testing.T) {
				r := newRig(t)
				if custom {
					r.host.Env["SESSIONBAY_DATA_DIR"] = filepath.Join(filepath.Dir(r.home), "data")
				}
				r.check(r.install())
				to := filepath.Join(filepath.Dir(r.home), "new home")
				r.check(change(r.home, to))
				r.host.Home = to
				r.check(r.uninstall(Removal{}))
			})
		}
	}
}

// A copied home lists the program of the old one, which says nothing about a new data folder.
func TestACopiedHomeCanTakeANewDataFolder(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	to := filepath.Join(filepath.Dir(r.home), "new home")
	r.check(os.CopyFS(to, os.DirFS(r.home)))
	r.host.Home = to
	r.host.Env["SESSIONBAY_DATA_DIR"] = filepath.Join(to, "new data")
	service := false // the copied unit names the folders of the old home, and is refused for that
	r.options.Service = &service
	r.check(r.install())
}

// The folders of an install stay known to a shell that lacks the variables, also after it.
func TestACustomDataFolderIsStillFoundAfterTheUninstall(t *testing.T) {
	for name, service := range map[string]bool{"service": true, "no service": false} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.options.Service = &service
			custom := filepath.Join(r.home, "my data")
			r.host.Env["SESSIONBAY_DATA_DIR"] = custom
			r.check(r.install())
			r.write(filepath.Join(custom, "token"), "x")
			delete(r.host.Env, "SESSIONBAY_DATA_DIR")
			if dir, err := DataDir(r.home, r.host.Env); err != nil || dir != custom {
				t.Fatalf("installed: %q %v", dir, err)
			}
			r.check(r.uninstall(Removal{}))
			if dir, err := DataDir(r.home, r.host.Env); err != nil || dir != custom {
				t.Fatalf("uninstalled: %q %v", dir, err)
			}
			r.check(r.purge("delete\n"))
			if r.exists(custom) || r.exists(filepath.Join(r.home, ".local", "share", "sessionbay")) {
				t.Errorf("left %q", names(r.tree()))
			}
			if dir, _ := DataDir(r.home, r.host.Env); dir == custom {
				t.Error("still points to what was purged")
			}
		})
	}
}

func TestUninstallRefusesBeforeAnyChangeWhenItCannotStopTheDaemon(t *testing.T) {
	r := newRig(t)
	no := false
	r.options.Service = &no
	r.check(r.install())
	r.daemonRuns()
	before := r.tree()
	err := r.uninstall(Removal{StopSessions: true})
	if err == nil || !strings.Contains(err.Error(), "still runs") || !maps.Equal(before, r.tree()) || r.called("POST") != 0 {
		t.Errorf("%v %q", err, r.calls)
	}
}

func TestPurgeCutOffAndRunAgain(t *testing.T) {
	cut := errors.New("cut")
	for _, at := range []string{"unit", "hooks", "tmux", "editor", "linger", "data", "program"} {
		t.Run(at, func(t *testing.T) {
			r := newRig(t)
			r.check(r.install())
			r.host.In = strings.NewReader("delete\n")
			err := r.uninstall(Removal{Purge: true, After: func(step string) error {
				if step == at {
					return cut
				}
				return nil
			}})
			if !errors.Is(err, cut) {
				t.Fatal(err)
			}
			r.check(r.purge("delete\n"))
			if got := names(r.tree()); !slices.Equal(got, []string{"."}) {
				t.Errorf("left %q", got)
			}
		})
	}
}

// The editor's unit takes the variables of a session out, so its cgroup has to tell.
func TestUninstallFromTheEditorsTerminalIsRefused(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	before := r.tree()
	r.calls = nil
	r.host.InEditor = true
	err := r.uninstall(Removal{StopSessions: true})
	if err == nil || !strings.Contains(err.Error(), "VS Code") || len(r.calls) != 0 || !maps.Equal(before, r.tree()) {
		t.Errorf("%v %q", err, r.calls)
	}
}

func TestInstallFromTheEditorsTerminalIsRefused(t *testing.T) {
	r := newRig(t)
	before := r.tree()
	r.host.InEditor = true
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "VS Code") || len(r.calls) != 0 || !maps.Equal(before, r.tree()) {
		t.Errorf("%v %q", err, r.calls)
	}
}

func TestPurgeDeletesChatResults(t *testing.T) {
	r := newRig(t)
	p := r.paths()
	r.check(r.install())
	r.write(filepath.Join(p.data, "chat-results", "a.json"), "a message")
	r.check(r.purge("delete\n"))
	if r.exists(filepath.Join(p.data, "chat-results")) {
		t.Error("message text is left")
	}
}

func TestPurgeDeletesTheServerID(t *testing.T) {
	r := newRig(t)
	p := r.paths()
	r.check(r.install())
	r.write(filepath.Join(p.data, "server-id"), "made up")
	r.check(r.purge("delete\n"))
	if r.exists(p.data) {
		t.Error("the data folder is left")
	}
}

func TestPurgeDeletesTheKeysToOtherServers(t *testing.T) {
	r := newRig(t)
	p := r.paths()
	r.check(r.install())
	r.write(filepath.Join(p.data, "servers", "abcdef", "key"), "made up")
	r.check(r.purge("delete\n"))
	if r.exists(p.data) {
		t.Error("the data folder is left")
	}
}

func TestPurgeDeletesTheRecordOfTheRemoteAccess(t *testing.T) {
	r := newRig(t)
	p := r.paths()
	r.check(r.install())
	r.write(filepath.Join(p.data, remote.RecordFile), "made up")
	r.write(filepath.Join(p.data, remote.TemporaryPrefix+"123"), "cut off")
	r.check(r.purge("delete\n"))
	if r.exists(p.data) {
		t.Error("the data folder is left")
	}
}

// What the user set up outside still leads here, and only they can remove it.
func TestUninstallSaysThatTheProxyStays(t *testing.T) {
	const said = "proxy or tunnel is not changed"
	for _, has := range []bool{false, true} {
		r := newRig(t)
		r.check(r.install())
		if has {
			r.write(filepath.Join(r.paths().data, remote.RecordFile), "made up")
		}
		r.check(r.uninstall(Removal{}))
		if got := r.out.String(); strings.Contains(got, said) != has {
			t.Errorf("record %v: %s", has, got)
		}
	}
}

// The settings of SessionBay Tasks are the only record of where a board is, so a purge names it before and after.
func TestPurgeSaysWhereTheBoardsAre(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	settings := filepath.Join(r.paths().configDir, "tasks", "shop.json")
	r.write(settings, `{"root": "/srv/shop", "backend": "sqlite", "sqlite": {"path": "/elsewhere/shop.db"}, "publish": {"remote": "https://me:pw@git.example/shop.git"}}`)
	r.check(r.purge("delete\n"))
	before, after, _ := strings.Cut(r.out.String(), `Type "delete"`)
	for _, said := range []string{before, after} {
		if !strings.Contains(said, "shop: the database /elsewhere/shop.db") || !strings.Contains(said, "published to https://git.example/shop.git") || strings.Contains(said, "pw@") {
			t.Errorf("%s", r.out)
		}
	}
	if r.exists(settings) {
		t.Error("the settings are left")
	}
}
