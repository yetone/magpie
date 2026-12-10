package provider

// A Remote magpie this computer couldn't connect to failed in Go's words
// only: `Post "http://192.168.1.159:3425/v1/chat/completions": dial tcp
// 192.168.1.159:3425: i/o timeout` reached the agent, the request log and
// a quota card's hover, and nothing said what to change on which computer
// (EKvan on Discord: a WorkBuddy model through a Remote magpie on a mini
// host). The other magpie listens on its own computer only until Share on
// local network is turned on there, and a firewall there, a sleeping
// computer or a new address look the same from here. So a connection that
// wasn't had is told in plain words after Go's own, which stay as they
// are for what reads them (noReplyErr, linkBroke, connFailed): which kind
// of failure it was, and what to check for that kind.
//
// Only a connection never made is told so: one that broke after it was
// made (EOF, a reset) reached the other magpie, and one through a proxy
// that failed is the proxy's.

import (
	"errors"
	"fmt"
	"net"
	"net/url"

	"github.com/yetone/magpie/internal/lazyre"
)

// Unreach is the kind of connection to a Remote magpie that wasn't had.
type Unreach string

const (
	// UnreachRefused: the computer answered that nothing takes the port
	// (magpie not running there, sharing off so it listens on that
	// computer only, or another port).
	UnreachRefused Unreach = "refused"
	// UnreachSilent: nothing answered at all (off or asleep, another
	// address or network, or a firewall that drops the port).
	UnreachSilent Unreach = "silent"
	// UnreachName: the computer's name didn't resolve here.
	UnreachName Unreach = "name"
)

var (
	// dialFailed is a connection never made, as Go's net/http words it
	// ("dial tcp 192.168.1.159:3425: …", "dial tcp: lookup mini.local: …").
	dialFailed = lazyre.New(`\bdial (?:tcp|udp)[46]?(?: |: )`)
	// dialedAt is the address Go dialled, from its words.
	dialedAt = lazyre.New(`\bdial (?:tcp|udp)[46]? (\S+): `)
	// throughProxy is a proxy's failure, never the other magpie's.
	throughProxy = lazyre.New(`proxyconnect |socks connect `)
	reachRefused = lazyre.New(`(?i)connection refused|actively refused|ECONNREFUSED`)
	reachSilent  = lazyre.New(`(?i)i/o timeout|timed out|did not properly respond|no route to host|host is down|network is unreachable|EHOSTUNREACH|ENETUNREACH|ETIMEDOUT`)
	reachName    = lazyre.New(`(?i)no such host|server misbehaving|\blookup \S+|ENOTFOUND|EAI_AGAIN`)
)

// RemoteUnreach is the kind of failure err is when it says a connection
// to a Remote magpie was never made, and "" when it says anything else.
func RemoteUnreach(err error) Unreach {
	if err == nil {
		return ""
	}
	s := err.Error()
	if !dialFailed.MatchString(s) || throughProxy.MatchString(s) {
		var dns *net.DNSError
		if errors.As(err, &dns) && !throughProxy.MatchString(s) {
			return UnreachName
		}
		return ""
	}
	switch {
	case reachName.MatchString(s):
		return UnreachName
	case reachRefused.MatchString(s):
		return UnreachRefused
	case reachSilent.MatchString(s):
		return UnreachSilent
	}
	return ""
}

// remoteHostPort is the host and port a failed connection to p was for:
// the address Go dialled, else the URL asked (an address p moved to, or
// one of its others), else p's own.
func remoteHostPort(p Provider, err error) (host, port string) {
	if m := dialedAt.FindStringSubmatch(err.Error()); m != nil {
		if h, pt, e := net.SplitHostPort(m[1]); e == nil {
			return h, pt
		}
	}
	at := p.Anthropic
	var ue *url.Error
	if errors.As(err, &ue) {
		at = ue.URL
	}
	u, e := url.Parse(at)
	if e != nil || u.Hostname() == "" {
		return "that computer", "its port"
	}
	host, port = u.Hostname(), u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return host, port
}

// RemoteReach is what the GUI is told of a Remote magpie it couldn't
// connect to, to say in the user's language.
type RemoteReach struct {
	Kind Unreach `json:"kind"`
	Host string  `json:"host"`
	Port string  `json:"port"`
}

// RemoteReachOf is err's RemoteReach, nil when p isn't a Remote magpie or
// err isn't a connection never made.
func RemoteReachOf(p Provider, err error) *RemoteReach {
	if !p.IsRemoteMagpie() {
		return nil
	}
	k := RemoteUnreach(err)
	if k == "" {
		return nil
	}
	h, pt := remoteHostPort(p, err)
	return &RemoteReach{Kind: k, Host: h, Port: pt}
}

// RemoteReachHint is what to check when err says p, a Remote magpie,
// couldn't be connected to, and "" otherwise.
func RemoteReachHint(p Provider, err error) string {
	r := RemoteReachOf(p, err)
	if r == nil {
		return ""
	}
	switch r.Kind {
	case UnreachRefused:
		return fmt.Sprintf("nothing on %s takes connections on port %s: check that magpie is running there with Settings › Network and sharing › Share on local network on (while it is off, magpie there listens on that computer only), and the port in this provider's address", r.Host, r.Port)
	case UnreachSilent:
		return fmt.Sprintf("%s didn't answer on port %s: that computer may be off or asleep, at another address now or on another network, or its firewall drops the port (on Windows, allow magpie on private networks and check the network is set to Private); Share on local network must be on there too", r.Host, r.Port)
	case UnreachName:
		return fmt.Sprintf("this computer couldn't find %s on the network: give this provider that computer's IP address, as Share on local network's Address row there shows it", r.Host)
	}
	return ""
}

// WithRemoteReachHint is err with RemoteReachHint after its own words,
// on the same line; err itself when there is no hint. errors.Is and
// errors.As still find what err wraps.
func WithRemoteReachHint(p Provider, err error) error {
	var told *reachHinted
	if errors.As(err, &told) {
		return err
	}
	if h := RemoteReachHint(p, err); h != "" {
		return &reachHinted{err: err, hint: h}
	}
	return err
}

// reachHinted is an error with what to check after its own words.
type reachHinted struct {
	err  error
	hint string
}

func (e *reachHinted) Error() string { return e.err.Error() + "; " + e.hint }
func (e *reachHinted) Unwrap() error { return e.err }
