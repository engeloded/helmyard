package editor

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/engeloded/sessionbay/internal/service"
)

const (
	// UnitName is the editor's own unit: a restart of the daemon must not end what runs in the
	// editor's terminals.
	UnitName = "sessionbay-editor.service"
	// BasePath is where the daemon serves the editor.
	BasePath = "/vscode"

	runtimeDir = "sessionbay-editor"
	socketName = "editor.sock"
	unitHead   = "# Written by sessionbay editor install, which replaces it."
)

// These start the editor, between unitHeadText and unitTail. The app's own program does it, see Exec.
const (
	unitStart = `/bin/sh -c 'exec "$$0" "$$@"' "%[5]s" ` + ExecCommand + ` "%%t/` + runtimeDir + `" "%[1]s/cli/%[2]s/code"`
	// unitStartBefore is how earlier versions did it.
	unitStartBefore = `/bin/bash -lc 'unset $${!SESSIONBAY_@}; export TMPDIR="$$1"; shift; exec "$$0" "$$@"' "%[1]s/cli/%[2]s/code" "%%t/` + runtimeDir + `"`
)

const unitHeadText = unitHead + ` Changes belong in
# systemctl --user edit sessionbay-editor
[Unit]
Description=VS Code for SessionBay

[Service]
Type=exec
RuntimeDirectory=` + runtimeDir + `
RuntimeDirectoryMode=0700
ExecStart=`

const unitTail = ` serve-web --socket-path "%%t/` + runtimeDir + "/" + socketName + `" --without-connection-token --accept-server-license-terms --server-base-path ` + BasePath + ` --default-folder "%%h" --commit-id %[3]s --cli-data-dir "%[1]s/server" --server-data-dir "%[4]s" --disable-telemetry
Restart=on-failure
RestartSec=5
# A language server can grow without limit. One that is killed must not end the editor.
MemoryHigh=50%%
MemoryMax=75%%
OOMPolicy=continue

[Install]
WantedBy=default.target
`

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)

func unitWith(start, program, dir, data string, pin Pin) ([]byte, error) {
	if strings.ContainsAny(program+dir, "\r\n\x00") {
		return nil, errors.New("editor: the data folder's name holds a line break")
	}
	// The old form does not use the last argument, which Printf would complain of.
	text := strings.ReplaceAll(unitHeadText+start+unitTail, "%[5]s", strings.ReplaceAll(escape.Replace(program), "%", "%%"))
	return fmt.Appendf(nil, text, escape.Replace(dir), pin.Version, pin.Commit, escape.Replace(data)), nil
}

// wanted is the unit, on a Mac the property list, that starts the pinned version.
func (e *Editor) wanted() ([]byte, error) {
	if e.mac() {
		return e.wantedPlist()
	}
	program, err := e.program()
	if err != nil {
		return nil, err
	}
	wanted, err := unitWith(unitStart, program, Dir(e.DataDir), e.serverData(), e.Pin)
	if err != nil {
		return nil, err
	}
	before, err := unitWith(unitStartBefore, "", Dir(e.DataDir), e.serverData(), e.Pin)
	if err != nil {
		return nil, err
	}
	old, _, err := e.readUnit()
	if err != nil {
		return nil, err
	}
	return keep(old, before, wanted), nil
}

func (e *Editor) unitPath() string {
	if e.mac() {
		return filepath.Join(e.Home, "Library", "LaunchAgents", Label+".plist")
	}
	return filepath.Join(e.Home, ".config", "systemd", "user", UnitName)
}

// owner is what a unit of this data folder holds. The user has one unit, whichever daemon wrote it.
func (e *Editor) owner() []byte {
	server := filepath.Join(Dir(e.DataDir), "server")
	if !e.mac() {
		return []byte(`--cli-data-dir "` + escape.Replace(server) + `"`)
	}
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(server)) // a buffer takes everything
	return []byte("<string>" + out.String() + "</string>")
}

// readUnit returns the unit that is there. One that this program did not write for this data folder
// is an error.
func (e *Editor) readUnit() (content []byte, exists bool, err error) {
	path := e.unitPath()
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if info.Mode().IsRegular() {
		if content, err = os.ReadFile(path); err != nil {
			return nil, true, err
		}
		if strings.HasPrefix(string(content), unitHead) && !e.mac() ||
			e.mac() && strings.Contains(string(content), service.Mark(plistBy)) {
			if !bytes.Contains(content, e.owner()) {
				return nil, true, fmt.Errorf("%s runs the VS Code of a SessionBay with another data folder: uninstall it there, or move the file away", path)
			}
			return content, true, nil
		}
	}
	return nil, true, fmt.Errorf("%s is not of this installer: move it away", path)
}
