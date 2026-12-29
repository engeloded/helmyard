package config

import (
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const defaultNtfyServer = "https://ntfy.sh"

// NtfyPriorities are ntfy's names of its priorities, the lowest first.
var NtfyPriorities = []string{"min", "low", "default", "high", "urgent"}

// Ntfy says how alerts reach an ntfy topic. Of the access token it has only the name of the
// variable that holds it.
type Ntfy struct {
	Enabled  bool   `json:"enabled"`
	Server   string `json:"server"`
	Topic    string `json:"topic"`
	TokenEnv string `json:"token_env"`
	// IncludeText sends what the agent asked or said, not only why it needs the user.
	IncludeText bool         `json:"include_text"`
	Priority    NtfyPriority `json:"priority"`
}

// NtfyPriority is the priority of each kind of alert.
type NtfyPriority struct {
	NeedsYou string `json:"needs_you"`
	Finished string `json:"finished"`
	Limit    string `json:"limit"`
}

// Token refers to the access token. Without TokenEnv it is empty.
func (n Ntfy) Token() SecretRef { return SecretRef{Env: n.TokenEnv, At: "alerts.ntfy.token_env"} }

// address reads an address that paths are added to, so it has no query and no fragment.
func (r *reader) address(out *string) func(*yaml.Node, field) {
	return func(n *yaml.Node, f field) {
		value, ok := r.text(n, f)
		if u, fine := webURL(value, "http", "https"); ok && value != "" && (!fine || u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#")) {
			r.fail(n, f, "needs an http or https address without a user, a query or a fragment")
		} else if ok && value != "" {
			*out = strings.TrimSuffix(value, "/")
		}
	}
}

// LinkBase is the address that links to the app open, and what it was taken from: the public
// address, else the first allowed origin, else the address of the remote access ("" for none), else
// the one the daemon listens at. missing is the address that this machine does not have now, "" for
// none: what leads there gives way to the next one that does not. When all lead there it stays.
func LinkBase(publicURL string, allowedOrigins []string, remoteOrigin, listen, missing string) (base, from string) {
	type way struct{ base, from string }
	ways := []way{{publicURL, "public_url"}}
	for _, origin := range allowedOrigins {
		ways = append(ways, way{origin, "allowed_origins"})
	}
	ways = append(ways, way{remoteOrigin, "the remote access"})
	ways = slices.DeleteFunc(ways, func(one way) bool { return one.base == "" })
	for _, one := range ways {
		if !LeadsTo(one.base, missing) {
			return one.base, one.from
		}
	}
	if len(ways) > 0 {
		return ways[0].base, ways[0].from
	}
	if host, port, err := net.SplitHostPort(listen); err == nil && net.ParseIP(host).IsUnspecified() {
		listen = net.JoinHostPort(ownAddress(), port)
	}
	return "http://" + listen, "listen"
}

// LeadsTo says that the link names the IP address of listen.
func LeadsTo(link, listen string) bool {
	at, err := url.Parse(link)
	host, _, bad := net.SplitHostPort(listen)
	ip := net.ParseIP(host)
	return err == nil && bad == nil && ip != nil && ip.Equal(net.ParseIP(at.Hostname()))
}

// ownAddress is one address of this machine that others can reach, else loopback.
func ownAddress() string {
	addresses, _ := net.InterfaceAddrs()
	for _, a := range addresses {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.IsGlobalUnicast() && ip.IP.To4() != nil {
			return ip.IP.String()
		}
	}
	return "127.0.0.1"
}

var validTopic = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func (r *reader) ntfy(n *yaml.Node, f field, out *Ntfy) {
	priority := func(into *string) func(*yaml.Node, field) { return oneOf(r, into, NtfyPriorities...) }
	r.mapping(n, f, keys{
		"enabled":      r.flag(&out.Enabled),
		"include_text": r.flag(&out.IncludeText),
		"server":       r.address(&out.Server),
		"topic": func(n *yaml.Node, f field) {
			if value, ok := r.text(n, f); ok && value != "" && !validTopic.MatchString(value) {
				r.fail(n, f, "is up to 64 of a-z, A-Z, 0-9, - and _")
			} else if ok {
				out.Topic = value
			}
		},
		"token_env": func(n *yaml.Node, f field) {
			f.secret = true
			if value, ok := r.text(n, f); ok && value != "" && !validEnv.MatchString(value) {
				r.fail(n, f, "is not the name of a variable")
			} else if ok {
				out.TokenEnv = value
			}
		},
		"priority": func(n *yaml.Node, f field) {
			r.mapping(n, f, keys{
				"needs_you": priority(&out.Priority.NeedsYou),
				"finished":  priority(&out.Priority.Finished),
				"limit":     priority(&out.Priority.Limit),
			})
		},
	})
}
