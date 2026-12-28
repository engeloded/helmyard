package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/helmyard/internal/cloudflared"
)

// namesFile lists the names that Helmyard had the DNS lead to a tunnel. cloudflared cannot delete such a record,
// so the list outlives the tunnel, until the user says that the records are deleted.
const namesFile = "names.json"

// Names are the ones on the list. It only serves to tell the user, so a list that cannot be read stops nothing.
func Names(dir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(TunnelDir(dir), namesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("remote: %w", err)
	}
	var names []string
	if len(raw) > maxRecord || json.Unmarshal(raw, &names) != nil {
		return nil, fmt.Errorf("the list of the names that led to a tunnel (%s/%s) cannot be read", TunnelFolder, namesFile)
	}
	return slices.DeleteFunc(names, func(name string) bool { return !cloudflared.IsHost(name) }), nil
}

// SaveNames writes the list, or takes it away when it is empty. The folder is there unless the list is empty.
func SaveNames(dir string, names []string) error {
	if len(names) == 0 {
		return remove(TunnelDir(dir), namesFile)
	}
	return write(TunnelDir(dir), namesFile, names)
}
