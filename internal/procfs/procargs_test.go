package procfs

import (
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
	"time"
)

// procargsOf lays a process's strings out as the kernel of macOS does for kern.procargs2.
func procargsOf(argc int, parts ...string) []byte {
	raw := binary.LittleEndian.AppendUint32(nil, uint32(argc))
	return append(raw, strings.Join(parts, "\x00")+"\x00"...)
}

func TestParseProcargs(t *testing.T) {
	const apple = "ptr_munge=\x00main_stack=\x00\x00"
	for name, tc := range map[string]struct {
		raw        []byte
		want       procargs
		unreadable bool
	}{
		"all of it": {
			raw:  procargsOf(3, "/bin/x y\x00\x00\x00", "x", "", "A=no", "A=1", "B=2", "", apple),
			want: procargs{Exec: "/bin/x y", Argv: []string{"x", "", "A=no"}, Env: []string{"A=1", "B=2", "ptr_munge=", "main_stack="}},
		},
		// So a protected program looks: its variables are left out, and what follows them.
		"without its variables": {raw: procargsOf(2, "/bin/sleep\x00", "sleep", "60"), want: procargs{Exec: "/bin/sleep", Argv: []string{"sleep", "60"}}},
		"no arguments":          {raw: procargsOf(0, "/bin/x"), want: procargs{Exec: "/bin/x"}},
		"cut off":               {raw: procargsOf(9, "/bin/x", "x"), unreadable: true},
		"empty":                 {unreadable: true},
	} {
		got, err := parseProcargs(tc.raw)
		if (err != nil) != tc.unreadable || err == nil && !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestProtectedProcessesInheritTheMark(t *testing.T) {
	at := func(pid, parent, session int, marked, hidden bool) member {
		return member{Stat: Stat{Process: Process{PID: pid, Start: 1}, Parent: parent}, session: session, marked: marked, hidden: hidden}
	}
	ended := at(9, 10, 10, false, true)
	ended.Ended = true
	all := []member{
		at(2, 1, 2, false, true),     // the terminal the user has open
		at(12, 11, 10, false, true),  // below 11, listed before it
		at(10, 1, 10, true, false),   // the agent
		at(11, 10, 11, false, true),  // its shell
		at(13, 1, 10, false, true),   // left the tree, but not the agent's session
		at(14, 10, 10, false, false), // started without the mark, as can be seen
		at(15, 2, 2, true, false),    // this very process
		at(16, 15, 2, false, true),   // and its child
		at(17, 1, 2, false, true),    // shares only a session with marked ones
		at(18, 1, 0, false, true),
		ended,
	}
	var got []int
	for _, p := range withMark(all, 15) {
		got = append(got, p.PID)
	}
	if want := []int{12, 10, 11, 13, 16}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

func TestALogoutIsLikeAReboot(t *testing.T) {
	kernel := Boot{ID: "abc", StartedAt: time.Unix(1000, 0)}
	if got := loginBoot(kernel, nil); got != kernel {
		t.Errorf("without a login: %+v", got)
	}
	first := loginBoot(kernel, []Process{{PID: 9, Start: 2_000_000_000}})
	second := loginBoot(kernel, []Process{{PID: 12, Start: 3_000_000_000}, {PID: 9, Start: 2_000_000_000}})
	if first.ID != "abc/2000000000" || !second.StartedAt.Equal(time.Unix(3000, 0)) {
		t.Errorf("%+v, %+v", first, second)
	}
	if SameBoot(first.ID, second.ID) || !SameBoot(first.ID, kernel.ID) {
		t.Error("only two known logins are two boots")
	}
}
