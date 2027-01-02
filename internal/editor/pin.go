package editor

// Pin is the one version of VS Code that is installed. To upgrade, change all of it together:
// Microsoft's https://update.code.visualstudio.com/api/versions/VERSION/PLATFORM/stable says the
// commit ("version") and the checksum ("sha256hash").
type Pin struct {
	Version, Commit string
	// SHA256 is that of the command line's archive, by Microsoft's name of the platform.
	SHA256 map[string]string
}

// platforms are Microsoft's names of the systems that VS Code can be installed on.
var platforms = map[string]string{
	"linux/amd64": "cli-linux-x64", "linux/arm64": "cli-linux-arm64",
	"darwin/amd64": "cli-darwin-x64", "darwin/arm64": "cli-darwin-arm64",
}

// Pinned is what a release of the app installs.
var Pinned = Pin{
	Version: "1.151.1",
	Commit:  "5333c1dd678257d8b3d71cbd683e0923ad2d3d0d",
	SHA256: map[string]string{
		"cli-linux-x64":    "9075cc1ba549e4695562ffadf3ec2fe0ad5551bd8618b6034cb726666f43a724",
		"cli-linux-arm64":  "a027b2539b19f4d4c1f63a18a0837e4b1b86011abbcbee1ee0a1779042c5dc2b",
		"cli-darwin-x64":   "9d0aa549f76ccd936b8d845fd28f262479feb6fa020de022a4ff5d1b6532a68a",
		"cli-darwin-arm64": "d0bf3e62cc9a1169bd8d28dc5f7609f091ba9e6827bddde4a95260dae2cc2cc2",
	},
}

const (
	// Downloads is where Microsoft publishes VS Code.
	Downloads = "https://update.code.visualstudio.com"
	// LicenseLink is the license that the user accepts.
	LicenseLink = "https://aka.ms/vscode-server-license"

	licenseText = `VS Code in the browser is the Microsoft VS Code Server %s.
  License: %s
  It is Microsoft's program and no part of SessionBay. It may send data to Microsoft.
  Its license is for you alone: do not host it for others or share it with them.
`
)
