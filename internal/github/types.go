// Package github reads the user's open pull requests with the program gh and keeps what it read.
// It cannot write, and it knows nothing of sessions. Nothing it logs or returns as an error holds
// what gh printed or the environment it ran in.
package github

import "time"

// Group says what the user can do about a pull request. A review request has none.
type Group string

// The groups, in the order the page lists them.
const (
	GroupFailed  Group = "failed"
	GroupReady   Group = "ready"
	GroupRunning Group = "running"
	GroupWaiting Group = "waiting"
)

// The roles of a pull request.
const (
	RoleMine   = "mine"
	RoleReview = "review"
)

// The reasons why a pull request waits, and the notes beside a group.
const (
	Queued     = "queued"
	Checking   = "checking"
	Draft      = "draft"
	Conflict   = "conflict"
	Changes    = "changes"
	Maintainer = "maintainer"
	Behind     = "behind"
	Review     = "review"
	Unstable   = "unstable"
	Blocked    = "blocked"

	// NoteMergeable says that a failed one can be merged anyway.
	NoteMergeable = "mergeable"
)

// maxFailures is how many failed checks are named.
const maxFailures = 5

// Check is one check that did not pass, with its page on GitHub or wherever it runs.
type Check struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Checks counts what became of the checks of the head commit, the newest run of each.
type Checks struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Running int `json:"running"`
	// Stopped never finished: cancelled, stale or of a word this version does not know.
	Stopped int `json:"stopped,omitempty"`
	// More says that there are more checks than were read, so that the numbers are "at least".
	More     bool    `json:"more,omitempty"`
	Failures []Check `json:"failures,omitempty"`
}

// Pull is one open pull request.
type Pull struct {
	ID        string   `json:"id"`
	Role      string   `json:"role"`
	Repo      string   `json:"repo"`
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	URL       string   `json:"url,omitempty"`
	Author    string   `json:"author,omitempty"`
	Branch    string   `json:"branch"`
	Base      string   `json:"base"`
	Draft     bool     `json:"draft"`
	AutoMerge bool     `json:"auto_merge"`
	Group     Group    `json:"group,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	Notes     []string `json:"notes,omitempty"`
	Checks    *Checks  `json:"checks,omitempty"`
	// Since is when it got to what it is, absent when that was before SessionBay looked.
	Since     *time.Time `json:"since,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Account is who the list is of, "" before the first read.
func (s State) Account() string { return s.data.Login }

// Preference is the name under which the ledger keeps whether the user turned this on.
const Preference = "github"
