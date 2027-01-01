package api

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/gitview"
	"github.com/engeloded/sessionbay/internal/store"
)

// temporaryFolders hold clones that are made for a moment. A test sets its own.
var temporaryFolders = []string{"/tmp", "/var/tmp", "/private/tmp", os.TempDir()}

func isTemporary(folder string) bool {
	return slices.ContainsFunc(temporaryFolders, func(temporary string) bool {
		if real, err := filepath.EvalSymlinks(temporary); err == nil {
			temporary = real
		}
		return strings.HasPrefix(folder, temporary+string(filepath.Separator))
	})
}

// editorFolder is what the editor opens for a session. It is the worktree that the user chose. Else
// it is a linked worktree: the one that the agent's latest tool ran in, or else the one where it or
// one of its subagents changed a file last, whatever it changed in the main one since. Else it is
// the session's own folder. Only worktrees of that folder's repository count, no text of a command
// is read, and one that is in a temporary folder is only taken when the user chooses it.
func editorFolder(cwd, chosen string, edited, ran []string) (folder string, isChosen bool) {
	own, _ := gitview.WorktreeOf(cwd, cwd)
	if own == "" {
		return cwd, false
	}
	if root, _ := gitview.WorktreeOf(cwd, chosen); chosen != "" && root == chosen {
		return chosen, true
	}
	linked := func(place string) string {
		root, isLinked := gitview.WorktreeOf(cwd, place)
		if !isLinked || root != own && isTemporary(root) && !isTemporary(own) {
			return ""
		}
		return root
	}
	if len(ran) > 0 {
		switch root := linked(ran[0]); root {
		case "":
		case own:
			return cwd, false
		default:
			return root, false
		}
	}
	for _, place := range edited {
		switch root := linked(place); root {
		case "":
		case own:
			return cwd, false // which can be a folder within it
		default:
			return root, false
		}
	}
	return cwd, false
}

type editorFolderAnswer struct {
	Folder string `json:"folder"`
	// Chosen says that the user chose it.
	Chosen    bool               `json:"chosen"`
	Worktrees []gitview.Worktree `json:"worktrees"`
}

func (s *Server) editorFolderAnswer(r *http.Request, row store.Session) (editorFolderAnswer, error) {
	chosen, err := s.cfg.Store.EditorFolder(row.ID)
	if err != nil {
		return editorFolderAnswer{}, err
	}
	found := s.foldersOf(r.Context(), row)
	var out editorFolderAnswer
	out.Folder, out.Chosen = editorFolder(row.Cwd, chosen, found.edited, found.ran)
	worktrees, err := gitview.Worktrees(r.Context(), row.Cwd, chosen)
	if _, told := s.worktreesFailed.LoadOrStore(row.ID, true); err != nil && !told {
		log.Printf("session %s: no worktree can be chosen: %v", row.ID, err)
	}
	if err == nil {
		s.worktreesFailed.Delete(row.ID)
	}
	out.Worktrees = append([]gitview.Worktree{}, worktrees...)
	return out, nil
}

// editorFolderOf answers with the folder that the editor opens for a session, and with the
// worktrees that it can be.
func (s *Server) editorFolderOf(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.writeEditorFolder(w, r, row)
}

// chooseEditorFolder keeps the worktree that the user wants the editor to open. "" leaves it to
// SessionBay again. No other folder is taken than those that git lists.
func (s *Server) chooseEditorFolder(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	var in struct {
		Folder string `json:"folder"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if in.Folder != "" {
		worktrees, err := gitview.Worktrees(r.Context(), row.Cwd, in.Folder)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if !slices.ContainsFunc(worktrees, func(tree gitview.Worktree) bool { return tree.Folder == in.Folder }) {
			writeError(w, r, invalidRequest("there is no such worktree"))
			return
		}
	}
	if err := s.cfg.Store.SetEditorFolder(row.ID, in.Folder); err != nil {
		writeError(w, r, err)
		return
	}
	s.writeEditorFolder(w, r, row)
}

func (s *Server) writeEditorFolder(w http.ResponseWriter, r *http.Request, row store.Session) {
	answer, err := s.editorFolderAnswer(r, row)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, answer)
}
