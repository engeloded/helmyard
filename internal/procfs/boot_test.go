package procfs

import (
	"testing"
	"time"
)

func TestCurrentBoot(t *testing.T) {
	first, err := CurrentBoot()
	if err != nil || first.ID == "" || first.StartedAt.After(time.Now()) {
		t.Fatalf("%+v %v", first, err)
	}
	if again, err := CurrentBoot(); err != nil || again.ID != first.ID {
		t.Errorf("%+v, then %+v %v", first, again, err)
	}
}

func TestSameBoot(t *testing.T) {
	for _, one := range []struct {
		a, b string
		want bool
	}{
		{"abc/1", "abc/1", true}, {"abc", "abc/1", true}, {"abc/1", "abc", true}, {"abc", "abc", true},
		{"abc/1", "abc/2", false}, {"abc", "def/1", false}, {"abc/1", "def", false}, {"", "abc", false},
	} {
		if got := SameBoot(one.a, one.b); got != one.want {
			t.Errorf("SameBoot(%q, %q) = %v", one.a, one.b, got)
		}
	}
}
