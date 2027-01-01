// Package legacy holds the names that the app had before it became SessionBay, and nothing else
// does. The installer finds an install of that name and moves it (internal/install/move.go).
package legacy

const (
	// Name was the program, its folders and the beginning of what it called things.
	Name  = "helmyard"
	Title = "Helmyard"
	// EnvPrefix began its variables.
	EnvPrefix  = "HELMYARD_"
	SessionEnv = EnvPrefix + "SESSION_ID"

	Unit       = Name + ".service"
	EditorUnit = Name + "-editor.service"
	TunnelUnit = Name + "-tunnel.service"

	// The jobs of launchd.
	Label       = "local." + Name
	EditorLabel = Label + ".editor"
	TunnelLabel = Label + ".tunnel"

	HookTag     = "# " + Name + "-hook"
	PeerMark    = Name + "-peer"
	TokenHeader = "X-" + Title + "-Token"
	// Prefix began the names of tmux sessions and of Cloudflare tunnels.
	Prefix     = Name + "-"
	HostSuffix = "." + Name + ".localhost"
)

// CookieName was that of a browser's login at a port.
func CookieName(port string) string { return Prefix + port }
