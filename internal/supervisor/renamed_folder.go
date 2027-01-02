package supervisor

import (
	"errors"
	"io/fs"
	"log"
	"os"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// codexLostFolder reports that the folder in which Codex would go on is gone. One that is there
// stays Codex's choice, since the user can have moved on to another within it.
func (s *Supervisor) codexLostFolder(row store.Session) bool {
	if row.ConversationID == "" {
		return false
	}
	path, err := harness.Transcript(row.Harness, s.configDir(row), row.ConversationID)
	if err != nil || path == "" {
		return false
	}
	folder, err := harness.CodexLastFolder(path)
	if err != nil {
		log.Printf("session %s: %v", row.ID, err)
	}
	return folderGone(folder)
}

func folderGone(folder string) bool {
	_, err := os.Stat(folder)
	return folder != "" && errors.Is(err, fs.ErrNotExist)
}
