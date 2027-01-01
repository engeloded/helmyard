// Package peer is the link between two SessionBays: the one that the user opens, the hub, and one that
// it reaches. The hub opens a two-way stream of bytes to a bridge on the other machine. The bridge
// says who it is, and from then on carries the hub's requests to its own daemon, and nothing else.
//
// How the stream is opened is the business of a transport, such as SSH. All that is here is the same
// for each.
package peer

import (
	"net/http"
	"slices"
)

// APILevel is raised when a route below, or what it takes or gives, changes so that a SessionBay of
// the level before could not go along. The hub only reads from a server of another level.
//
// Optional routes such as seen, restart and git/pull do not raise it: an older SessionBay goes
// along without them, while a raise would cut every mixed pair down to the live list.
const APILevel = 1

// forwarded are the routes that the hub passes on for its pages.
var forwarded = []string{
	// One session.
	"GET /api/sessions/{id}",
	"PATCH /api/sessions/{id}",
	"DELETE /api/sessions/{id}",
	"POST /api/sessions/{id}/resume",
	"POST /api/sessions/{id}/restart",
	"POST /api/sessions/{id}/seen",
	"POST /api/sessions/{id}/unread",
	"POST /api/sessions/{id}/kill",
	"GET /api/sessions/{id}/about",
	"GET /api/sessions/{id}/git",
	"GET /api/sessions/{id}/git/diff",
	"GET /api/sessions/{id}/git/pull",
	"PUT /api/sessions/{id}/git/pull",
	"DELETE /api/sessions/{id}/git/pull",
	"GET /api/sessions/{id}/terminal",
	"GET /api/sessions/{id}/terminal/check",
	"GET /api/sessions/{id}/terminal/text",
	"POST /api/sessions/{id}/terminal/photos",
	"GET /api/sessions/{id}/chat",
	"GET /api/sessions/{id}/chat/entry",
	"GET /api/sessions/{id}/chat/photo",
	"POST /api/sessions/{id}/chat/messages",
	"GET /api/sessions/{id}/chat/messages/{message}",
	"DELETE /api/sessions/{id}/chat/messages/{message}",
	"POST /api/sessions/{id}/chat/edits",
	"POST /api/sessions/{id}/chat/answers",
	"POST /api/sessions/{id}/chat/keys",
	"POST /api/sessions/{id}/chat/queue",
	"POST /api/sessions/{id}/chat/stop",
	"GET /api/sessions/{id}/chat/ready",
	"GET /api/sessions/{id}/chat/screen",
	"GET /api/sessions/{id}/chat/results/{request}",
	"DELETE /api/sessions/{id}/chat/results/{request}",
	"GET /api/sessions/{id}/chat/commands",
	"GET /api/sessions/{id}/chat/models",
	"POST /api/sessions/{id}/chat/model",
	"GET /api/sessions/{id}/chat/context-limit",
	"GET /api/sessions/{id}/chat/modes",
	"POST /api/sessions/{id}/chat/mode",
	"GET /api/sessions/{id}/chat/agents",
	"GET /api/sessions/{id}/chat/running",
	"GET /api/sessions/{id}/chat/beside",
	"GET /api/sessions/{id}/chat/plan",
	"POST /api/sessions/{id}/chat/plan",
	"POST /api/sessions/{id}/chat/photos",
	"GET /api/sessions/{id}/chat/photos/{photo}",
	// Lists, and starting.
	"GET /api/sessions",
	"POST /api/sessions",
	"GET /api/home",
	"GET /api/folders",
	"GET /api/folders/choices",
	"GET /api/agents",
	"GET /api/agents/{name}/models",
	"GET /api/conversations",
	"POST /api/conversations/{id}/resume",
	"GET /api/recovery",
	"GET /api/progress",
	"GET /api/messages",
	"GET /api/messages/{message}",
	"DELETE /api/messages/{message}",
	"GET /api/healthz",
	"GET /api/sessions/derived",
	"GET /api/ws",
	"POST /api/update",
	"POST /api/update/check",
}

// live are the routes that only the hub uses, for itself.
var live = []string{
	"GET /api/notifications",
	"GET /api/notifications/ws",
	"DELETE " + LeavePath,
}

// Forwarded are the routes that the hub passes on, as patterns of http.ServeMux.
func Forwarded() []string { return slices.Clone(forwarded) }

// Routes are all that a hub may ask of a server. What is not among them is refused by the hub, by
// the bridge and by the daemon behind it.
func Routes() []string { return slices.Concat(forwarded, live) }

// IsLiveList reports whether path gives what runs now. That only ever gains fields, so a SessionBay of
// any level can read it.
func IsLiveList(path string) bool { return path == "/api/ws" || path == "/api/sessions/derived" }

// ForAnyLevel reports whether a SessionBay of any level can be asked for path: the live list, and the
// update that ends the difference. Those only ever gain fields.
func ForAnyLevel(path string) bool {
	return IsLiveList(path) || path == "/api/update" || path == "/api/update/check"
}

// Only serves these routes with next, and refuses every other.
func Only(routes []string, next http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.Handle(route, next)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		refuse(w, http.StatusForbidden, "not_forwarded", "this is not open to another SessionBay")
	})
	return mux
}
