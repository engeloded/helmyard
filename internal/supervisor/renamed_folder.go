package supervisor

import (
	"errors"
	"io/fs"
	"os"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// folderRenamed reports that the folder in which the conversation of Codex began is gone. One that is
// there stays Codex's choice, since the user can have moved on to another within it.
func (s *Supervisor) folderRenamed(row store.Session) bool {
	if row.ConversationID == "" {
		return false
	}
	path, err := harness.Transcript(row.Harness, s.configDir(row), row.ConversationID)
	if err != nil || path == "" {
		return false
	}
	folder := harness.CodexFolder(path)
	if folder == "" || folder == row.Cwd {
		return false
	}
	_, err = os.Stat(folder)
	return errors.Is(err, fs.ErrNotExist)
}
