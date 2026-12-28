package api

import (
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/engeloded/helmyard/internal/peer"
)

// maxDeviceName bounds what a browser is called, in characters.
const maxDeviceName = 60

// Device is a browser that is logged in. Nothing of its secret is in here.
type Device struct {
	ID string `json:"id"`
	// Name is what the browser said of itself, or what the user called it; "" for one from before
	// there were names. It is anybody's text.
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	// LastUsedAt is written down once an hour at most.
	LastUsedAt time.Time `json:"last_used_at"`
	// Active says that it holds a connection now, and Current that it is the one that asks.
	Active  bool `json:"active"`
	Current bool `json:"current"`
}

// maxMarks is how many accents one letter can carry. More would run into the lines around it.
const maxMarks = 2

// blankLetters count as letters and show nothing.
const blankLetters = "\u115f\u1160\u3164\uffa0"

// deviceName makes one line of what a browser says of itself, "" when nothing of it could be read. The
// blanks in it are single ones, so that it does not look like the columns of a table. A login does not fail
// for its name.
func deviceName(said string) string {
	marks, readable := 0, false
	kept := strings.Map(func(r rune) rune {
		if strings.ContainsRune(blankLetters, r) {
			return -1
		}
		if unicode.Is(unicode.M, r) {
			if marks++; marks > maxMarks {
				return -1
			}
			return r
		}
		marks = 0
		readable = readable || unicode.IsLetter(r) || unicode.IsNumber(r)
		return r
	}, said)
	if !readable {
		return ""
	}
	return peer.Plain(strings.Join(strings.Fields(kept), " "), maxDeviceName)
}

func (s *Server) listLogins(w http.ResponseWriter, r *http.Request) {
	logins, err := s.cfg.Store.Logins()
	if err != nil {
		writeError(w, r, err)
		return
	}
	active, asks := s.gate.active(), loginOf(r)
	items := make([]Device, 0, len(logins))
	for _, one := range logins {
		items = append(items, Device{ID: one.ID, Name: one.Name, CreatedAt: one.CreatedAt, LastUsedAt: one.LastUsedAt,
			Active: active[one.ID], Current: one.ID == asks})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) renameLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !readBody(w, r, &body) {
		return
	}
	said := strings.TrimSpace(body.Name)
	name := deviceName(said)
	if name == "" || utf8.RuneCountInString(said) > maxDeviceName {
		writeError(w, r, invalidRequest("a device needs a name of up to 60 characters, with a letter or a digit"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.cfg.Store.RenameLogin(r.PathValue("id"), name); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// endLogin ends one login, with its alerts and all that it holds open. For the browser that asks this is
// a logout.
func (s *Server) endLogin(w http.ResponseWriter, r *http.Request) {
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	id := r.PathValue("id")
	if err := s.cfg.Store.DeleteLogin(id); err != nil {
		writeError(w, r, err)
		return
	}
	s.gate.closeLogins(id)
	if id == loginOf(r) {
		s.setCookie(w, r, "", -1)
	}
	w.WriteHeader(http.StatusNoContent)
}
