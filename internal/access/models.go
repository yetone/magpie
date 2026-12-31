package access

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/yetone/magpie/internal/provider"
)

// NoModels is the model list of a key held to no model at all, one for
// MCP servers only (ifitscolorful on X: an MCP gateway's key that can't
// spend the subscriptions), as NoMCP is the MCP list of one for models
// only. It matches no model, so every check of a key's models refuses
// it, and the gateway refuses it every model route besides
// (keySurfaceGuard). A magpie from before it reads it as a model no
// provider has, so the key still reaches none.
const NoModels = "-"

// CleanModels is a key's model list as kept (#882): each pattern trimmed,
// empty and repeated ones dropped. A pattern names a provider and a model,
// "<provider>/<model>", every model of one, "<provider>/*", or a routing
// group, "group/<name>"; NoModels alone holds the key to none, and is
// dropped beside any model.
func CleanModels(in []string) ([]string, error) {
	var out []string
	none := false
	for _, m := range in {
		m = strings.TrimSpace(m)
		if m == NoModels {
			none = true
			continue
		}
		if m == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, m) }) {
			continue
		}
		if len(m) > 300 {
			return nil, errors.New("A key's model is at most 300 characters")
		}
		if IsPattern(m) {
			// refused here, never read as "every model" or as none later
			if _, err := compilePattern(m); err != nil {
				return nil, fmt.Errorf("A key's model pattern %s is not a valid regular expression: %v", m, err)
			}
			out = append(out, m)
			continue
		}
		if !strings.Contains(m, "/") || strings.HasPrefix(m, "/") || strings.HasSuffix(m, "/") {
			return nil, errors.New("A key's model is <provider>/<model>, <provider>/*, or a pattern re:<regular expression>, like openai/gpt-5, anthropic/* or re:^gpt-5: " + m)
		}
		out = append(out, m)
	}
	if len(out) > 500 {
		return nil, errors.New("A key can list at most 500 models")
	}
	if len(out) == 0 && none {
		return []string{NoModels}, nil
	}
	return out, nil
}

// ModelsOff is whether the key is held to no model at all (NoModels):
// a key for MCP servers only. An issued key's Models are folded with its
// issuer's already (identityOf).
func (who Identity) ModelsOff() bool {
	return len(who.Models) == 1 && who.Models[0] == NoModels
}

// MCPOff is whether the key, or the key it was issued under, is held to
// no MCP server at all (NoMCP): a key for models only.
func (who Identity) MCPOff() bool {
	off := func(l []string) bool { return len(l) == 1 && l[0] == NoMCP }
	return off(who.MCP) || who.Issuer != nil && off(who.Issuer.MCP)
}

// HeldModels is the models a key that lists models and accounts may
// use, provider by provider (mayne_wong on X). A provider an account of
// the key's is picked of is the key's on those accounts: every model of
// it, "<provider>/*", unless the models pick some of that provider, which
// then narrow it alone. A model picked of another provider never takes
// it away: before, ticking a Claude account and Devin's swe-2-1 refused
// every Claude model, and with swe-2-1 gone the key listed none. So a key
// that names some accounts and no model may use only those accounts'
// providers' models (Linka on Discord: ticking an account and no model
// narrows the key to that account, never leaves it every model of every
// other provider, #905), and one that lists models and no account is held
// to those alone, as it always was. A regular expression, a routing group
// ("group/…", "auto/…"), or a wildcard before a model's last "/", may name
// any provider's models, so beside one no account adds its provider: the
// key is never wider than its list (falconzyx, #12105: a key given
// auto/claude-opus-5-6 and group/chatgpt, held to a Claude and a Codex
// account, might ask for every model of both). What a group's members are
// now isn't asked: a key would grow the day one is taken out of it. A key
// meant for both lists "<provider>/*" too. An account kept out
// ("<provider>/!<ref>", LeiWang_2000 on X) adds nothing: a key that only
// keeps some out may use every model. A key held to no model (NoModels)
// stays so.
func HeldModels(models, accounts []string) []string {
	if !picksAccounts(accounts) || slices.Equal(models, []string{NoModels}) {
		return models
	}
	out := slices.Clone(models)
	for _, a := range accounts {
		pid, _ := cutEntry(a)
		if pid == "" || Excluded(a) {
			continue
		}
		if len(models) > 0 && (strings.Contains(pid, "\x00") || slices.ContainsFunc(models, func(m string) bool { return narrows(m, pid) })) {
			// the models pick some of the provider, or may; an account
			// group gone (heldToNothing) holds its accounts to none
			continue
		}
		m := pid + "/*"
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, m) }) {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		// no account entry names a provider: held to nothing rather
		// than let off to every model
		return []string{"/"}
	}
	return out
}

// narrows says the model entry m picks some of provider pid's models, or
// may: one of pid's own ("<pid>/…"), a regular expression, a routing group
// (its members are any provider's), or one with a wildcard that pid's
// models may match.
func narrows(m, pid string) bool {
	if IsPattern(m) || groupBeside(m, pid) {
		return true
	}
	own := pid + "/"
	if len(m) >= len(own) && strings.EqualFold(m[:len(own)], own) {
		return true
	}
	star := strings.IndexByte(m, '*')
	if star < 0 {
		return false
	}
	// "office/*-mini" names a Remote magpie's office/codex/gpt-5-mini too
	return strings.LastIndex(m, "/") > star || star <= len(own) && strings.EqualFold(m[:star], own[:star])
}

// groupBeside says the model entry m names routing groups, this magpie's
// or, for the provider of a Remote magpie's own account
// ("<remote>/<provider>"), that magpie's ("<remote>/group/…").
func groupBeside(m, pid string) bool {
	if routingGroupEntry(m) {
		// a provider of the user's own may be named "auto", saved before
		// the id was kept for the groups magpie finds
		head, _, _ := strings.Cut(m, "/")
		return !strings.EqualFold(head, "auto") || provider.AutoRefsOn()
	}
	for {
		remote, under, ok := strings.Cut(pid, "/")
		if !ok || len(m) <= len(remote) || m[len(remote)] != '/' || !strings.EqualFold(m[:len(remote)], remote) {
			return false
		}
		if m, pid = m[len(remote)+1:], under; routingGroupEntry(m) {
			return true
		}
	}
}

// Restricted says the key may use only the models or accounts it lists.
func (who Identity) Restricted() bool { return len(who.Models) > 0 || len(who.Accounts) > 0 }

// Allows says one of ids is among the key's models; any, for a key that
// lists none. An Identity's models are already HeldModels: a key that
// names accounts and no model may use its accounts' providers' models.
func (who Identity) Allows(ids ...string) bool {
	if len(who.Models) == 0 {
		return true
	}
	for _, id := range ids {
		if id != "" && ModelAllowed(who.Models, id) {
			return true
		}
	}
	return false
}

// ModelAllowed says id ("<provider>/<model>") matches one of patterns,
// letter case aside; a "*" in a pattern stands for any run of characters,
// slashes too, and "re:<expression>" is a regular expression
// (PatternPrefix). No patterns allow every model.
func ModelAllowed(patterns []string, id string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if p == NoModels {
			continue // matches no model, "-" itself neither
		}
		if IsPattern(p) {
			if patternMatches(p, id) {
				return true
			}
			continue
		}
		if strings.IndexByte(p, '*') >= 0 {
			if isASCII(p) && isASCII(id) {
				if asciiStarMatchFold(p, id) {
					return true
				}
				continue
			}
			if strings.EqualFold(p, id) || globRe(p).MatchString(id) {
				return true
			}
			continue
		}
		if strings.EqualFold(p, id) {
			return true
		}
	}
	return false
}

// Counts says a limit of the models patterns name counts the model n are the
// ids of: any pattern may match one of its ids, and one that is an id typed
// in full may be another way to write it that nobody lists.
func Counts(patterns []string, n provider.CountedNames) bool {
	if slices.ContainsFunc(n.IDs, func(id string) bool { return ModelAllowed(patterns, id) }) {
		return true
	}
	return slices.ContainsFunc(patterns, func(p string) bool {
		return !IsPattern(p) && !strings.Contains(p, "*") &&
			slices.ContainsFunc(n.Spelled, func(id string) bool { return strings.EqualFold(p, id) })
	})
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiFoldEq(a, b byte) bool {
	if a == b {
		return true
	}
	if a >= 'A' && a <= 'Z' {
		a += 'a' - 'A'
	}
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	return a == b
}

// asciiStarMatchFold matches an ASCII glob pattern ("*" matches any run of
// bytes including '\n', matching compileGlob's "(?is)^...$") case-insensitively.
func asciiStarMatchFold(pat, s string) bool {
	pi, si := 0, 0
	star, match := -1, 0
	for si < len(s) {
		if pi < len(pat) && pat[pi] == '*' {
			star = pi
			match = si
			pi++
		} else if pi < len(pat) && asciiFoldEq(pat[pi], s[si]) {
			pi++
			si++
		} else if star >= 0 {
			match++
			si = match
			pi = star + 1
		} else {
			return false
		}
	}
	for pi < len(pat) && pat[pi] == '*' {
		pi++
	}
	return pi == len(pat)
}

// globs keeps each pattern's expression compiled, as a model list asks
// for every model of it (#1762): a pattern is its expression whatever key
// holds it, so none is ever stale. It is let go of whole past maxGlobs.
var globs struct {
	sync.Mutex
	m map[string]*regexp.Regexp
}

const maxGlobs = 4096

func globRe(p string) *regexp.Regexp {
	globs.Lock()
	re, ok := globs.m[p]
	globs.Unlock()
	if ok {
		return re
	}
	re = compileGlob(p)
	globs.Lock()
	if globs.m == nil || len(globs.m) >= maxGlobs {
		globs.m = map[string]*regexp.Regexp{}
	}
	globs.m[p] = re
	globs.Unlock()
	return re
}

func compileGlob(p string) *regexp.Regexp {
	parts := strings.Split(p, "*")
	for i, s := range parts {
		parts[i] = regexp.QuoteMeta(s)
	}
	return regexp.MustCompile("(?is)^" + strings.Join(parts, ".*") + "$")
}

// PatternPrefix starts a model entry that is a regular expression
// (tsingchao on X): "re:^gpt-5" holds a key to every model whose id has
// that match. Go's RE2 syntax, letter case aside, unanchored (write ^ and $
// to anchor), tried on the whole id "<provider>/<model>" and on the model
// alone, so "re:^gpt-" names GPT models of any provider. It never names a
// routing group ("group/<name>" does that), so a pattern like "re:.*"
// doesn't hand a key every group of the user's own.
const PatternPrefix = "re:"

// IsPattern says the entry is a regular expression (PatternPrefix).
func IsPattern(p string) bool {
	return len(p) >= len(PatternPrefix) && strings.EqualFold(p[:len(PatternPrefix)], PatternPrefix)
}

func compilePattern(p string) (*regexp.Regexp, error) {
	expr := strings.TrimSpace(p[len(PatternPrefix):])
	if expr == "" {
		return nil, errors.New("it is empty")
	}
	return regexp.Compile("(?i)" + expr)
}

var patterns struct {
	sync.Mutex
	m map[string]*regexp.Regexp // nil for one that doesn't compile
}

// patternMatches says id is one the regular expression entry p names. An
// entry that doesn't compile (CleanModels refuses it, so only a file
// edited by hand has one) names no model: it never lets a key off to all.
func patternMatches(p, id string) bool {
	if len(id) >= 6 && strings.EqualFold(id[:6], "group/") {
		return false
	}
	patterns.Lock()
	re, ok := patterns.m[p]
	patterns.Unlock()
	if !ok {
		re, _ = compilePattern(p)
		patterns.Lock()
		if patterns.m == nil || len(patterns.m) >= maxGlobs {
			patterns.m = map[string]*regexp.Regexp{}
		}
		patterns.m[p] = re
		patterns.Unlock()
	}
	if re == nil {
		return false
	}
	if re.MatchString(id) {
		return true
	}
	if _, model, ok := strings.Cut(id, "/"); ok {
		return re.MatchString(model)
	}
	return false
}

// nameable is the models key k may give a name of its own: those a
// request by it may use, with its account groups in their place, as a
// request reads them. None listed is every model.
func nameable(k Key) ([]string, error) {
	accounts, err := expandGroups(k.Accounts, loadGroups)
	if err != nil {
		return nil, err
	}
	return HeldModels(k.Models, accounts), nil
}

// MayName says which models key id may give a name of its own, as
// aliases-key checks a name's model: the Model names editor's picker
// offers those alone (hanzai on Discord). A key not found, or one whose
// account groups can't be read, may name none.
func MayName(id string) func(model string) bool {
	none := func(string) bool { return false }
	mu.Lock()
	keys, err := load()
	mu.Unlock()
	if err != nil {
		return none
	}
	i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == id })
	if i < 0 {
		return none
	}
	held, err := nameable(keys[i])
	if err != nil {
		return none
	}
	return func(model string) bool { return ModelAllowed(held, model) }
}

// MaxAliases is the most model names a key may give.
const MaxAliases = 200

// CleanAliases is a key's model names as kept: each name a key's client
// asks by, mapped to the model it is, "<provider>/<model>" or a routing
// group "group/<name>" (tsingchao on X). A name is one word of at most 120
// characters that is no pattern.
func CleanAliases(in map[string]string) (map[string]string, error) {
	if len(in) > MaxAliases {
		return nil, fmt.Errorf("A key can name at most %d models", MaxAliases)
	}
	out := map[string]string{}
	for name, target := range in {
		name, target = strings.TrimSpace(name), strings.TrimSpace(target)
		if name == "" && target == "" {
			continue
		}
		if name == "" || target == "" {
			return nil, errors.New("A model name needs both the name and the model it stands for")
		}
		if len(name) > 120 || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '*' }) || IsPattern(name) {
			return nil, errors.New("A model name is one word of at most 120 characters, with no * or re: pattern: " + name)
		}
		if !strings.Contains(target, "/") || strings.HasPrefix(target, "/") || strings.HasSuffix(target, "/") || strings.Contains(target, "*") || IsPattern(target) || len(target) > 300 {
			return nil, errors.New("A model name stands for one model, <provider>/<model> like openai/gpt-5: " + target)
		}
		if strings.EqualFold(name, target) {
			return nil, errors.New("A model name must differ from the model: " + name)
		}
		if slices.ContainsFunc(slices.Collect(maps.Keys(out)), func(o string) bool { return strings.EqualFold(o, name) }) {
			return nil, errors.New("A model name is given once: " + name)
		}
		out[name] = target
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// AliasFor is the model a name the key gives stands for, letter case aside.
func (who Identity) AliasFor(name string) (string, bool) {
	for a, t := range who.Aliases {
		if strings.EqualFold(a, name) {
			return t, true
		}
	}
	return "", false
}

// AliasOf is the name the key gives the model id, if it does (case aside).
func (who Identity) AliasOf(id string) (string, bool) {
	for a, t := range who.Aliases {
		if strings.EqualFold(t, id) {
			return a, true
		}
	}
	return "", false
}
