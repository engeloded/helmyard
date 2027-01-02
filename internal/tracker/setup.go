package tracker

import "context"

// Setup is what a mode of projects.*.tasks declares, for the pages that set a project up. It is
// there before any Source is.
type Setup struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	About  string       `json:"about"`
	Fields []SetupField `json:"fields"`
	Engine bool         `json:"engine,omitempty"` // it needs the engine of SessionBay Tasks
	Check  bool         `json:"check,omitempty"`  // a draft can be checked: there is a Checker
}

// SetupField is one setting. Its kind and description are those of the configuration.
type SetupField struct {
	Key      string `json:"key"`  // of projects.*.tasks
	Part     string `json:"part"` // login, boards, rights or more
	Required bool   `json:"required,omitempty"`
	Make     *Howto `json:"make,omitempty"` // for a secret
}

// Howto is how a secret is made: the command that puts it into a file, and the page where it comes
// from.
type Howto struct {
	Command string `json:"command,omitempty"`
	URL     string `json:"url,omitempty"`
}

// Checker tries a draft of a project's settings. It only reads, sends a login only where
// Destination says, and never one that was refused unless Draft.Again.
type Checker interface {
	// Destination names the host that a check of the draft sends the login to, "" where it sends
	// none. Nothing is sent by this, and no secret is read: the daemon asks the user first where
	// this is a new one.
	Destination(d Draft) (string, error)
	Check(ctx context.Context, d Draft) (Checked, error)
}

// Draft are settings that are not saved. Secret reads the login that they refer to.
type Draft struct {
	Values map[string][]string
	Secret func(context.Context) (string, error)
	Again  bool // send a login that was refused before once more
	Text   string
}

// Checked is what a check found.
type Checked struct {
	OK      bool              `json:"ok"`
	Reason  Reason            `json:"reason,omitempty"`
	Message string            `json:"message,omitempty"`
	Fields  map[string]string `json:"fields,omitempty"` // by setting
	// Suggest is a setting that one click accepts.
	Suggest   *Suggestion `json:"suggest,omitempty"`
	Who       string      `json:"who,omitempty"`
	Boards    []BoardName `json:"boards,omitempty"`
	Truncated bool        `json:"truncated,omitempty"` // there are more boards
	Rights    []Rights    `json:"rights,omitempty"`
	Notes     []string    `json:"notes,omitempty"` // what cannot be known without writing
	Kept      bool        `json:"kept,omitempty"`  // nothing was sent, as it was refused before
}

// Suggestion is a value for a setting.
type Suggestion struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Label string `json:"label"`
}

// BoardName is a board that a login sees.
type BoardName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Rights are what a login may do on a board. Can has read, create, edit, move, comment, assign and
// link. A key that is missing is not known: false is only for what is known not to be allowed.
type Rights struct {
	Board   string          `json:"board"`
	Can     map[string]bool `json:"can"`
	Problem string          `json:"problem,omitempty"`
}
