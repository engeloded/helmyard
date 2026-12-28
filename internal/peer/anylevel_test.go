package peer

import "testing"

func TestForAnyLevel(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/ws": true, "/api/sessions/derived": true, "/api/update": true, "/api/update/check": true,
		"/api/sessions": false, "/api/update/": false, "/api/updates": false, "/api/history": false, "": false,
	} {
		if ForAnyLevel(path) != want {
			t.Errorf("%q: %v", path, !want)
		}
	}
}
