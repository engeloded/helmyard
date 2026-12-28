package api

import (
	"cmp"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/gitview"
	"github.com/engeloded/helmyard/internal/hostload"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/overview"
	"github.com/engeloded/helmyard/internal/store"
)

const (
	// homeFresh is how long one answer of the home page stands, however many pages ask, while no
	// session changes and no alert comes.
	homeFresh = 3 * time.Second
	homeDays  = 14
	// maxStarts bounds what the days are counted of.
	maxStarts   = 5000
	maxRecent   = 6
	maxProjects = 8
	maxActivity = 40
)

// Home is what the home page shows beside the live sessions, all of it from the ledger.
type Home struct {
	// Recent are the sessions that ended last.
	Recent   []Past    `json:"recent"`
	Projects []Project `json:"projects"`
	// Activity is what happened lately, the newest first.
	Activity []Happening `json:"activity"`
	// Days counts the sessions that were started on each of the last days, today at the end.
	Days []Day `json:"days"`
	// Sessions counts all that the ledger has.
	Sessions int `json:"sessions"`
	// Host is absent where the machine does not tell its load.
	Host *hostload.Load `json:"host,omitempty"`
}

// Project is a folder to work in: one of the configuration, or one that sessions ran in.
type Project struct {
	Folder string `json:"folder"`
	Name   string `json:"name"`
	// Key is the ticket project that opens here.
	Key      string     `json:"key,omitempty"`
	Branch   string     `json:"branch,omitempty"`
	Sessions int        `json:"sessions"`
	Live     int        `json:"live"`
	LastUsed *time.Time `json:"last_used,omitempty"`
}

// Day is one day of the machine's calendar.
type Day struct {
	Day     string `json:"day"`
	Started int    `json:"started"`
}

// What can happen besides the outcomes of a run.
const (
	happenedStart  = "started"
	happenedResume = "resumed"
	// happenedAsk is a question or a dialog, and happenedTurn the end of a turn: both waited for the user.
	happenedAsk  = "asked"
	happenedTurn = "turn_ended"
	// happenedUndelivered is a message to the session that did not arrive.
	happenedUndelivered = "undelivered"
	// happenedPause is a usage limit that stopped the agent.
	happenedPause = "paused"
	// happenedDevice is a browser that logged in. It is about no session.
	happenedDevice = "new_device"
)

// Happening is one thing that happened to a session.
type Happening struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
	// SessionID is absent for a session that the app did not start.
	SessionID string        `json:"session_id,omitempty"`
	Name      string        `json:"name"`
	Harness   store.Harness `json:"harness,omitempty"`
	ExitCode  *int          `json:"exit_code,omitempty"`
	Message   string        `json:"message,omitempty"`
}

// homeCache holds the last answer. The lock is held while a new one is made, so that pages that ask
// together share it.
type homeCache struct {
	mu    sync.Mutex
	at    time.Time
	stamp string
	home  Home
}

func (s *Server) homePage(w http.ResponseWriter, r *http.Request) {
	home, err := s.home()
	if err != nil {
		writeError(w, r, err)
		return
	}
	// A copy: the page of the next one that asks is the same.
	home.Activity = slices.DeleteFunc(slices.Clone(home.Activity), func(h Happening) bool { return h.What == happenedDevice && isPeer(r) })
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, home)
}

func (s *Server) home() (Home, error) {
	s.homes.mu.Lock()
	defer s.homes.mu.Unlock()
	now := s.now()
	stamp, err := s.cfg.Store.Stamp()
	if err != nil {
		return Home{}, err
	}
	for _, last := range s.cfg.Bell.Recent(1) {
		stamp += " " + last.Timestamp.String()
	}
	if since := now.Sub(s.homes.at); stamp == s.homes.stamp && !s.homes.at.IsZero() && since >= 0 && since < homeFresh {
		return s.homes.home, nil
	}
	home, err := s.readHome(now)
	if err != nil {
		return Home{}, err
	}
	s.homes.at, s.homes.stamp, s.homes.home = now, stamp, home
	return home, nil
}

func (s *Server) readHome(now time.Time) (Home, error) {
	all, view, err := s.view()
	if err != nil {
		return Home{}, err
	}
	ended, err := s.cfg.Store.ListSessions(store.Filter{States: []store.State{store.StateDead}, LastChanged: true}, maxRecent, 0)
	if err != nil {
		return Home{}, err
	}
	out := Home{Sessions: len(all), Host: hostload.Read(s.cfg.Home)}
	if out.Recent, err = s.past(ended, view); err != nil {
		return Home{}, err
	}
	if out.Projects, err = s.projects(); err != nil {
		return Home{}, err
	}
	if out.Activity, err = s.activity(all); err != nil {
		return Home{}, err
	}
	out.Days, err = s.days(now)
	return out, err
}

// days uses the machine's own calendar, which is that of who works on it.
func (s *Server) days(now time.Time) ([]Day, error) {
	year, month, day := now.Local().Date()
	at := func(back int) time.Time { return time.Date(year, month, day-back, 0, 0, 0, 0, time.Local) }
	starts, err := s.cfg.Store.StartedSince(at(homeDays-1), maxStarts)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, start := range starts {
		count[start.Local().Format(time.DateOnly)]++
	}
	out := make([]Day, 0, homeDays)
	for back := homeDays - 1; back >= 0; back-- {
		name := at(back).Format(time.DateOnly)
		out = append(out, Day{Day: name, Started: count[name]})
	}
	return out, nil
}

// projects are the folders that were used last, and then those of the configuration that were not.
func (s *Server) projects() ([]Project, error) {
	// Some more than are shown: a worktree is often gone after its session.
	folders, err := s.cfg.Store.Folders(3 * maxProjects)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	configured := slices.Sorted(maps.Keys(s.cfg.Config.Projects))
	for _, key := range configured {
		if folder := s.cfg.Config.Projects[key].Folder; keys[folder] == "" {
			keys[folder] = key
		}
	}
	out := []Project{}
	add := func(p Project) {
		if info, err := os.Stat(p.Folder); len(out) == maxProjects || err != nil || !info.IsDir() {
			return
		}
		p.Name, p.Key, p.Branch = filepath.Base(p.Folder), keys[p.Folder], gitview.Branch(p.Folder)
		out = append(out, p)
	}
	for _, f := range folders {
		add(Project{Folder: f.Cwd, Sessions: f.Sessions, Live: f.Live, LastUsed: &f.LastUsed})
	}
	for _, key := range configured {
		folder := s.cfg.Config.Projects[key].Folder
		if keys[folder] == key && !slices.ContainsFunc(out, func(p Project) bool { return p.Folder == folder }) {
			add(Project{Folder: folder})
		}
	}
	return out, nil
}

// activity merges the runs of the ledger with the alerts of the bell. An alert that the user cleared
// is gone from here too. The starts of helpers are left out: their session's agent makes them.
func (s *Server) activity(all []store.Session) ([]Happening, error) {
	runs, err := s.cfg.Store.RecentRuns(maxActivity)
	if err != nil {
		return nil, err
	}
	rows := make(map[string]store.Session, len(all))
	for _, row := range all {
		rows[row.ID] = row
	}
	out := []Happening{}
	for _, run := range runs {
		row, ok := rows[run.SessionID]
		if !ok {
			continue // it came meanwhile
		}
		for _, h := range happeningsOf(row, run) {
			if row.ParentSessionID == "" || h.What != happenedStart {
				out = append(out, h)
			}
		}
	}
	out = append(out, s.asked(func(id string) (store.Session, bool) { row, ok := rows[id]; return row, ok })...)
	newestFirst(out)
	return out[:min(len(out), maxActivity)], nil
}

func newestFirst(list []Happening) {
	slices.SortStableFunc(list, func(a, b Happening) int { return b.At.Compare(a.At) })
}

// happeningsOf is the start of a run and its end.
func happeningsOf(row store.Session, run store.PastRun) []Happening {
	one := Happening{SessionID: row.ID, Name: overview.Name(row), Harness: row.Harness}
	start := one
	start.At, start.What = run.StartedAt, happenedStart
	if run.Kind == store.RunResume {
		start.What = happenedResume
	}
	if run.End == nil {
		return []Happening{start}
	}
	one.At, one.What = run.End.At, string(run.End.Outcome)
	if run.End.Outcome == store.OutcomeCrashed {
		one.ExitCode = run.End.ExitCode
	}
	return []Happening{one, start}
}

// asked is what waited for the user, as the bell remembers it.
func (s *Server) asked(session func(id string) (store.Session, bool)) []Happening {
	var out []Happening
	for _, bell := range s.cfg.Bell.Recent(0) {
		if bell.Server != "" {
			continue // that server's own home has it
		}
		h := Happening{At: bell.Timestamp, What: happenedAsk, Name: "session in " + filepath.Base(bell.Cwd), Message: cmp.Or(bell.Prompt, bell.Message)}
		switch {
		case bell.Asks == notifier.Limited:
			h.What, h.Message = happenedPause, ""
		case bell.Asks == notifier.NewDevice:
			h.What, h.Name, h.Message = happenedDevice, bell.Message, ""
		case bell.Asks != marker.Message:
		case bell.SessionID == "":
			// A turn ends in a conversation. Without one the bell is about a message of the app itself.
			h.What = happenedUndelivered
		default:
			h.What, h.Message = happenedTurn, bell.Prompt
		}
		if bell.LedgerID != "" {
			row, ok := session(bell.LedgerID)
			if !ok {
				continue // deleted since
			}
			h.SessionID, h.Name, h.Harness = row.ID, overview.Name(row), row.Harness
		}
		out = append(out, h)
	}
	return out
}
