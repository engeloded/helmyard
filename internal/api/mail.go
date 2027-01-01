package api

import (
	"context"
	"net/http"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/store"
)

// Mail is what the API needs of mail.Room.
type Mail interface {
	Send(ctx context.Context, q mail.Request) (store.Mail, error)
	Cancel(ctx context.Context, id, by string) (store.Mail, error)
}

// Message is a message between sessions as the API gives it.
type Message struct {
	ID string `json:"id"`
	// Kind is "message", or "notice" for what SessionBay tells a sender.
	Kind store.MailKind `json:"kind"`
	To   string         `json:"to"`
	// From is the sending session, absent for a program outside any.
	From     string          `json:"from,omitempty"`
	FromName string          `json:"from_name,omitempty"`
	State    store.MailState `json:"state"`
	// Reason is why it waits or was refused, for programs. Says has it, and the state, in words.
	Reason    string    `json:"reason,omitempty"`
	Says      string    `json:"says"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Text is there only when one message is asked for, and until it has ended.
	Text string `json:"text,omitempty"`
}

func toMessage(m store.Mail) Message {
	return Message{ID: m.ID, Kind: m.Kind, To: m.Recipient, From: m.Sender, FromName: m.SenderName, State: m.State, Reason: m.Reason,
		Says: mail.Outcome(m), CreatedAt: m.CreatedAt, ExpiresAt: m.ExpiresAt, UpdatedAt: m.UpdatedAt}
}

const maxMailListed = 200

// mailTable is the routes of messages between sessions. Sending is closed to browsers: a person
// writes in Chat, and that is the user's own word.
func (s *Server) mailTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"POST /api/messages":             tokenOnly(s.sendMail),
		"GET /api/messages":              s.listMail,
		"GET /api/messages/{message}":    s.getMail,
		"DELETE /api/messages/{message}": s.cancelMail,
	}
}

func (s *Server) sendMail(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   string `json:"id"`
		To   string `json:"to"`
		From string `json:"from"`
		Text string `json:"text"`
		// ExpiresIn is how many seconds it may wait; 0 is a day.
		ExpiresIn int64 `json:"expires_in"`
		// Quiet says that the sender asks for the result itself and is not told.
		Quiet bool `json:"quiet"`
	}
	if !readBody(w, r, &in) {
		return
	}
	in.Text = harness.PlainText(in.Text)
	problem := textProblem(in.Text)
	switch {
	case in.To == "":
		problem = "to names no session"
	case in.ExpiresIn < 0 || in.ExpiresIn > int64(mail.MaxLife/time.Second):
		problem = "expires_in is more than 7 days or less than 0"
	}
	if problem != "" {
		writeError(w, r, invalidRequest(problem))
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	m, err := s.cfg.Mail.Send(ctx, mail.Request{ID: in.ID, To: in.To, From: in.From, Text: in.Text, Life: time.Duration(in.ExpiresIn) * time.Second, Tell: !in.Quiet})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"message": toMessage(m)})
}

// listMail lists the newest messages, oldest first. session keeps those to and from one.
func (s *Server) listMail(w http.ResponseWriter, r *http.Request) {
	rows, err := s.cfg.Store.RecentMail(r.URL.Query().Get("session"), maxMailListed)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]Message, 0, len(rows))
	for _, m := range rows {
		items = append(items, toMessage(m))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) getMail(w http.ResponseWriter, r *http.Request) {
	m, err := s.cfg.Store.Mail(r.PathValue("message"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := toMessage(m)
	out.Text = m.Body
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"message": out})
}

// cancelMail takes back a message that still waits. by is the session that asks.
func (s *Server) cancelMail(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	m, err := s.cfg.Mail.Cancel(ctx, r.PathValue("message"), r.URL.Query().Get("by"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": toMessage(m)})
}

// waitingMail is what waits for each session.
func (s *Server) waitingMail() (map[string][]Message, error) {
	open, err := s.cfg.Store.OpenMail()
	if err != nil {
		return nil, err
	}
	out := map[string][]Message{}
	for _, m := range open {
		out[m.Recipient] = append(out[m.Recipient], toMessage(m))
	}
	return out, nil
}
