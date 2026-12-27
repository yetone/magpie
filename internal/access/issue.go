package access

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp/syntax"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// Short-lived keys (xazaj on X, moving off an enterprise LLM gateway: an
// orchestrator gives each sandboxed agent a key of its own that stops
// working by itself). A key may expire (Key.Expires), and an issued one
// may be issued under another key (Key.Issuer), which bounds it: it is
// refused once its issuer is removed, turned off or expired, it uses only
// what its issuer may use (foldIssuer, at every authentication, so a
// change to the issuer reaches its keys at once), and what it spends
// counts against its issuer's limits too (budget, Identity.Issuer).

// MinTTL and MaxTTL bound how long an issued key lives.
const (
	MinTTL = time.Minute
	MaxTTL = 30 * 24 * time.Hour
)

// expiredKept is how long an expired key stays in the store after it
// expires, so a client still sending it is told it expired rather than
// that magpie doesn't know it; Prune removes it after that.
const expiredKept = time.Hour

// Refused is why Check turned away a key it knows: expired, or bounded by
// an issuer that no longer lets it in. The gateway says it with a 401 on
// every route, from this computer too.
type Refused struct{ Why string }

func (r *Refused) Error() string { return r.Why }

// errUnknown: the secret is no enabled key, or the store can't be read.
var errUnknown = errors.New("not an enabled gateway key")

// expired: k has an expiry and it has come.
func (k Key) expired(now time.Time) bool { return !k.Expires.IsZero() && !now.Before(k.Expires) }

// Issue is what IssueKey makes.
type Issue struct {
	Name string
	TTL  time.Duration
	// Models and Accounts hold the key as Key's do; with an issuer, each
	// must be one the issuer may use, and none takes the issuer's.
	Models   []string
	Accounts []string
	// Tokens and Cost cap what the key may spend over its whole life.
	Tokens   int64
	Cost     float64
	ReadOnly bool
	// Issuer is the id of the key it is issued under; "" for one the
	// user issues themselves (the command line, or loopback with no key).
	Issuer string
}

// Issued is a key IssueKey made, its secret told once.
type Issued struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Key      string    `json:"key"`
	Expires  time.Time `json:"expires"`
	Issuer   string    `json:"issuer,omitempty"`
	Models   []string  `json:"models,omitempty"`
	Accounts []string  `json:"accounts,omitempty"`
	Limit    *Limit    `json:"limit,omitempty"`
	ReadOnly bool      `json:"readOnly,omitempty"`
}

// IssueKey makes a short-lived key. It never outlives its issuer, nor
// is let use a model or account its issuer may not.
func IssueKey(in Issue) (Issued, error) {
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil {
		return Issued{}, err
	}
	now := Now().Round(0)
	keys, _ = prune(keys, now)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Issued " + now.Format("2006-01-02 15:04")
	}
	if utf8.RuneCountInString(name) > 120 {
		return Issued{}, errors.New("Use a name between 1 and 120 characters")
	}
	if in.TTL < MinTTL || in.TTL > MaxTTL {
		return Issued{}, fmt.Errorf("An issued key lives from %s to %d days: give a ttl such as 1h", MinTTL, int(MaxTTL.Hours()/24))
	}
	expires := now.Add(in.TTL)
	models, err := CleanModels(in.Models)
	if err != nil {
		return Issued{}, err
	}
	if slices.ContainsFunc(models, IsPattern) {
		return Issued{}, errors.New("An issued key's models are named one by one or with *: a re: pattern is for the keys you make yourself")
	}
	var accounts []string
	if len(in.Accounts) > 0 {
		if accounts, err = CleanAccounts(in.Accounts); err != nil {
			return Issued{}, err
		}
	}
	readOnly, issuerSum := in.ReadOnly, ""
	if in.Issuer != "" {
		i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == in.Issuer })
		if i < 0 || keys[i].Off || keys[i].Secret == "" || keys[i].expired(now) {
			return Issued{}, errors.New("The key issuing is no longer an enabled gateway key")
		}
		p := keys[i]
		if !p.Issues || p.Issuer != "" {
			return Issued{}, errors.New("This gateway key can't issue keys: turn it on with magpie gateway-key issuer <id> on")
		}
		if !p.Expires.IsZero() && expires.After(p.Expires) {
			expires = p.Expires // never outlives its issuer
		}
		// the groups either names, as they are now (LeiWang_2000 on X)
		pAccounts, err := expandGroups(p.Accounts, loadGroups)
		if err != nil {
			return Issued{}, err
		}
		mine, err := expandGroups(accounts, loadGroups)
		if err != nil {
			return Issued{}, err
		}
		held := HeldModels(p.Models, pAccounts)
		for _, m := range models {
			if !covered(held, m) {
				return Issued{}, fmt.Errorf("The key issuing may not use %s, so the key it issues can't either", m)
			}
		}
		for _, a := range mine {
			if a == heldToNothing {
				continue // asks for nothing
			}
			if !(Identity{Accounts: pAccounts}).allowsEntry(a) {
				return Issued{}, fmt.Errorf("The key issuing may not use the account %s, so the key it issues can't either", a)
			}
		}
		readOnly, issuerSum = readOnly || p.ReadOnly, secretSum(p.Secret)
	}
	if in.Tokens < 0 || in.Cost < 0 || math.IsNaN(in.Cost) || math.IsInf(in.Cost, 0) {
		return Issued{}, errors.New("A limit can't be negative")
	}
	var lim *Limit
	if in.Tokens > 0 || in.Cost > 0 {
		// one cycle as long as the key's life, from now: a cap on all it spends
		hours := int(math.Ceil(expires.Sub(now).Hours()))
		if lim, err = (&Limit{Period: "hours", Hours: max(hours, 1), Tokens: in.Tokens, Cost: in.Cost}).Valid(); err != nil {
			return Issued{}, err
		}
		lim.Since = now
	}
	id, err := random(12)
	if err != nil {
		return Issued{}, err
	}
	token, err := random(24)
	if err != nil {
		return Issued{}, err
	}
	k := Key{ID: id, Name: name, Secret: Prefix + token, Limit: lim, Models: models, Accounts: accounts,
		ReadOnly: readOnly, Expires: expires, Issuer: in.Issuer, IssuerSum: issuerSum}
	keys = append(keys, k)
	if err := save(keys); err != nil {
		return Issued{}, err
	}
	return Issued{ID: k.ID, Name: k.Name, Key: k.Secret, Expires: k.Expires, Issuer: k.Issuer, Models: models, Accounts: accounts, Limit: lim, ReadOnly: readOnly}, nil
}

// secretSum tells one value of an issuer's secret from another in the keys
// issued under it (Key.IssuerSum). It is not the sha256 a key is proven by
// (ProveSecret).
func secretSum(secret string) string {
	sum := sha256.Sum256([]byte("magpie issuer\x00" + secret))
	return hex.EncodeToString(sum[:12])
}

// endIssued is called before issuer's secret is changed: the keys issued
// under it by a magpie that didn't yet write down which value they were
// issued under are marked with the one it has now, so they end with it as
// the others do.
func endIssued(keys []Key, issuer Key) {
	for i := range keys {
		if keys[i].Issuer == issuer.ID && issuer.ID != "" && keys[i].IssuerSum == "" {
			keys[i].IssuerSum = secretSum(issuer.Secret)
		}
	}
}

// RevokeIssued removes the issued key id. by is the key asking: it may
// remove only a key issued under it; "" is the user, who may remove any
// issued key (a key of their own they remove with remove-key).
func RevokeIssued(id, by string) error {
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == id })
	if i < 0 || keys[i].Expires.IsZero() || (by != "" && keys[i].Issuer != by) {
		return errors.New("Key not found")
	}
	return save(slices.Delete(keys, i, i+1))
}

// IssuedBy lists the keys issued under the key by ("" for those the user
// issued themselves), without their secrets.
func IssuedBy(by string) ([]Key, error) {
	keys, err := List()
	if err != nil {
		return nil, err
	}
	var out []Key
	for _, k := range keys {
		if !k.Expires.IsZero() && k.Issuer == by {
			out = append(out, k)
		}
	}
	return out, nil
}

// Prune removes the keys that expired over expiredKept ago and those
// issued under a key no longer in the store, and says how many.
func Prune() (int, error) {
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil {
		return 0, err
	}
	kept, n := prune(keys, Now())
	if n == 0 {
		return 0, nil
	}
	return n, save(kept)
}

func prune(keys []Key, now time.Time) ([]Key, int) {
	ids := map[string]bool{}
	for _, k := range keys {
		ids[k.ID] = true
	}
	kept := slices.DeleteFunc(slices.Clone(keys), func(k Key) bool {
		return k.expired(now.Add(-expiredKept)) || (k.Issuer != "" && !ids[k.Issuer])
	})
	return kept, len(keys) - len(kept)
}

// Check is Authenticate with why a key it knows is turned away: a
// *Refused for one expired or whose issuer no longer lets it in.
func Check(secret string) (Identity, error) {
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil || secret == "" {
		return Identity{}, errUnknown
	}
	i := slices.IndexFunc(keys, func(k Key) bool { return subtle.ConstantTimeCompare([]byte(secret), []byte(k.Secret)) == 1 })
	if i < 0 {
		if k, ok := unmovedLANKey(keys); ok && subtle.ConstantTimeCompare([]byte(secret), []byte(k.Secret)) == 1 {
			// sum as Check gives the same key once migrated, so the
			// caller's identity is one before and after
			return Identity{KeyID: k.ID, KeyName: k.Name, Default: true, sum: sha256.Sum256([]byte(k.Secret))}, nil
		}
		return Identity{}, errUnknown
	}
	k := keys[i]
	if k.Off {
		return Identity{}, errUnknown
	}
	now := Now()
	if k.expired(now) {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q expired at %s: ask for a new one", k.Name, k.Expires.UTC().Format(time.RFC3339))}
	}
	who, err := identityOf(k, keys, now)
	who.sum = sha256.Sum256([]byte(k.Secret))
	return who, err
}

// Current: who, a key Check took earlier, is still one it takes now, by
// the same secret: not turned off, removed, expired, rotated, nor
// bounded by an issuer that no longer lets it in. A connection a key
// opened (Magpie Browser's WebSocket) is closed once it isn't. false
// for no key, and when the store can't be read.
func Current(who Identity) bool {
	_, ok := Lately(who)
	return ok
}

// Lately is who as its key is set now, for a connection that outlives the
// request it came with; not ok where Current is false.
func Lately(who Identity) (Identity, bool) {
	if who.KeyID == "" {
		return Identity{}, false
	}
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil {
		return Identity{}, false
	}
	i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == who.KeyID })
	if i < 0 {
		if k, ok := unmovedLANKey(keys); ok && k.ID == who.KeyID && sha256.Sum256([]byte(k.Secret)) == who.sum {
			return Identity{KeyID: k.ID, KeyName: k.Name, Default: true, sum: who.sum}, true
		}
		return Identity{}, false
	}
	k := keys[i]
	if k.Off || k.Secret == "" || k.expired(Now()) || sha256.Sum256([]byte(k.Secret)) != who.sum {
		return Identity{}, false
	}
	now, err := identityOf(k, keys, Now())
	now.sum = who.sum
	return now, err == nil
}

// ErrNoKey: there is no gateway key with that id.
var ErrNoKey = errors.New("Key not found")

// ScopeBrowser holds the key id to connecting the Magpie Browser
// extension alone (Key.Browser), read-only for a magpie from before
// that, and unable to issue keys. It is for the key a magpie from before
// the scope made for the extension (gui's browserKey), which could use
// every model and was written into a zip in Downloads: the extension
// goes on connecting with it, and the copy in the zip loses the rest.
// The sharing key, which magpie gives its own agents, is never scoped.
func ScopeBrowser(id string) error {
	mu.Lock()
	defer mu.Unlock()
	keys, err := load()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == id })
	if i < 0 {
		return ErrNoKey
	}
	k := &keys[i]
	if k.LAN || k.ID == settings.Ref().LANKeyID {
		return errors.New("The sharing key is given to magpie's own agents, so it can't be held to Magpie Browser")
	}
	if k.Browser && k.ReadOnly && !k.Issues {
		return nil
	}
	k.Browser, k.ReadOnly, k.Issues = true, true, false
	return save(keys)
}

// identityOf is who k is, folded into its issuer when it has one.
func identityOf(k Key, keys []Key, now time.Time) (Identity, error) {
	// the account groups the key names, as they are now (LeiWang_2000
	// on X): read once, for the key and its issuer
	var groups []AccountGroup
	var groupsErr error
	groupsRead := false
	readGroups := func() ([]AccountGroup, error) {
		if !groupsRead {
			groups, groupsErr = loadGroups()
			groupsRead = true
		}
		return groups, groupsErr
	}
	accounts, err := expandGroups(k.Accounts, readGroups)
	if err != nil {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q names an account group, and magpie can't read its account groups now: %v", k.Name, err)}
	}
	k.Accounts = accounts
	efforts, err := effortsOf(k)
	if err != nil {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q is held to thinking levels magpie can't read: %v", k.Name, err)}
	}
	who := Identity{KeyID: k.ID, KeyName: k.Name, Limit: k.Limit, More: k.More, Models: HeldModels(k.Models, k.Accounts), Aliases: k.Aliases, AccountModels: len(k.Models) == 0 && picksAccounts(k.Accounts), Accounts: k.Accounts, MCP: k.MCP, Quotas: k.Quotas, ReadOnly: k.ReadOnly, Browser: k.Browser, Admin: adminOf(k), Memory: memoryOf(k), Library: libraryOf(k), Usage: usageOf(k), Kinds: k.Kinds, Expires: k.Expires, Issues: k.Issues && k.Issuer == "" && !k.Browser, MaxConcurrency: k.MaxConcurrency, NoQueue: k.NoQueue, MaxSessions: k.MaxSessions, SkydiveMinutes: k.SkydiveMinutes, ServiceTier: k.ServiceTier, Efforts: efforts, Redact: k.Redact, Routing: k.Routing}
	// the default key as Default tells it: marked LAN, or the id the
	// settings name (settings read only for an unmarked key)
	who.Default = k.LAN || (k.ID != "" && settings.Ref().LANKeyID == k.ID)
	if who.Default {
		who.Admin, who.Memory, who.Library, who.Usage, who.Kinds = "", false, "", false, false
	}
	if k.Issuer == "" {
		return who, nil
	}
	j := slices.IndexFunc(keys, func(p Key) bool { return p.ID == k.Issuer })
	if j < 0 || keys[j].Off || keys[j].Secret == "" || keys[j].expired(now) {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q was issued under a key that is no longer enabled, so it no longer works", k.Name)}
	}
	p := keys[j]
	// a key is rotated because its old value got out: what that value
	// issued ends with it, or its holder would go on for up to MaxTTL
	if k.IssuerSum != "" && k.IssuerSum != secretSum(p.Secret) {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q was issued under a key that has been rotated since, so it no longer works: ask for a new one", k.Name)}
	}
	if p.Accounts, err = expandGroups(p.Accounts, readGroups); err != nil {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q was issued under a key that names an account group, and magpie can't read its account groups now: %v", k.Name, err)}
	}
	pModels := HeldModels(p.Models, p.Accounts)
	who.AccountModels = len(k.Models) == 0 && len(p.Models) == 0 && (picksAccounts(k.Accounts) || picksAccounts(p.Accounts))
	switch {
	case who.ModelsOff() || slices.Equal(pModels, []string{NoModels}):
		// no model, either's: none of the two's
		who.Models, who.AccountModels = []string{NoModels}, false
	case len(pModels) > 0:
		if who.Models = foldModels(who.Models, pModels); len(who.Models) == 0 {
			return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q may use none of its models now: the key it was issued under no longer lets it", k.Name)}
		}
	}
	who.Accounts = foldAccounts(who.Accounts, p.Accounts)
	who.ReadOnly = who.ReadOnly || p.ReadOnly
	who.Browser = who.Browser || p.Browser
	who.Quotas = who.Quotas && p.Quotas
	// masking an issuer holds on holds for what it issued; off is the key's own
	if p.Redact == RedactOn {
		who.Redact = RedactOn
	}
	if who.Routing == "" {
		who.Routing = p.Routing
	}
	who.ServiceTier = tierWithin(who.ServiceTier, p.ServiceTier)
	held, err := effortsOf(p)
	if err != nil {
		return Identity{}, &Refused{Why: fmt.Sprintf("the gateway key %q was issued under a key that is held to thinking levels magpie can't read: %v", k.Name, err)}
	}
	who.Efforts = who.Efforts.Within(held)
	if !p.Expires.IsZero() && (who.Expires.IsZero() || p.Expires.Before(who.Expires)) {
		who.Expires = p.Expires
	}
	who.Issuer = &Identity{KeyID: p.ID, KeyName: p.Name, Limit: p.Limit, More: p.More, MCP: p.MCP, MaxConcurrency: p.MaxConcurrency, NoQueue: p.NoQueue, MaxSessions: p.MaxSessions, SkydiveMinutes: p.SkydiveMinutes}
	return who, nil
}

// tierWithin is the service tier of a key set to own, issued under one set
// to its issuer's: the issuer's, or own where that is a slower one, so a key
// held to standard can't issue itself one that goes Fast.
func tierWithin(own, issuers string) string {
	speed := []string{settings.CodexTierStandard, "priority", "ultrafast"}
	if issuers == "" || own != "" && slices.Index(speed, own) < slices.Index(speed, issuers) {
		return own
	}
	return issuers
}

// effortsOf are the thinking levels k is held to, as they are kept: an
// error for what no magpie wrote, which mustn't read as no limit.
func effortsOf(k Key) (catalog.EffortRange, error) {
	return catalog.CleanEffortRange(k.EffortMin, k.EffortMax)
}

// covered: every model the entry m names is one of patterns' (none:
// every model). A '*' in m is taken as written by a glob, whose own '*'
// takes any run. A regular expression is never tried on m's text: its '.'
// or a class like [^-] takes the '*' too, so "re:^openai/[^-]*$" would
// cover "openai/*" and hand an issued key openai/gpt-4o. It covers a
// glob when it matches the glob's text before the first '*' and holds no
// assertion on what follows ($, \z, \b, \B): a match there is a match in
// every id that starts so, and the glob can't name a group. A regular
// expression m is covered only by itself or by "*", as no glob can be
// shown to take all it names.
func covered(patterns []string, m string) bool {
	if len(patterns) == 0 || m == NoModels {
		// no model is within every list
		return true
	}
	if IsPattern(m) {
		return slices.ContainsFunc(patterns, func(p string) bool { return p == "*" || strings.EqualFold(p, m) })
	}
	head, _, glob := strings.Cut(m, "*")
	for _, p := range patterns {
		if !IsPattern(p) {
			if ModelAllowed([]string{p}, m) {
				return true
			}
			continue
		}
		if !glob {
			if patternMatches(p, m) {
				return true
			}
			continue
		}
		// a pattern never names a group, and a glob that may starts so
		g := strings.ToLower(head)
		if strings.HasPrefix(g, "group/") || strings.HasPrefix("group/", g) {
			continue
		}
		if prefixHolds(p) && patternMatches(p, head) {
			return true
		}
	}
	return false
}

// prefixHolds says the regular expression entry p has no assertion on the
// text after a match, so a match in a string is a match in every string
// that starts with it.
func prefixHolds(p string) bool {
	re, err := syntax.Parse("(?i)"+strings.TrimSpace(p[len(PatternPrefix):]), syntax.Perl)
	if err != nil {
		return false
	}
	var ok func(*syntax.Regexp) bool
	ok = func(r *syntax.Regexp) bool {
		switch r.Op {
		case syntax.OpEndLine, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
			return false
		}
		return !slices.ContainsFunc(r.Sub, func(s *syntax.Regexp) bool { return !ok(s) })
	}
	return ok(re)
}

// foldModels is what both lists allow, as patterns: a child's pattern the
// issuer's cover, and an issuer's pattern a child's cover. Empty when they
// share none.
func foldModels(child, issuer []string) []string {
	if len(child) == 0 {
		return issuer
	}
	var out []string
	add := func(m string) {
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, m) }) {
			out = append(out, m)
		}
	}
	for _, c := range child {
		if covered(issuer, c) {
			add(c)
		}
	}
	for _, p := range issuer {
		if covered(child, p) {
			add(p)
		}
	}
	return out
}

// foldAccounts holds a child to the issuer's accounts too: of each
// provider the issuer names accounts of, the child's own of them that the
// issuer has, else the issuer's; the child's of other providers as given.
// An account either keeps out stays out (LeiWang_2000 on X).
func foldAccounts(child, issuer []string) []string {
	if len(issuer) == 0 {
		return child
	}
	split := func(as []string) (use, out []string) {
		for _, a := range as {
			if Excluded(a) {
				out = append(out, a)
			} else {
				use = append(use, a)
			}
		}
		return
	}
	cu, co := split(child)
	pu, po := split(issuer)
	out := foldUsed(cu, pu)
	if len(po) > 0 {
		out = slices.DeleteFunc(out, func(a string) bool { return !(Identity{Accounts: po}).allowsEntry(a) })
	}
	for _, a := range append(co, po...) {
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, a) }) {
			out = append(out, a)
		}
	}
	return out
}

// foldUsed is foldAccounts over the accounts each names to use.
func foldUsed(child, issuer []string) []string {
	if len(issuer) == 0 {
		return child
	}
	byProvider := func(as []string) map[string][]string {
		m := map[string][]string{}
		for _, a := range as {
			if p, _ := cutEntry(strings.ToLower(a)); p != "" {
				m[p] = append(m[p], a)
			}
		}
		return m
	}
	cs, ps := byProvider(child), byProvider(issuer)
	var out []string
	for _, a := range child {
		p, _ := cutEntry(strings.ToLower(a))
		if _, named := ps[p]; !named || slices.ContainsFunc(ps[p], func(x string) bool { return strings.EqualFold(x, a) }) {
			out = append(out, a)
		}
	}
	for _, a := range issuer {
		p, _ := cutEntry(strings.ToLower(a))
		mine := slices.ContainsFunc(cs[p], func(x string) bool {
			return slices.ContainsFunc(ps[p], func(y string) bool { return strings.EqualFold(x, y) })
		})
		if !mine {
			out = append(out, a)
		}
	}
	return out
}

// allowsEntry: the account entry "<provider>/<ref>" is one who may use.
// An entry keeping an account out asks for nothing, so who allows it.
func (who Identity) allowsEntry(a string) bool {
	if Excluded(a) {
		return true
	}
	p, ref := cutEntry(a)
	return who.AllowsAccount(p, ref)
}

// IssuerID is the id of the key who was issued under, "" for none.
func (who Identity) IssuerID() string {
	if who.Issuer == nil {
		return ""
	}
	return who.Issuer.KeyID
}

// Limited: a request of who's is held to a limit, its own key's or the
// key it was issued under's.
func (who Identity) Limited() bool {
	return who.KeyID != "" && (len(who.Limits()) > 0 || (who.Issuer != nil && len(who.Issuer.Limits()) > 0))
}
