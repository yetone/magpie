package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// A refusal says which account refused and why: "Codex (amy@example.com)
// is at 99% of a usage window", "Keyed (bob-private) has spent $1.00 of
// the $0.50 spend cap". The user reads that and knows what to do. The
// holder of a gateway key held to a budget, to some models or to some
// accounts was given models to use, and read there, from another computer
// too, the e-mails the user signed in with and the names they gave their
// keys, which a pin's 404 (pin_scope.go), the quotas (#2216) and the usage
// page (#1981) already keep from them.
//
// Refusals are written in dozens of places, so none of them keeps a name
// back itself: what a held key's holder is sent passes here, where every
// reply passes (routingUntold), and the names it may not be told are taken
// out. It may be told the accounts its own list names, and with Quotas on
// those its quotas name. The user's own agents and a key held to nothing
// read every name, as before.
type hiddenNames struct {
	r    *http.Request
	once sync.Once
	mu   sync.Mutex
	list []hiddenName
	pin  string
}

type hiddenName struct {
	name string
	said string   // what is written for it; "" leaves it as it is
	of   []string // the names of the providers it is an account or a key of
}

type hiddenNamesKey struct{}

// refusalMost is how much of a refusal is held to be read whole; past it
// each write is read by itself.
const refusalMost = 1 << 20

// untoldNames is r with the names its caller isn't told, nil for a caller
// told them all.
func untoldNames(r *http.Request) (*http.Request, *hiddenNames) {
	if !heldKey(access.Caller(r.Context())) {
		return r, nil
	}
	h := &hiddenNames{pin: strings.TrimSpace(r.Header.Get(AccountHeader))}
	r = r.WithContext(context.WithValue(r.Context(), hiddenNamesKey{}, h))
	h.r = r
	return r, h
}

// untoldIn is ctx's request's hidden names, nil when its caller is told
// them all.
func untoldIn(ctx context.Context) *hiddenNames {
	h, _ := ctx.Value(hiddenNamesKey{}).(*hiddenNames)
	return h
}

// namesUntold is the same found from the reply being written, through the
// writers around it: each unwraps, or says what is beneath it.
func namesUntold(w http.ResponseWriter) *hiddenNames {
	for range 64 {
		switch x := w.(type) {
		case *untoldWriter:
			return x.names
		case interface{ Unwrap() http.ResponseWriter }:
			w = x.Unwrap()
		case interface{ under() http.ResponseWriter }:
			w = x.under()
		default:
			return nil
		}
	}
	return nil
}

// hideName keeps the name of the account or key id rests by out of what
// ctx's caller is told. It is for one that may be signed in no more, or
// taken off its provider, which no list of accounts names.
func hideName(ctx context.Context, id string) {
	h := untoldIn(ctx)
	if h == nil || id == "" {
		return
	}
	pid, user, kid, _ := provider.RestParts(id)
	of := pid
	if p, err := provider.Find(pid); err == nil {
		of = p.Name
	}
	who := access.Caller(ctx).BeforeAgent()
	if kid != "" && !listsAccount(who, pid, kid) {
		h.hide(provider.KeyShownOf(pid, kid, ""), of, true)
	}
	if user == "" {
		return
	}
	if ref, err := provider.ResolveAccount(pid, user); err == nil {
		if rp, rid, _ := strings.Cut(ref, "/"); listsAccount(who, rp, rid) {
			return
		}
	}
	h.hide(user, of, false)
	h.hide(provider.AccountShownOf(pid, user), of, false)
}

// listsAccount says who's own list names the account or key: not merely
// allows it, as a list naming none of a provider's accounts does.
func listsAccount(who access.Identity, pid, id string) bool {
	return slices.ContainsFunc(who.Accounts, func(a string) bool { return strings.EqualFold(a, pid+"/"+id) })
}

// load reads the user's accounts and keys once, when a refusal is first
// written: a request that is answered asks nothing here.
func (h *hiddenNames) load() {
	h.once.Do(func() {
		who := access.Caller(h.r.Context()).BeforeAgent()
		scope := pinScopeOf(h.r)
		for _, p := range provider.All() {
			for _, a := range p.AccountIDs() {
				kind, names := "key", []string{a.User}
				if !a.Key {
					kind, names = "account", append(names, p.AccountShown(a.User))
				}
				told := listsAccount(who, p.ID, a.ID) ||
					scope.told(Weighed{Provider: p.ID, Name: p.Name, Who: a.User, User: a.User, Kind: kind})
				for _, n := range names {
					if told {
						h.keep(n)
					} else {
						h.hide(n, p.Name, a.Key)
					}
				}
			}
		}
	})
}

// keep leaves name as it is wherever it stands: one account may be told
// and another of the same name not, and the name says nothing new then.
func (h *hiddenNames) keep(name string) { h.add(hiddenName{name: name}) }

func (h *hiddenNames) hide(name, of string, key bool) {
	said := "name not shown"
	switch {
	case strings.Contains(name, "@"):
		said = "e-mail not shown"
	case key && strings.Contains(name, "…"):
		said = "key not shown"
	}
	h.add(hiddenName{name: name, said: said, of: []string{of}})
	if strings.Contains(name, "@") {
		// as a URL in a dial's error spells it
		h.add(hiddenName{name: url.QueryEscape(name), said: said, of: []string{of}})
	}
}

func (h *hiddenNames) add(n hiddenName) {
	n.name = strings.TrimSpace(n.name)
	if strings.Trim(n.name, "•*… ") == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.list {
		x := &h.list[i]
		if !strings.EqualFold(x.name, n.name) {
			continue
		}
		if n.said == "" || x.said == "" {
			x.said, x.of = "", nil
			return
		}
		if x.name == n.name {
			for _, of := range n.of {
				if !slices.Contains(x.of, of) {
					x.of = append(x.of, of)
				}
			}
			return
		}
	}
	h.list = append(h.list, n)
}

// names are those to look for, the longest first: "jim-bob@example.com"
// is one name, not "jim-" and another's.
func (h *hiddenNames) names() []hiddenName {
	h.load()
	h.mu.Lock()
	defer h.mu.Unlock()
	out := slices.Clone(h.list)
	slices.SortStableFunc(out, func(a, b hiddenName) int { return len(b.name) - len(a.name) })
	return out
}

// text is s without the names its reader isn't told.
//
// An e-mail, a masked key and a phone number are taken out wherever they
// stand. A name the user made up may be any word ("work", "gpt-5"), and
// one that is also in the caller's own request or in a sentence about
// something else has to stay, so it is taken out where magpie writes an
// account's name (nameStands). A name the caller sent itself, to pin the
// request to it, is quoted back to it as it wrote it: taken out it would
// say that the account exists.
func (h *hiddenNames) text(s string) string {
	if h == nil || s == "" {
		return s
	}
	type span struct {
		from, to int
		said     string
	}
	var spans []span
	var taken []bool
	low := asciiLower(s)
	for _, n := range h.names() {
		any := nameAnywhere(n.name)
		in, name := s, n.name
		if any {
			in, name = low, asciiLower(n.name)
		}
		for at := 0; ; {
			i := strings.Index(in[at:], name)
			if i < 0 {
				break
			}
			i += at
			j := i + len(name)
			at = i + 1
			if !wordEdge(s, i, j) || taken != nil && (taken[i] || taken[j-1]) {
				continue
			}
			if n.said != "" && !any && !nameStands(s[:i], s[j:], n.of) {
				continue
			}
			said := n.said
			if h.pin != "" && strings.EqualFold(h.pin, s[i:j]) && inQuotes(s[:i], s[j:]) {
				said = ""
			}
			if taken == nil {
				taken = make([]bool, len(s))
			}
			for k := i; k < j; k++ {
				taken[k] = true
			}
			at = j
			if said == "" {
				continue
			}
			if !strings.HasSuffix(s[:i], "(") || !strings.HasPrefix(s[j:], ")") {
				said = "(" + said + ")"
			}
			spans = append(spans, span{i, j, said})
		}
	}
	if len(spans) == 0 {
		return s
	}
	slices.SortFunc(spans, func(a, b span) int { return a.from - b.from })
	var b strings.Builder
	at := 0
	for _, x := range spans {
		b.WriteString(s[at:x.from])
		b.WriteString(x.said)
		at = x.to
	}
	b.WriteString(s[at:])
	return b.String()
}

// body is a refusal's whole body without those names. In JSON each string
// is read as what it says, so a name next to an escape, or written with
// one, is found too; the rest of it goes as it was written.
func (h *hiddenNames) body(b []byte) []byte {
	if h == nil || len(b) == 0 {
		return b
	}
	if !jsonCheck(b) {
		if s := string(b); h.text(s) != s {
			return []byte(h.text(s))
		}
		return b
	}
	var out []byte
	at := 0
	for i := 0; i < len(b); i++ {
		if b[i] != '"' {
			continue
		}
		j := i + 1
		for j < len(b) && b[j] != '"' {
			if b[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(b) {
			break
		}
		var s string
		if json.Unmarshal(b[i:j+1], &s) == nil {
			if t := h.text(s); t != s {
				out = append(out, b[at:i]...)
				out = appendJSONString(out, t)
				at = j + 1
			}
		}
		i = j
	}
	if at == 0 {
		return b
	}
	return append(out, b[at:]...)
}

// nameAnywhere says name can be nothing but someone's: an e-mail, a
// masked key or number, a phone number.
func nameAnywhere(name string) bool {
	if i := max(strings.IndexByte(name, '@'), strings.Index(name, "%40")); i > 0 && i < len(name)-1 {
		return true
	}
	digits, letters := 0, 0
	for _, c := range name {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '+' || c == '-' || c == ' ' || c == '(' || c == ')' || c == '*' || c == '•' || c == '…':
		default:
			letters++
		}
	}
	if strings.Contains(name, "…") || strings.Contains(name, "**") || strings.Contains(name, "••") {
		return digits+letters >= 4
	}
	return digits >= 7 && letters == 0
}

// nameStands says an account's or a key's name stands between before and
// after, in the words magpie's refusals put round one. of are the names
// of the providers it is of: "Keyed bob-private, Keyed amy-private".
func nameStands(before, after string, of []string) bool {
	if strings.HasSuffix(before, "(") && strings.HasPrefix(after, ")") {
		return true
	}
	for _, f := range [...][2]string{
		{"account ", ": "},
		{"sign in to ", " again"},
		{"turn ", " on again"},
		{"switch ", " on again"},
		{"model count on ", "'s row"},
		{"", " is no longer signed in to magpie"},
		{"sealed by ", ", and only"},
		{"Add ", " to the key"},
		{"", ", of the same subscription"},
	} {
		if strings.HasSuffix(before, f[0]) && strings.HasPrefix(after, f[1]) {
			return true
		}
	}
	if after != "" && strings.IndexByte(",.;:)", after[0]) < 0 {
		return false
	}
	return slices.ContainsFunc(of, func(p string) bool { return p != "" && strings.HasSuffix(before, p+" ") })
}

// inQuotes says what stands between before and after is in quotes, those of
// a JSON string's inside as well.
func inQuotes(before, after string) bool {
	return strings.HasSuffix(before, `"`) && (strings.HasPrefix(after, `"`) || strings.HasPrefix(after, `\"`))
}

// wordEdge says s[i:j] is no part of a longer word of ASCII letters and
// digits. Chinese is written up to a name with no space, and an escape's
// own letters ("\n", "\u003c") are no part of one.
func wordEdge(s string, i, j int) bool {
	word := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	if j < len(s) && word(s[j]) && word(s[j-1]) {
		return false
	}
	if i == 0 || !word(s[i-1]) || !word(s[i]) {
		return true
	}
	return i >= 2 && s[i-2] == '\\' && strings.IndexByte("nrtbf", s[i-1]) >= 0 ||
		i >= 6 && s[i-6] == '\\' && s[i-5] == 'u'
}

// asciiLower is s with its ASCII letters in lower case, every byte where
// it was.
func asciiLower(s string) string {
	if !strings.ContainsFunc(s, func(c rune) bool { return c >= 'A' && c <= 'Z' }) {
		return s
	}
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// rpcSaid is an answer of magpie's own MCP servers without those names
// when it is a refusal: it goes out with a 200, its words in the tool's
// result.
func (h *hiddenNames) rpcSaid(reply map[string]any) any {
	if h == nil {
		return reply
	}
	b, err := json.Marshal(reply)
	if err != nil || reply["error"] == nil && !bytes.Contains(b, []byte(`"isError":true`)) {
		return reply
	}
	return json.RawMessage(h.body(b))
}
