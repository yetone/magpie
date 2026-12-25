package usage

// The words of a call that goes to another computer's magpie (RemoteCall):
// an id can be made of something that isn't told. A client magpie doesn't
// know is called by its gateway key's name (the gateway's unnamedClient),
// a model a local server runs by the file it was loaded from, a model
// asked for on one account by that account, and a provider added by its
// address by that address (usageapi.RemoteDays asks SaysAddress of it).

import (
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

// toldAgent is the agent r is told as: "other", as a client with no name
// is, for one that goes by its key's name, by an address or by an e-mail
// address ("@wsl:" is where an agent runs, codex@wsl:Ubuntu).
func toldAgent(r *Row) string {
	_, at, mail := strings.Cut(r.Agent, "@")
	if keyNamed(r.Agent, r.CallerKeyName) || SaysAddress(r.Agent) || mail && !strings.HasPrefix(at, "wsl:") {
		return "other"
	}
	return r.Agent
}

// ClientWord is s as one word, as a client's name is kept in a record:
// AgentOf reads one back up to a space or a "/", so "Home Assistant" is
// "Home-Assistant"; "#" and "@" too, which other ids are cut at
// (agent@wsl:distro, provider#key).
func ClientWord(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.TrimSpace(s) {
		switch {
		case unicode.IsSpace(c) || c == '/' || c == '\\' || c == '#' || c == '@':
			dash = b.Len() > 0
		case unicode.IsControl(c) || c == '(' || c == ')' || c == ',' || c == ';':
		default:
			if dash {
				b.WriteByte('-')
				dash = false
			}
			b.WriteRune(c)
		}
	}
	n := b.String()
	if utf8.RuneCountInString(n) > 48 {
		n = string([]rune(n)[:48])
	}
	return n
}

// keyNamed: agent is what a client with the key named key is called by it,
// and no agent magpie knows.
func keyNamed(agent, key string) bool {
	return key != "" && strings.EqualFold(agent, ClientWord(key)) && !IsAgent(agent)
}

// toldModel is a model's id without the account it was asked for on
// ("a/m#<account>") and without the folder of one that is a file's path
// ("/Users/me/models/m.gguf", "ollama//srv/m.gguf"): the file's name.
func toldModel(id string) string {
	if i := strings.Index(id, "#"); i > 0 {
		id = id[:i]
	}
	at := 0
	if !isPath(id) {
		i := strings.Index(id, "/")
		if i < 0 || !isPath(id[i+1:]) {
			return id
		}
		at = i + 1
	}
	file := strings.TrimRight(id[at:], `/\`)
	return id[:at] + file[strings.LastIndexAny(file, `/\`)+1:]
}

// isPath: s begins as a file's path does, on any system.
func isPath(s string) bool {
	switch {
	case strings.HasPrefix(s, "/"), strings.HasPrefix(s, "~"), strings.HasPrefix(s, `\\`), strings.HasPrefix(s, "./"), strings.HasPrefix(s, "../"), strings.HasPrefix(s, "file:"):
		return true
	}
	return len(s) > 2 && s[1] == ':' && (s[2] == '\\' || s[2] == '/') && unicode.IsLetter(rune(s[0]))
}

// SaysAddress: a word in s is the address of a computer or a server: a
// URL, an IP address, one with dashes for its dots as a provider's id has
// it too, localhost, or a host's name of three parts or more
// (llm.example.com) or of a home network (nas.local). A vendor's name of
// two parts (Z.ai) isn't one.
func SaysAddress(s string) bool {
	if strings.Contains(s, "://") {
		return true
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '.' && c != '-' && c != ':'
	}) {
		if ip, err := netip.ParseAddr(w); err == nil && (ip.Is4() || strings.Contains(w, "::") || strings.Count(w, ":") == 7) {
			return true
		}
		host, _, _ := strings.Cut(strings.Trim(w, ".-:"), ":") // a port after it
		if host == "localhost" || dashedIP(host) {
			return true
		}
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() {
			return true
		}
		parts := strings.Split(host, ".")
		if last := parts[len(parts)-1]; len(parts) > 1 && len(last) > 1 && strings.IndexFunc(last, unicode.IsDigit) < 0 {
			switch last {
			case "local", "localhost", "lan", "home", "internal", "intranet":
				return true
			}
			if len(parts) > 2 {
				return true
			}
		}
	}
	return false
}

// dashedIP: four numbers a byte holds, with dashes between them, are in s.
func dashedIP(s string) bool {
	run := 0
	for _, p := range strings.Split(s, "-") {
		if ip, err := netip.ParseAddr(p + ".0.0.0"); err != nil || !ip.Is4() {
			run = 0
			continue
		}
		if run++; run == 4 {
			return true
		}
	}
	return false
}
