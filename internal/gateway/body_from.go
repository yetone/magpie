package gateway

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// bodyFrom is where a watched request's body comes from, said with no
// address in it, as a 408 for a body still arriving and its held report
// say it (AdamLin on Discord: Codex → a second magpie → Cloudflare Tunnel
// → this one, a 13.9 MB turn at about 2 KB/s, and the 408 said only "from
// the client"). It names the hop to look at: this computer, this network
// or the internet, the forwarding headers a proxy or tunnel added (names
// only: the report is often posted in public), whether another magpie
// sent it and whether it came compressed. Read as the request comes, as
// clientSeen is: decodedBody drops Content-Encoding as it reads (#8560).
type bodyFrom struct {
	where  string   // "this computer", "this network" or "the internet"; "" unknown
	via    []string // the forwardHeaders it carries, by name
	magpie bool     // another magpie sent it (magpieAsks)
	enc    string   // its Content-Encoding, "" for none
}

func bodyFromOf(r *http.Request) bodyFrom {
	f := bodyFrom{magpie: magpieAsks(r), enc: strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))}
	if f.enc == "identity" {
		f.enc = ""
	}
	if a, ok := peerAddr(r); ok && a.IsValid() {
		switch {
		case a.IsLoopback() || a.IsUnspecified() || ownAddr(a):
			f.where = "this computer"
		case PublicIP(net.IP(a.AsSlice())):
			f.where = "the internet"
		default:
			f.where = "this network"
		}
	}
	for _, h := range forwardHeaders {
		if r.Header.Get(h) != "" {
			f.via = append(f.via, h)
		}
	}
	return f
}

// said is f in words: "from this computer through a proxy or tunnel
// (Cf-Connecting-IP, Cf-Ray), sent uncompressed".
func (f bodyFrom) said() string {
	var b strings.Builder
	if f.magpie {
		b.WriteString("sent by another magpie")
	} else {
		b.WriteString("sent")
	}
	if f.where != "" {
		b.WriteString(" from " + f.where)
	}
	if len(f.via) > 0 {
		b.WriteString(" through a proxy or tunnel (" + strings.Join(f.via, ", ") + ")")
	}
	if f.enc == "" {
		b.WriteString(", uncompressed")
	} else {
		b.WriteString(", " + f.enc + "-compressed")
	}
	return b.String()
}

// remoteHint is whether f could be another magpie passing its agents'
// turns on as a key+URL (OpenAI-compatible) provider: uncompressed, not
// sent as a magpie, and from another computer or through a proxy. Added
// as a Remote magpie provider instead, the sending magpie compresses each
// turn against the one before (remote_dict.go), which a slow hop needs
// far more than a longer wait.
func (f bodyFrom) remoteHint() bool {
	return !f.magpie && f.enc == "" && (len(f.via) > 0 || f.where != "" && f.where != "this computer")
}

// remoteHintSay is the 408's advice when remoteHint holds.
const remoteHintSay = " If the client is another magpie, add this magpie to it as a Remote magpie provider rather than an OpenAI-compatible URL: it then sends each turn compressed against the one before."

// bodyPace is how fast n bytes came between first and last (unix
// nanoseconds), and, of a body of said length d, how long the rest would
// take at that pace: "2.0 KB/s, about 1h53m more at that pace". "" when
// it came in under a second, too short to say a pace.
func bodyPace(n, d, first, last int64) string {
	span := time.Duration(last - first)
	if n <= 0 || first == 0 || span < time.Second {
		return ""
	}
	rate := float64(n) / span.Seconds()
	s := byteWord(int64(rate)) + "/s"
	if d > n {
		left := time.Duration(float64(d-n) / rate * float64(time.Second))
		if left >= time.Minute {
			left = left.Round(time.Minute)
		} else {
			left = left.Round(time.Second)
		}
		w := left.String()
		if strings.HasSuffix(w, "m0s") {
			w = strings.TrimSuffix(w, "0s")
		}
		s += fmt.Sprintf(", about %s more at that pace", w)
	}
	return s
}

// bodyStalledSaid is what the 408 of a body that stopped coming for idle
// adds: the hop it came through, how much came and at what pace, and the
// Remote magpie advice where it may apply, as unroutedBodyMsg says them
// for a body still arriving. "" for a request no watch holds.
func bodyStalledSaid(r *http.Request, idle time.Duration) string {
	u := unroutedOf(r.Context())
	if u == nil {
		return ""
	}
	s := fmt.Sprintf(": nothing came for %s (%s; read: %s).", idle, u.from.said(), u.bodySaid())
	if u.from.remoteHint() {
		s += remoteHintSay
	}
	return s
}
