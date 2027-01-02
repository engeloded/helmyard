package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/gitview"
	"github.com/engeloded/sessionbay/internal/store"
)

func (s *Server) sessionGitTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/sessions/{id}/git":         s.repository,
		"GET /api/sessions/{id}/git/diff":    s.fileDiff,
		"GET /api/sessions/{id}/git/pull":    s.getSessionPull,
		"PUT /api/sessions/{id}/git/pull":    s.setSessionPull,
		"DELETE /api/sessions/{id}/git/pull": s.setSessionPull,
	}
}

// foldersStand is how long the folders of a session are not looked for again: that reads its whole
// conversation, up to a limit. One that is not longer by then is not read again either.
const foldersStand = time.Minute

// workFolders are the repositories that each session works in.
type workFolders struct {
	mu   sync.Mutex
	kept map[string]foundFolders
	// looking has a channel for each session that is being looked at, closed when that is done.
	looking map[string]chan struct{}
}

type foundFolders struct {
	at      time.Time
	folders []string
	partial bool
	// conversation is what they were read from, and size how long that was.
	conversation string
	size         int64
	// edited and ran are the folders that the editor's is chosen from. subagents are the files of
	// subagents that were read, and beside and besideSize how many there were and how long.
	edited, ran, subagents []string
	beside                 int
	besideSize             int64
}

// of returns what is known, or finds it. Whoever asks while another looks waits for that.
func (w *workFolders) of(id string, now time.Time, find func(last foundFolders) foundFolders) foundFolders {
	w.mu.Lock()
	for {
		found, ok := w.kept[id]
		if ok && now.Sub(found.at) < foldersStand {
			w.mu.Unlock()
			return found
		}
		other := w.looking[id]
		if other == nil {
			break
		}
		w.mu.Unlock()
		<-other
		w.mu.Lock()
	}
	if w.looking == nil {
		w.looking = map[string]chan struct{}{}
	}
	done := make(chan struct{})
	w.looking[id] = done
	found := w.kept[id]
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.looking, id)
		close(done)
	}()
	found = find(found)
	found.at = now
	w.mu.Lock()
	defer w.mu.Unlock() // before the one above: what is found is kept when the others wake
	kept := map[string]foundFolders{id: found}
	for other, one := range w.kept {
		if other != id && now.Sub(one.at) < foldersStand {
			kept[other] = one
		}
	}
	w.kept = kept
	return found
}

// expire has the folders of a session looked for again. Its conversation is still read only if it grew.
func (w *workFolders) expire(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if found, ok := w.kept[id]; ok {
		found.at = time.Time{}
		w.kept[id] = found
	}
}

// foldersOf are the repositories of the folders that the session's conversation names: those of the
// files that the agent changed first.
func (s *Server) foldersOf(ctx context.Context, row store.Session) foundFolders {
	return s.workFolders.of(row.ID, s.now(), func(last foundFolders) foundFolders {
		var places chat.Places
		var none chat.NoConversation
		var from string
		var size, besideSize int64
		var beside int
		if !row.Harness.IsShell() {
			// Others wait for what is found: it does not end with the request of the first.
			file, err := s.cfg.Supervisor.Conversation(context.WithoutCancel(ctx), row.ID)
			if err == nil {
				from = file.Path
				if info, statErr := os.Stat(from); statErr == nil {
					size = info.Size()
				}
				beside, besideSize = chat.Beside(file, last.subagents)
				if size > 0 && last.conversation == from && last.size == size && last.beside == beside && last.besideSize == besideSize {
					last.folders = gitview.Folders(last.folders) // without those that are gone
					return last
				}
				places, err = chat.ReadPlaces(file)
				// Counted before the reading would miss what Codex's subagents wrote: they are only now known.
				beside, besideSize = chat.Beside(file, places.Subagents)
			}
			if err != nil && !errors.As(err, &none) && !errors.Is(err, store.ErrNotFound) {
				size = 0 // to be read again
				log.Printf("session %s: only its own folder is offered: %v", row.ID, err)
			}
		}
		return foundFolders{folders: gitview.Folders(slices.Concat(places.Edited, []string{row.Cwd}, places.Visited)), partial: places.Cut, conversation: from, size: size,
			edited: places.Edited, ran: places.Ran, subagents: places.Subagents, beside: beside, besideSize: besideSize}
	})
}

// repositoryAsk is the folder and the comparison that a request is about.
type repositoryAsk struct {
	// folder is "" when the request names none.
	folder string
	since  gitview.Since
	cwd    string
	found  foundFolders
}

// askedRepository reads what a request is about. A folder has to be one of the session's: no other is
// ever looked at.
func (s *Server) askedRepository(r *http.Request) (repositoryAsk, error) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		return repositoryAsk{}, err
	}
	query := r.URL.Query()
	fresh := query.Get("fresh") == "true"
	if fresh {
		s.workFolders.expire(row.ID)
	}
	ask := repositoryAsk{folder: query.Get("folder"), since: gitview.Since(query.Get("since")), cwd: row.Cwd, found: s.foldersOf(r.Context(), row)}
	if ask.since != gitview.SinceCommit && ask.since != gitview.SinceBranch {
		return ask, invalidRequest("there is no such comparison")
	}
	if ask.folder != "" && !slices.Contains(ask.found.folders, ask.folder) {
		return ask, errNoFolder
	}
	if fresh {
		for _, folder := range ask.folders() {
			s.git.Forget(folder, ask.since)
		}
	}
	return ask, nil
}

// folders are those to look at until one is a repository: the one that is asked for, or else that where
// the agent changed a file last, and so on to the session's own.
func (a repositoryAsk) folders() []string {
	if a.folder != "" {
		return []string{a.folder}
	}
	return append(slices.Clone(a.found.folders), a.cwd)
}

// lookAt is the state of the repository that was asked for, and its folder. One that cannot be read is
// passed over like one that is gone, and its error counts only when there is no other.
func (s *Server) lookAt(ctx context.Context, ask repositoryAsk) (gitview.Repository, string, error) {
	failure := gitview.ErrNoRepository
	for _, folder := range ask.folders() {
		repo, err := s.git.Look(ctx, folder, ask.since)
		if err == nil {
			return repo, folder, nil
		}
		if ctx.Err() != nil {
			return gitview.Repository{}, "", ctx.Err()
		}
		if errors.Is(failure, gitview.ErrNoRepository) {
			failure = err
		}
	}
	return gitview.Repository{}, "", failure
}

var errNoFolder = errors.New("api: no folder of the session")

// repository answers with what changed in a folder of the session: the one that ?folder= names of
// "folders", or else the one where the agent changed a file last. Without any repository there is no
// error: "repository" is then absent. ?fresh=true reads all of it again.
func (s *Server) repository(w http.ResponseWriter, r *http.Request) {
	ask, err := s.askedRepository(r)
	if err != nil {
		writeRepositoryError(w, r, err)
		return
	}
	body := map[string]any{"folders": append([]string{}, ask.found.folders...)}
	if ask.found.partial {
		body["partial"] = true
	}
	repo, folder, err := s.lookAt(r.Context(), ask)
	switch {
	case err == nil:
		body["repository"], body["folder"] = repo, folder
	case !errors.Is(err, gitview.ErrNoRepository):
		log.Printf("api: %s: %v", r.Pattern, err)
		status, refusal := classify(err)
		refusal.Folders = ask.found.folders
		writeJSON(w, status, refusal)
		return
	case ask.folder != "":
		writeRepositoryError(w, r, errNoFolder) // it was removed a moment ago
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}

// fileDiff answers with how one file changed. Only a file that repository lists has one.
func (s *Server) fileDiff(w http.ResponseWriter, r *http.Request) {
	ask, err := s.askedRepository(r)
	if err != nil {
		writeRepositoryError(w, r, err)
		return
	}
	_, folder, err := s.lookAt(r.Context(), ask)
	var diff gitview.Diff
	if err == nil {
		diff, err = s.git.Diff(r.Context(), folder, ask.since, r.URL.Query().Get("path"))
	}
	switch {
	case errors.Is(err, gitview.ErrNotChanged), errors.Is(err, gitview.ErrNoRepository):
		writeJSON(w, http.StatusNotFound, apiError{Error: "this file has no change now", Reason: "not_changed"})
	case err != nil:
		writeError(w, r, err)
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, diff)
	}
}

func writeRepositoryError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNoFolder) {
		writeJSON(w, http.StatusNotFound, apiError{Error: "the folder is no longer there", Reason: "no_folder"})
		return
	}
	writeError(w, r, err)
}
