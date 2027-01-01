package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
)

// The keys that the user gave to commands, for each kind of keyboard, and only what differs from the
// defaults. Which commands there are, and which keys they have by themselves, is known to the web app alone.

const (
	shortcutsPrefix = "keys."
	// Far more than there are commands and than anybody has keys for one.
	maxShortcuts       = 100
	maxKeysOfAShortcut = 8
)

var (
	keyboards       = []string{"mac", "other"}
	shortcutCommand = regexp.MustCompile(`\A[a-z][a-z0-9 ]{0,39}\z`)
	// The place where it counts, the modifiers in this order, and the key by its place on the keyboard.
	shortcutKey = regexp.MustCompile(`\A(?:(?:app|page|terminal):)?(?:Mod\+)?(?:Ctrl\+)?(?:Alt\+)?(?:Shift\+)?` +
		`(?:Key[A-Z]|Digit[0-9]|F(?:[1-9]|1[0-2])|Arrow(?:Left|Right|Up|Down)|Bracket(?:Left|Right)|` +
		`Enter|Space|Tab|Backspace|Delete|Insert|Home|End|PageUp|PageDown|` +
		`Slash|Backslash|IntlBackslash|Comma|Period|Semicolon|Quote|Backquote|Minus|Equal)\z`)
)

// preferenceTable has what the user chose and the server keeps: the kinds of alert and the keys of commands.
func (s *Server) preferenceTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/notifications/kinds":   s.listAlertKinds,
		"PATCH /api/notifications/kinds": s.setAlertKind,
		"GET /api/shortcuts":             s.listShortcuts,
		"PATCH /api/shortcuts":           s.changeShortcuts,
	}
}

// shortcuts are the keys of each command that has other ones than by default.
type shortcuts map[string][]string

// readShortcuts takes what is kept. What cannot be read counts as nothing, and the defaults hold.
func readShortcuts(kept string) shortcuts {
	var out shortcuts
	if json.Unmarshal([]byte(kept), &out) != nil || out == nil {
		return shortcuts{}
	}
	return out
}

func (s *Server) listShortcuts(w http.ResponseWriter, r *http.Request) {
	kept, err := s.cfg.Store.Preferences(shortcutsPrefix)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := map[string]shortcuts{}
	for _, keyboard := range keyboards {
		out[keyboard] = readShortcuts(kept[shortcutsPrefix+keyboard])
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// changeShortcuts takes the keys of some commands, null for the defaults, or gives all of a keyboard
// their defaults back.
func (s *Server) changeShortcuts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keyboard string    `json:"keyboard"`
		Changes  shortcuts `json:"changes"`
		Reset    bool      `json:"reset"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if problem := problemOfShortcuts(in.Keyboard, in.Changes, in.Reset); problem != "" {
		writeError(w, r, invalidRequest(problem))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if _, err := s.cfg.Store.ChangePreference(shortcutsPrefix+in.Keyboard, func(kept string) (string, error) {
		next := shortcuts{}
		if !in.Reset {
			next = readShortcuts(kept)
		}
		for command, keys := range in.Changes {
			if keys == nil {
				delete(next, command)
			} else {
				next[command] = keys
			}
		}
		if len(next) > maxShortcuts {
			return "", invalidRequest("too many commands have keys of their own")
		}
		text, err := json.Marshal(next)
		return string(text), err
	}); err != nil {
		writeError(w, r, err)
		return
	}
	s.listShortcuts(w, r)
}

// problemOfShortcuts says what is wrong with a change, "" for nothing.
func problemOfShortcuts(keyboard string, changes shortcuts, reset bool) string {
	if !slices.Contains(keyboards, keyboard) {
		return "keyboard must be mac or other"
	}
	if reset == (len(changes) > 0) {
		return "say either which commands change, or reset"
	}
	for command, keys := range changes {
		if !shortcutCommand.MatchString(command) {
			return "that is not the name of a command"
		}
		if len(keys) > maxKeysOfAShortcut {
			return "a command can have at most 8 keys"
		}
		for i, key := range keys {
			if !shortcutKey.MatchString(key) {
				return "that is not a key"
			}
			if slices.Contains(keys[:i], key) {
				return "a command has the same key twice"
			}
		}
	}
	return ""
}
