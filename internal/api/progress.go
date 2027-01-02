package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	maxSteps       = 50
	maxLinks       = 20
	maxLine        = 200 // of a title, a step, a status or a link's label, in runes
	maxBlocker     = 1000
	maxLinkAddress = 2000
	// maxEnded is how many reports of ended sessions a group shows.
	maxEnded = 3
)

// Progress is what a session or a tool reports of its work. It is shown as it came: no part of
// it means anything to the app.
type Progress struct {
	// Session is who reports, "" for a report that was made for a group by its key.
	Session string `json:"session,omitempty"`
	// GroupKey is the group it is shown on: for a session's report the one the session is in now.
	GroupKey string `json:"group_key"`
	store.ProgressReport
	UpdatedAt time.Time `json:"updated_at"`
}

func toProgress(p store.Progress, view *overview.View) Progress {
	out := Progress{Session: p.SessionID, GroupKey: p.GroupKey, ProgressReport: p.ProgressReport, UpdatedAt: p.UpdatedAt}
	if p.SessionID != "" {
		out.GroupKey = view.GroupOf(p.SessionID).Key
	}
	return out
}

// progressOf is what is reported of the groups of the snapshot, of ended sessions only the latest.
func (s *Server) progressOf(snapshot Snapshot, view *overview.View) ([]Progress, error) {
	all, err := s.cfg.Store.ListProgress()
	if err != nil {
		return nil, err
	}
	shown, live, ended := map[string]bool{}, map[string]bool{}, map[string]int{}
	for _, session := range snapshot.Sessions {
		shown[session.GroupKey], live[session.ID] = true, true
	}
	// A session in no group has no others to show its report beside.
	delete(shown, "")
	out := []Progress{}
	for _, p := range all {
		one := toProgress(p, view)
		if !shown[one.GroupKey] && !live[one.Session] {
			continue
		}
		if one.Session != "" && !live[one.Session] {
			if ended[one.GroupKey]++; ended[one.GroupKey] > maxEnded {
				continue
			}
		}
		out = append(out, one)
	}
	return out, nil
}

// progressBody changes what it has, and leaves the rest of the report as it is.
type progressBody struct {
	Session string                `json:"session"`
	Group   string                `json:"group"`
	Title   *string               `json:"title"`
	Steps   *[]string             `json:"steps"`
	Current *int                  `json:"current"`
	Status  *string               `json:"status"`
	Blocker *string               `json:"blocker"`
	Links   *[]store.ProgressLink `json:"links"`
}

func reporter(session, group string) (store.ProgressOf, error) {
	group, err := cleanGroup(group)
	if err != nil {
		return store.ProgressOf{}, err
	}
	if (session == "") == (group == "") {
		return store.ProgressOf{}, invalidRequest("name either a session or a group")
	}
	return store.ProgressOf{SessionID: session, GroupKey: group}, nil
}

// isForeign reports that the key is one of another project, though the source of the named one has it too.
func (s *Server) isForeign(name, key string) bool {
	return ForeignTicket(s.cfg.Config, name, key) != ""
}

// groupKey is the key that the group has now, for one that may be named as before each project had its own tickets.
// A key that several groups can be is refused, and any other is left as it is.
func (s *Server) groupKey(view *overview.View, group string) (string, error) {
	switch to := view.Renamed(group, s.cfg.Tickets.WithTickets(), s.isForeign); len(to) {
	case 0:
		return group, nil
	case 1:
		return to[0], nil
	default:
		return "", invalidRequest(group + " can be a ticket of more than one project: name the group as " + strings.Join(to, " or "))
	}
}

// text is a text in one line.
func text(name, value string, most int) (string, error) {
	value = strings.Join(strings.Fields(value), " ")
	if len([]rune(value)) > most {
		return "", invalidRequest(name + " is too long")
	}
	if strings.ContainsFunc(value, unicode.IsControl) {
		return "", invalidRequest(name + " has a control character")
	}
	return value, nil
}

func (b progressBody) apply(p store.ProgressReport) (store.ProgressReport, error) {
	for _, one := range []struct {
		name string
		from *string
		to   *string
		most int
	}{{"title", b.Title, &p.Title, maxLine}, {"status", b.Status, &p.Status, maxLine}, {"blocker", b.Blocker, &p.Blocker, maxBlocker}} {
		if one.from == nil {
			continue
		}
		var err error
		if *one.to, err = text(one.name, *one.from, one.most); err != nil {
			return p, err
		}
	}
	if b.Steps != nil {
		if len(*b.Steps) > maxSteps {
			return p, invalidRequest("there are too many steps")
		}
		p.Steps = nil
		for _, step := range *b.Steps {
			step, err := text("a step", step, maxLine)
			if err != nil {
				return p, err
			}
			if step == "" {
				return p, invalidRequest("a step is empty")
			}
			p.Steps = append(p.Steps, step)
		}
		if p.Current > len(p.Steps) {
			p.Current = 0 // it was one of the steps before
		}
	}
	if b.Current != nil {
		if *b.Current < 0 || *b.Current > len(p.Steps) {
			return p, invalidRequest("current is not the number of a step")
		}
		p.Current = *b.Current
	}
	if b.Links != nil {
		var err error
		if p.Links, err = links(*b.Links); err != nil {
			return p, err
		}
	}
	if p.Title == "" && len(p.Steps) == 0 && p.Status == "" && p.Blocker == "" && len(p.Links) == 0 {
		return p, invalidRequest("the report is empty: remove it instead")
	}
	return p, nil
}

// links admits web addresses only: the page makes them something to click.
func links(in []store.ProgressLink) ([]store.ProgressLink, error) {
	if len(in) > maxLinks {
		return nil, invalidRequest("there are too many links")
	}
	var out []store.ProgressLink
	for _, link := range in {
		address, err := url.Parse(link.URL)
		if err != nil || address.Scheme != "http" && address.Scheme != "https" || address.Hostname() == "" || address.User != nil || len(link.URL) > maxLinkAddress {
			return nil, invalidRequest("a link needs an http or https address")
		}
		label, err := text("a link's label", link.Label, maxLine)
		if err != nil {
			return nil, err
		}
		if label == "" {
			label = address.Host
		}
		out = append(out, store.ProgressLink{Label: label, URL: address.String()})
	}
	return out, nil
}

func (s *Server) patchProgress(w http.ResponseWriter, r *http.Request) {
	var body progressBody
	if !readBody(w, r, &body) {
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	of, err := reporter(body.Session, body.Group)
	if err == nil && of.GroupKey != "" {
		var view *overview.View
		if _, view, err = s.view(); err == nil {
			of.GroupKey, err = s.groupKey(view, of.GroupKey)
		}
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	saved, err := s.cfg.Store.UpdateProgress(of, body.apply)
	if err != nil {
		writeError(w, r, err)
		return
	}
	_, view, err := s.view()
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"progress": toProgress(saved, view)})
}

// listProgress answers all reports, or those that are shown on one group.
func (s *Server) listProgress(w http.ResponseWriter, r *http.Request) {
	all, err := s.cfg.Store.ListProgress()
	if err != nil {
		writeError(w, r, err)
		return
	}
	_, view, err := s.view()
	if err != nil {
		writeError(w, r, err)
		return
	}
	query := r.URL.Query()
	group, err := s.groupKey(view, query.Get("group"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := []Progress{}
	for _, p := range all {
		one := toProgress(p, view)
		if (group == "" || one.GroupKey == group) && (query.Get("session") == "" || one.Session == query.Get("session")) {
			items = append(items, one)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) dropProgress(w http.ResponseWriter, r *http.Request) {
	of, err := reporter(r.URL.Query().Get("session"), r.URL.Query().Get("group"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	err = s.cfg.Store.DropProgress(of)
	// First as it is named: a report can still be under a key of the old form.
	if errors.Is(err, store.ErrNotFound) && of.GroupKey != "" {
		var view *overview.View
		if _, view, err = s.view(); err == nil {
			if of.GroupKey, err = s.groupKey(view, of.GroupKey); err == nil {
				err = s.cfg.Store.DropProgress(of)
			}
		}
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}
