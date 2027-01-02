package tracker

import "context"

// Storage is a Source that looks after where its boards are kept, beside SettingsKeeper.
type Storage interface {
	// Stores tells of each board of the folder where it is, its copies, its publication and the jobs
	// that are possible now.
	Stores(ctx context.Context, folder string) (Stores, error)
	// LookStore tells what a job would do, and changes nothing.
	LookStore(ctx context.Context, j Job) (StoreLook, error)
	// ApplyStore does what the look with this code told. If something has changed since, it does
	// nothing and gives a new look.
	ApplyStore(ctx context.Context, j Job, code string) (StoreLook, error)
}

// Stores are the boards of a folder.
type Stores struct {
	Boards []Store `json:"boards"`
}

// Store is where one board is kept.
type Store struct {
	Board     string     `json:"board"`
	Where     string     `json:"where"`
	Copies    []string   `json:"copies,omitempty"`
	Published string     `json:"published,omitempty"` // where it is sent to, without a login
	Jobs      []StoreJob `json:"jobs,omitempty"`
	Problem   string     `json:"problem,omitempty"`
}

// StoreJob is a job that is possible now, with what it is given.
type StoreJob struct {
	Do     string  `json:"do"`
	Fields []Field `json:"fields,omitempty"`
}

// Job is one of a Storage, such as "backup".
type Job struct {
	Do     string              `json:"do"`
	Board  string              `json:"board"`
	Fields map[string][]string `json:"fields,omitempty"`
}

// StoreLook is what a job would do, or did.
type StoreLook struct {
	Code     string   `json:"code,omitempty"` // what ApplyStore needs, "" while a problem is in the way
	Done     bool     `json:"done"`
	Changes  []string `json:"changes"`
	Notes    []string `json:"notes"`
	Problems []string `json:"problems"`
	Ask      []Field  `json:"ask,omitempty"`
}
