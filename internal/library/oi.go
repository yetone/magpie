package library

// oi (egoist/oi) reads its user-wide MCP servers from mcp.json in its
// config folder ($XDG_CONFIG_HOME/oi, else ~/.config/oi), the "servers"
// object, else "mcpServers" (src/plane/mcp.zig loadConfig, docs/mcp.md).
// It reads the whole file strictly: a server it can't take stops every
// server of the file, so magpie writes only those it takes. A name is
// letters, digits and - (addServer); a remote server is https, plain http
// on this computer alone, and never SSE; and a command's env or a remote
// server's headers hold no credential written out: one that looks like
// a credential, by its name or value, is refused (parseRefs,
// secrets.isSecretName, secrets.looksLikeSecretValue), and is given as
// {"env": NAME} instead, with an optional "prefix" such as "Bearer ".
// Read at egoist/oi 83bb6e91.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// oiServerName is a server name oi takes.
var oiServerName = lazyre.New(`^[A-Za-z0-9-]+$`)

var (
	errOiName = errors.New("oi takes a server name of letters, digits and - only, and a name it can't take stops every server in its mcp.json")
	errOiHTTP = errors.New("oi reaches a remote server over https only, plain http on this computer alone")
)

// oiTail is a value whose one reference is at its end, after a prefix.
var oiTail = lazyre.New(`^(.*)\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

// oiSplit is a value oi can read as a reference: its prefix and the
// variable, or "" for the variable when it isn't one.
func oiSplit(v string) (prefix, name string) {
	m := oiTail.FindStringSubmatch(v)
	if m == nil || envRef.MatchString(m[1]) {
		return "", ""
	}
	return m[1], m[2]
}

// oiRef is the variable a value oi can read as a reference names, or "".
func oiRef(v string) string { _, n := oiSplit(v); return n }

// oiRefs is m as oi's entry has it, each reference as {"env": NAME}
// with the text before it as its prefix.
func oiRefs(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		p, n := oiSplit(v)
		if n == "" {
			out[k] = v
			continue
		}
		r := ordered{{"env", n}}
		if p != "" {
			r = append(r, kv{"prefix", p})
		}
		out[k] = r
	}
	return out
}

// oiUnrefs is an oi entry's headers or env with each {"env": NAME} read
// back as ${NAME}; false when one is a keychain item or anything else
// magpie can't hold as a value.
func oiUnrefs(v any) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return v, true
	}
	out := make(map[string]any, len(m))
	for k, x := range m {
		r, ok := x.(map[string]any)
		if !ok {
			out[k] = x
			continue
		}
		n, _ := r["env"].(string)
		if n == "" {
			return nil, false
		}
		p, _ := r["prefix"].(string)
		out[k] = p + "${" + n + "}"
	}
	return out, true
}

// oiTakes says why oi can't be given s, or nil when it can.
func oiTakes(s *Server) error {
	if s.Name != "" && !oiServerName.MatchString(s.Name) {
		return errOiName
	}
	vals := s.Env
	if s.Remote() {
		vals = s.Headers
		// a server with no URL is the page's probe of whether oi takes a
		// remote server at all (noRemote, the router's entry), which it
		// does: judged as an http URL that isn't loopback, every remote
		// server was greyed for oi (CNSA0422 on X)
		if s.URL != "" && !oiURL(s.URL) {
			return errOiHTTP
		}
	}
	for _, k := range slices.Sorted(maps.Keys(vals)) {
		v := vals[k]
		if envRef.MatchString(v) {
			continue
		}
		if oiSecretName(k) || oiSecretValue(v) || oiAuthValue(v) {
			return fmt.Errorf("oi refuses a credential written out in its mcp.json (%s), and every server with it: give %s as ${NAME}, a variable of your environment, to give the server to oi", k, k)
		}
	}
	return nil
}

// oiURL is whether oi reaches a server at u: https, or http to this
// computer (isLoopbackUrl: localhost, 127.0.0.0/8 and [::1]).
func oiURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "https":
		return true
	case "http":
		h := p.Hostname()
		if strings.EqualFold(h, "localhost") {
			return true
		}
		ip := net.ParseIP(h)
		return ip != nil && (ip.Equal(net.IPv6loopback) || ip.To4() != nil && ip.To4()[0] == 127)
	}
	return false
}

// oiSecretName is secrets.isSecretName: a name with any of these in it.
func oiSecretName(k string) bool {
	up := strings.ToUpper(k)
	for _, m := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "AUTH", "COOKIE", "SESSION"} {
		if strings.Contains(up, m) {
			return true
		}
	}
	return false
}

// oiSecretValue is secrets.looksLikeSecretValue: a known token's prefix,
// or 32 or more characters of mixed case and digits with no space or
// slash.
func oiSecretValue(v string) bool {
	for _, p := range []string{"sk-", "sk_", "ghp_", "gho_", "ghs_", "github_pat_", "xox", "AKIA", "glpat-", "AIza", "eyJ"} {
		if strings.HasPrefix(v, p) && len(v) >= 16 {
			return true
		}
	}
	if len(v) < 32 || strings.ContainsAny(v, " /\\") {
		return false
	}
	var lower, upper, digit bool
	for _, c := range v {
		switch {
		case c >= 'a' && c <= 'z':
			lower = true
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= '0' && c <= '9':
			digit = true
		}
	}
	return lower && upper && digit
}

// oiAuthValue is looksLikeAuthValue: Bearer and Basic are credentials
// whatever the header's name.
func oiAuthValue(v string) bool {
	l := strings.ToLower(v)
	return strings.HasPrefix(l, "bearer ") || strings.HasPrefix(l, "basic ")
}

// oiMCPKey is the object magpie keeps oi's servers under in path: "" for
// the format's servers, or mcpServers in a file that has those and no
// servers, which oi would read in their place.
func oiMCPKey(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return ""
	}
	if _, ok := top["servers"]; ok {
		return ""
	}
	var m map[string]json.RawMessage
	if raw, ok := top["mcpServers"]; ok && json.Unmarshal(raw, &m) == nil && m != nil {
		return "mcpServers"
	}
	return ""
}
