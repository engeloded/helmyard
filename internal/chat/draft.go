package chat

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// Draft is the message an agent writes now, as far as it has come. The transcript gets it only
// when it is complete, so it is no entry and has no place in the file.
type Draft struct {
	ID   string    `json:"id"`
	Text string    `json:"text"`
	At   time.Time `json:"at"` // when it began
}

// Batch is a piece of a message that an agent reports while it writes.
type Batch struct {
	Session      string // the session that reports it
	Conversation string
	Message      string
	Index        int // from 0, without a gap
	Final        bool
	Text         string
}

// ErrBadBatch refuses what is no piece of a message.
var ErrBadBatch = errors.New("chat: not a piece of a message")

// batchReaders has a reader for each format whose agent reports what it writes.
var batchReaders = map[runtime.TranscriptFormat]func([]byte) (Batch, error){
	runtime.TranscriptFormatClaude: claudeBatch,
}

// ReadBatch reads what the agent of a format reports.
func ReadBatch(format runtime.TranscriptFormat, body []byte) (Batch, error) {
	read := batchReaders[format]
	if read == nil {
		return Batch{}, fmt.Errorf("%w: no reader for the format %q", ErrBadBatch, format)
	}
	b, err := read(body)
	if err == nil && (b.Conversation == "" || b.Message == "" || b.Index < 0) {
		err = ErrBadBatch
	}
	return b, err
}

// claudeBatch reads the input of Claude Code's MessageDisplay hook.
func claudeBatch(body []byte) (Batch, error) {
	var in struct {
		Event   string `json:"hook_event_name"`
		Session string `json:"session_id"`
		Message string `json:"message_id"`
		Index   int    `json:"index"`
		Final   bool   `json:"final"`
		Delta   string `json:"delta"`
		Agent   string `json:"agent_id"` // only of a subagent
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Event != "MessageDisplay" || in.Agent != "" {
		return Batch{}, ErrBadBatch // the error would quote the message
	}
	return Batch{Conversation: in.Session, Message: in.Message, Index: in.Index, Final: in.Final, Text: in.Delta}, nil
}

const (
	// A message that is complete is in the transcript by then.
	finalDraftAge = 5 * time.Second
	// An agent that is silent for so long has stopped without a word.
	draftAge  = 2 * time.Minute
	maxDrafts = 64
)

type writing struct {
	Draft
	conversation string
	next         int // the index of the batch that comes next
	last         time.Time
	final        bool
	skipped      bool // a batch is missing, so nobody knows how it goes on
}

func (w writing) over(now time.Time) bool {
	return now.Sub(w.last) > draftAge || w.final && now.Sub(w.last) > finalDraftAge
}

// DraftPath is where the agent of a session reports what it writes.
func DraftPath(session string) string { return "/api/sessions/" + session + "/chat/draft" }

// DraftHeader carries the secret of a session with each report.
const DraftHeader = "X-SessionBay-Draft"

// DraftKey makes the secret with which the agent of a session proves that a report is its own. That
// a request comes from this computer proves nothing: a tunnel's do too.
type DraftKey []byte

// Secret is the one of a session. It is good for its reports only.
func (k DraftKey) Secret(session string) string { return k.sign(session) }

// SettingsSecret is another one, for what the agent of a session runs with. Unlike the first it is in
// no command line, where everybody on the computer could read it.
func (k DraftKey) SettingsSecret(session string) string { return k.sign("settings of " + session) }

func (k DraftKey) sign(text string) string {
	mac := hmac.New(sha256.New, k)
	mac.Write([]byte(text))
	return hex.EncodeToString(mac.Sum(nil))
}

// Proves reports whether a secret is that of the session. Without a key none is.
func (k DraftKey) Proves(session, secret string) bool {
	return len(k) > 0 && hmac.Equal([]byte(k.Secret(session)), []byte(secret))
}

// ProvesSettings is Proves for the SettingsSecret.
func (k DraftKey) ProvesSettings(session, secret string) bool {
	return len(k) > 0 && hmac.Equal([]byte(k.SettingsSecret(session)), []byte(secret))
}

// Drafts holds the message that each agent writes now, in memory only.
type Drafts struct {
	mu   sync.Mutex
	held map[string]writing // by session

	reading sync.Mutex
	logs    map[string]followed // by session, how far the live log of each was read
}

// Add takes the next batch of a message. One that lacks a batch stays as it was before.
func (d *Drafts) Add(b Batch, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	held := make(map[string]writing, len(d.held)+1)
	oldest := ""
	for id, w := range d.held {
		if id == b.Session || w.over(now) {
			continue
		}
		held[id] = w
		if oldest == "" || w.last.Before(held[oldest].last) {
			oldest = id
		}
	}
	if len(held) >= maxDrafts {
		delete(held, oldest)
	}
	w := d.held[b.Session]
	if w.ID != b.Message || w.conversation != b.Conversation {
		w = writing{conversation: b.Conversation, Draft: Draft{ID: b.Message, At: now}}
	}
	w.skipped = w.skipped || b.Index != w.next
	if !w.skipped {
		w.Text, _ = head(w.Text+b.Text, maxMessage)
	}
	w.next, w.last, w.final = b.Index+1, now, b.Final
	held[b.Session] = w
	d.held = held
}

// Of is what the agent of a session writes now in a conversation, nil when it writes nothing.
func (d *Drafts) Of(session, conversation string, now time.Time) *Draft {
	d.mu.Lock()
	defer d.mu.Unlock()
	w, ok := d.held[session]
	if ok && w.over(now) {
		delete(d.held, session)
		return nil
	}
	draft := w.Draft
	draft.Text = strings.TrimSpace(draft.Text) // as an entry has it
	if !ok || w.conversation != conversation || draft.Text == "" {
		return nil
	}
	return &draft
}
