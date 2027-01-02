package api

import (
	"context"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// project is the part of a ticket's key before its number, as in AB-12 and owner/repo#12.
func project(key string) string {
	if i := strings.LastIndexAny(key, "-#"); i >= 0 {
		return key[:i]
	}
	return ""
}

// ForeignTicket is the other project that the start of the key names, "" for none, where the tickets of the named project
// are all that Jira has: without boards it also lists those whose code is in another folder, which is never opened in
// this one.
func ForeignTicket(c *config.Config, name, key string) string {
	own, prefix := c.Projects[name], project(key)
	if own.Tasks.Mode != config.TasksJira || len(own.Tasks.Boards) > 0 {
		return ""
	}
	other := c.Projects[prefix].Folder
	if other == "" || slices.ContainsFunc(own.All(), func(folder string) bool { return tracker.RealFolder(folder) == tracker.RealFolder(other) }) {
		return ""
	}
	return prefix
}

// launchFolder is where the session about a ticket opens if the caller names no folder, "" when nothing says it.
func (s *Server) launchFolder(ctx context.Context, body launchBody) (string, error) {
	if body.TicketProject == "" {
		return s.cfg.Config.Projects[project(body.TicketKey)].Folder, nil
	}
	p, err := s.cfg.Tickets.Named(body.TicketProject)
	if err != nil {
		return "", invalidRequest(tracker.As(err).Message)
	}
	if other := ForeignTicket(s.cfg.Config, p.Name, body.TicketKey); other != "" {
		return "", invalidRequest(body.TicketKey + " is of project " + other + ", which has folders of its own: give that project its own tickets, as projects." +
			other + ".tasks with boards: [" + other + "]")
	}
	return ticketFolder(ctx, p, body.TicketBoard, body.TicketKey), nil
}

// projectOfTicket is the project of the ticket that is asked for, "" for none. It refuses a ticket that the session could not be about: the folder says which
// project and which board its key is looked up on.
func (s *Server) projectOfTicket(ctx context.Context, body launchBody, cwd string) (string, error) {
	of, ok := s.cfg.Tickets.Of(cwd)
	if body.TicketKey == "" {
		return "", nil
	}
	if body.TicketProject != "" {
		if _, err := s.cfg.Tickets.Named(body.TicketProject); err != nil {
			return "", invalidRequest(tracker.As(err).Message)
		}
		if !ok || of.Name != body.TicketProject {
			return "", invalidRequest("the folder is not in project " + body.TicketProject + ": a session about this ticket has to be in one of its folders")
		}
	} else if body.TicketBoard != "" {
		return "", invalidRequest("ticket_board needs ticket_project")
	}
	if !ok { // the key is then no more than a word
		of.Name, of.Pattern = "", s.cfg.Config.TicketPattern
	}
	if !of.IsKey(body.TicketKey) {
		return "", invalidRequest("ticket_key is not a ticket's key")
	}
	if body.TicketBoard == "" {
		return of.Name, nil
	}
	if err := inSpace(ctx, of, body.TicketBoard, body.TicketKey, cwd, "a session there"); err != nil {
		return "", err
	}
	return of.Name, nil
}

// known is Home of a board, which right after a start the source may not know yet.
func known(ctx context.Context, p tracker.Project, board, key string) tracker.Home {
	home, _ := p.Home(board, key, "")
	if home.Board == "" {
		if _, err := p.Tickets().Boards(ctx); err == nil {
			home, _ = p.Home(board, key, "")
		}
	}
	return home
}

// inSpace refuses a key that is not on that board for a session in the folder, which who names.
func inSpace(ctx context.Context, p tracker.Project, board, key, folder, who string) error {
	on := known(ctx, p, board, key)
	here, _ := p.Home("", key, folder)
	switch {
	case on.Board != "" && on.Space == here.Space:
		return nil
	case here.Board == "":
		return invalidRequest("nobody can tell which board " + key + " is of for " + who + ": several have such keys, or the settings of one cannot be read")
	}
	return invalidRequest(who + " is in a folder of another board, so this ticket is not one of its own")
}

// ticketFolder is where a session about the ticket opens, "" when its board is not known.
func ticketFolder(ctx context.Context, p tracker.Project, board, key string) string {
	if board == "" {
		return p.Folder
	}
	return known(ctx, p, board, key).Folder
}

// linkable refuses a link that would not hold: where keys are unique only in a project, the folder
// of the session says which project is meant.
func (s *Server) linkable(ctx context.Context, row store.Session, to ticketLink) error {
	switch {
	case to.Key == nil:
		return invalidRequest("ticket needs a key; an empty one links the session to none")
	case *to.Key == "":
		return nil
	}
	p, err := s.cfg.Tickets.Named(to.Project)
	if err != nil {
		return invalidRequest(tracker.As(err).Message)
	}
	if err := s.sameSource(ctx, p, to.Board, to.Origin); err != nil {
		return err
	}
	if of, ok := s.cfg.Tickets.Of(row.Cwd); !ok || of.Name != p.Name {
		return invalidRequest("the session works in none of the folders of project " + p.Name + ", so this ticket is not one of its own")
	}
	// Asked first, so that the source knows its boards and can say where a key belongs.
	boards, err := p.Tickets().Boards(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(boards, func(b tracker.Board) bool { return b.ID == to.Board }) {
		return invalidRequest("there is no such board")
	}
	// A source can have keys that nobody would find in the name of a session. Then it has to know this one.
	if !p.IsKey(*to.Key) {
		if _, err := p.Tickets().Read(ctx, to.Board, *to.Key); err != nil {
			return err
		}
	}
	on, _ := p.Home(to.Board, *to.Key, "")
	if on.Board == "" || on.Missing {
		return invalidRequest("there is no such ticket on that board")
	}
	return inSpace(ctx, p, to.Board, *to.Key, row.Cwd, "the session")
}
