package api

import (
	"net/http"

	"github.com/engeloded/helmyard/internal/gitview"
)

// editorFolder is what the editor opens for a session: the worktree of the file that the agent
// changed last, or else that of its latest command, or else the session's own folder. Only
// worktrees of that folder's repository count. A latest one that was removed ends its step, so that
// an older one does not win.
func editorFolder(cwd string, edited, ran []string) string {
	own, is := gitview.WorktreeOf(cwd, cwd)
	if is != gitview.SameRepository {
		return cwd
	}
	for _, places := range [][]string{edited, ran} {
	step:
		for _, place := range places {
			switch root, is := gitview.WorktreeOf(cwd, place); {
			case is == gitview.GoneFolder:
				break step
			case is == gitview.ForeignFolder:
			case root == own:
				return cwd // which can be a folder within it
			default:
				return root
			}
		}
	}
	return cwd
}

// editorFolderOf answers with the folder that the editor opens for a session.
func (s *Server) editorFolderOf(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	found := s.foldersOf(r.Context(), row)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"folder": editorFolder(row.Cwd, found.edited, found.ran)})
}
