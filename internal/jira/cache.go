package jira

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxCacheFile is far more than the tickets that are kept need.
const maxCacheFile = 32 << 20

// Data is what is known of the tickets. It is replaced whole and never changed, so that
// those who were given it can read it without a lock.
type Data struct {
	FetchedAt time.Time        `json:"fetched_at"`
	Mine      []string         `json:"mine"` // in Jira's order
	Issues    map[string]Issue `json:"issues"`
	// Missing are the keys that were asked for and not answered.
	Missing   map[string]bool `json:"missing"`
	Truncated bool            `json:"truncated"`
}

// Problem is why the data is not newer.
type Problem struct {
	Reason  Reason     `json:"reason"`
	Message string     `json:"message"`
	Since   time.Time  `json:"since"` // the first failure in a row
	RetryAt *time.Time `json:"retry_at,omitempty"`
	// MustWait says that Jira is not asked before RetryAt, also not by the user.
	MustWait bool `json:"must_wait,omitempty"`
}

// State is what is known, how old it is and what is being done about it.
type State struct {
	Data
	Problem    *Problem
	Refreshing bool
	// ChangedAt moves whenever anything above may have.
	ChangedAt time.Time
}

// EpicOf is the key of the ticket's epic, "" when none is known. An epic is its own.
func (s State) EpicOf(key string) string {
	issue, ok := s.Issues[key]
	if !ok {
		return ""
	}
	if issue.IsEpic() {
		return key
	}
	if issue.Level == levelSubtask {
		if issue, ok = s.Issues[issue.Parent]; !ok {
			return ""
		}
		if issue.IsEpic() {
			return issue.Key
		}
	}
	if issue.Level != 0 {
		return ""
	}
	if epic, ok := s.Issues[issue.Parent]; ok && epic.IsEpic() {
		return epic.Key
	}
	return ""
}

// Options is what a Cache needs.
type Options struct {
	Site, CloudID, Email, JQL string
	// Token reads the secret; it may take a while, since a command can ask the user.
	Token func(context.Context) (string, error)
	// Only are the projects of Jira that tickets are kept of, nil for all.
	Only []string
	// Keys are those of sessions, the newest first.
	Keys func() ([]string, error)
	// File is where the data is kept between runs.
	File string

	// The rest is set by tests only.
	Transport http.RoundTripper
	Timeout   time.Duration
	Now       func() time.Time
	Jitter    func() float64 // from 0 up to 1
}

// Cache keeps the tickets and says when to ask Jira again. Its methods can be called while
// Run or Step works, and none of them but those two waits for Jira.
type Cache struct {
	client *Client
	login  func(token string) Login
	scrub  func(string) string // takes the email out of a text of Jira's
	token  func(context.Context) (string, error)
	keys   func() ([]string, error)
	jql    string
	only   []string
	file   string
	hash   string
	now    func() time.Time
	jitter func() float64
	wake   chan struct{}

	asking chan struct{} // holds one while somebody asks Jira
	held   Login         // for who has taken asking
	// refusals are the logins that are not sent again. See Share.
	refusals *Refusals

	// Only the goroutine that steps uses these.
	badQuery *Error
	failures int
	logged   Reason
	asked    map[string]bool // the keys of the last attempt

	mu      sync.Mutex
	state   State
	forced  bool // the user asked
	opened  bool // the page was opened
	written bool // something was changed through With
	waits   bool // Jira said to wait, or limits requests: the button waits too
	next    time.Time
	last    time.Time // the last attempt
	button  time.Time
	keyDue  time.Time
	running bool
}

// NewCache returns the cache, filled from the file of an earlier run.
func NewCache(o Options) *Cache {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Jitter == nil {
		o.Jitter = rand.Float64
	}
	email := o.Email
	anyCase := regexp.MustCompile("(?i)" + regexp.QuoteMeta(email))
	c := &Cache{
		client: NewClient(o.Site, o.CloudID, o.Transport, o.Timeout),
		login:  func(token string) Login { return NewLogin(email, token) },
		scrub: func(text string) string {
			if email == "" {
				return text
			}
			return anyCase.ReplaceAllLiteralString(text, "(email)")
		},
		token: o.Token, keys: o.Keys, jql: o.JQL, only: o.Only, file: o.File, now: o.Now, jitter: o.Jitter,
		hash: sourceHash(o.Site, o.CloudID, o.Email, o.JQL+" only "+strings.Join(o.Only, ",")), wake: make(chan struct{}, 1), asking: make(chan struct{}, 1),
		refusals: NewRefusals(),
	}
	c.client.recent.now = o.Now
	c.state.Data = load(c.file, c.hash)
	if !c.state.FetchedAt.IsZero() {
		c.state.ChangedAt = o.Now().UTC()
	}
	return c
}

// keeps reports that the ticket is of a project that tickets are kept of.
func (c *Cache) keeps(key string) bool {
	return c.only == nil || slices.ContainsFunc(c.only, func(project string) bool { return strings.HasPrefix(key, project+"-") })
}

// State is what is known now.
func (c *Cache) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	state := c.state
	blocked := c.state.Problem != nil && c.state.Problem.Reason != ReasonBadQuery
	state.Refreshing = c.running || c.forced || c.written && !blocked
	return state
}

// Outdate has the tickets read again after a change, as soon as Jira may be asked. Unlike Retry it
// never sends a login again that was refused.
func (c *Cache) Outdate() {
	c.mu.Lock()
	c.written = true
	c.mu.Unlock()
	c.poke()
}

// Open says that the user looks at the tickets: old data is then asked for again.
func (c *Cache) Open() {
	c.mu.Lock()
	c.opened = true
	c.mu.Unlock()
	c.poke()
}

// Retry asks for a refresh now, unless one was asked for a moment ago or Jira said to wait.
func (c *Cache) Retry() {
	c.mu.Lock()
	now := c.now()
	ok := (c.button.IsZero() || now.Sub(c.button) >= buttonEvery) && !(c.waits && now.Before(c.next))
	if ok {
		c.button, c.forced = now, true
	}
	c.mu.Unlock()
	if ok {
		c.poke()
	}
}

type cacheFile struct {
	Hash string `json:"hash"`
	Data
}

// sourceHash tells one site, login and query from another without holding them.
func sourceHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// load reads the file of an earlier run. One that cannot be read, or is of another source,
// is as none.
func load(path, hash string) Data {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Data{}
	}
	var file cacheFile
	if err == nil {
		defer f.Close()
		var raw []byte
		if raw, err = io.ReadAll(io.LimitReader(f, maxCacheFile)); err == nil {
			err = json.Unmarshal(raw, &file)
		}
	}
	if err != nil {
		// The cause could quote the file.
		log.Print("jira: the cache of the tickets cannot be read and is ignored")
		return Data{}
	}
	if file.Hash != hash {
		return Data{}
	}
	return file.Data
}

// tempPrefix starts the name of the file that a new one is written to.
const tempPrefix = ".jira-cache-"

// RemoveLeftovers deletes what a save that was cut short left in the folder.
func RemoveLeftovers(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), tempPrefix) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// save writes the file anew, readable by the user alone.
func save(path, hash string, data Data) error {
	raw, err := json.Marshal(cacheFile{hash, data})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), tempPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // it is gone once renamed
	_, err = f.Write(raw)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
