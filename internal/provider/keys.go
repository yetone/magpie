package provider

// A provider can hold several accounts, as a subscription can: several API
// keys — a personal one and the team's, a paid plan and a free one. Any
// number of them can be on at once: requests go to the first, and when it
// is out of quota or rate limited the gateway moves on to the next one
// that's on (see gateway/fallback.go). Key stays the first, so everything
// else that talks to the vendor reads it as before.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// KeyAccount is a saved key after the first. Off keeps it without using it.
type KeyAccount struct {
	Name string `json:"name,omitempty"`
	Key  string `json:"key"`
	Off  bool   `json:"off,omitempty"`
	// OffUntil is when a key turned off for a while is used again by
	// itself, RFC 3339 (key_off_until.go); "" for one off until turned on
	// again. A string, as an account's is: one that doesn't read is due.
	OffUntil string `json:"offUntil,omitempty"`
	// Protocol, when set, is the only one the key works with: some relays
	// give out one key for Anthropic and another for OpenAI. Empty is any.
	Protocol Protocol `json:"protocol,omitempty"`
	// Weight is the key's share of the requests when the provider's
	// routing is Weighted (#841): one with 3 takes three for every one a
	// key with 1 takes. None, or 0, counts as 1. WeightTenths is one with a
	// decimal, in tenths (weight.go): Weight then has its whole part.
	Weight       int `json:"weight,omitempty"`
	WeightTenths int `json:"weightTenths,omitempty"`
	// Plan, on a preset whose plans are sold on keys of their own
	// (PresetDef.KeyPlans), is the id of the Region the key is for: its
	// requests go to that plan's endpoints, and it is asked only for that
	// plan's models. Empty is the provider's own plan, as before.
	Plan string `json:"plan,omitempty"`
}

// KeyInfo describes one of a provider's keys without giving it away.
type KeyInfo struct {
	ID     string `json:"id"` // a fingerprint, to name it in a switch
	Name   string `json:"name,omitempty"`
	Masked string `json:"masked"`
	Active bool   `json:"active"` // the first, where requests go
	On     bool   `json:"on"`     // in use: the first, or next in line
	// OffUntil is when a key stopped for a while is used again by itself;
	// nil while it is on, or off until turned on again
	OffUntil *time.Time `json:"offUntil,omitempty"`

	Protocol Protocol `json:"protocol,omitempty"` // the only one it works with
	Weight   float64  `json:"weight,omitempty"`   // its share when routing is Weighted
	Plan     string   `json:"plan,omitempty"`     // its plan's region id, "" for the provider's

	// Rest is why the gateway passes it over now, after a failure, and
	// until when; nil while it takes requests.
	Rest *KeyRest `json:"rest,omitempty"`
	// Rests are its models' own rests and notices (key/model), soonest
	// back first: where a refusal rests the model alone (OpenCode Go's
	// paid models with its windows used up), the key still serves the
	// others, so the row says which are out without dimming the key
	// (xzhih on X, #7773).
	Rests []KeyRest `json:"rests,omitempty"`
	// Spend is the spend cap set on it and what it has spent in its
	// period; nil with none.
	Spend *KeySpend `json:"spend,omitempty"`
	// UsageCap: its own usage windows are read, so it can be capped at a
	// share of them; CapHeld is how the cap holds it now (key_allowance.go,
	// account_caps.go), nil while it takes requests
	UsageCap bool         `json:"usageCap,omitempty"`
	CapHeld  *KeyCapState `json:"capHeld,omitempty"`
	// Balance is the balance the user typed for it and what is left of
	// it by magpie's count (key_balance_own.go); nil with none.
	Balance *BalanceEstimate `json:"balance,omitempty"`
	// BalanceAuth is the balance query of its own account, where it isn't
	// the provider's (key_balance_auth.go); nil with none.
	BalanceAuth *KeyBalanceAuthInfo `json:"balanceAuth,omitempty"`
	// AccessKey is the access key of its own account its plan is read
	// with, where it isn't the provider's (key_access_key.go); nil with
	// none.
	AccessKey *KeyAccessKeyInfo `json:"accessKey,omitempty"`
	// Qianfan is the Baidu Cloud console sign-in of its own account its
	// Token Plan is read with, where it isn't the provider's
	// (qianfan_plan.go); nil with none.
	Qianfan *KeySignInInfo `json:"qianfan,omitempty"`
	// Qianwen is the Qwen AI platform sign-in of its own account its
	// plan is read with (qianwen_plan.go); nil with none.
	Qianwen *KeySignInInfo `json:"qianwen,omitempty"`
}

// KeySpend is a key's spend cap as its row tells it: the cap, what magpie
// counted spent in its period, when that renews (none for a cap in all),
// and whether routing holds the key at it now. Unknown: magpie's usage
// can't be read, so what was spent isn't known and the key is held.
type KeySpend struct {
	SpendCap
	Spent   float64    `json:"spent"`
	Reset   *time.Time `json:"reset,omitempty"`
	Held    bool       `json:"held,omitempty"`
	Unknown bool       `json:"unknown,omitempty"`
	// UnreadFile is which file of the usage log it is of
	UnreadFile *UnreadFile `json:"unreadFile,omitempty"`
}

// UnreadFile is a file of magpie's usage log that can't be read, as its
// owner's pages tell it (usage.UnreadFileOf): what is wrong with it, and
// whether it is a part in usage-archive/, which can be moved out for the
// rest to be read.
type UnreadFile struct {
	File     string `json:"file"`
	Why      string `json:"why"`
	Archived bool   `json:"archived,omitempty"`
}

// KeyCapState is a key held at its usage cap: the share used of the fullest
// window at its cap, that cap and when the last such window renews (zero
// when one doesn't say). Free are the models on its list the cap holds
// none of (KeyCapLeaves): OpenCode Go's free models, which no window
// counts, still go to the key (xzhih on X, #7773). With Pace it is held by
// the pace Window is kept to (cap_pace.go): Cap is then the share of
// it free to use so far, and Back when more is free than was used. With
// Stops the key isn't held: its caps stop chosen models only, and those are
// at one (KeyCapStops). With Some it isn't either: the window of that name,
// which counts some models only, is at its cap, and those models alone are
// held (KeyCapFree: an OpenRouter key's free ones, #12243).
type KeyCapState struct {
	Used  float64   `json:"used"`
	Cap   float64   `json:"cap"`
	Back  time.Time `json:"back,omitzero"`
	Free  []string  `json:"free,omitempty"`
	Stops []string  `json:"stops,omitempty"`
	Some  string    `json:"some,omitempty"`

	Pace   bool   `json:"pace,omitempty"`
	Window string `json:"window,omitempty"`
}

// KeyRest is a key's rest as the gateway keeps it: failQuota, failRate…,
// the status it answered, until when, and the key to lift it by.
type KeyRest struct {
	Why    string    `json:"why"`
	Status int       `json:"status"`
	Until  time.Time `json:"until"`
	Key    string    `json:"key"`
	// Probed: the gateway asks it again in the background, and lifts the
	// rest as soon as it answers (gateway/rest_probe.go)
	Probed bool `json:"probed,omitempty"`
	// By: what set how long (gateway.Rest.By): "resets" or "retry-after"
	// when the vendor named the time, "disabled" for an account its
	// vendor disabled, out until the user acts, "turned-away" for one xAI
	// refuses request after request, "conversation" for one that doesn't
	// rest but has a conversation held from it, which xAI refused
	By string `json:"by,omitempty"`
	// Conversations: how many are held from it, Until the first of them
	// is sent to it again (gateway.Rest.Conversations)
	Conversations int `json:"conversations,omitempty"`
	// Vendor: who disabled it, for a "disabled" rest (gateway.Rest.Vendor)
	Vendor string `json:"vendor,omitempty"`
	// Model: the one model resting, the account still answering its
	// others; "" for the whole account or key
	Model string `json:"model,omitempty"`
	// Error: what the vendor said
	Error string `json:"error,omitempty"`
	// Rate: the vendor called it a rate limit and named when it lifts
	// (gateway.Rest.Rate): the page says rate limited, not quota used up
	Rate bool `json:"rate,omitempty"`
	// Notice: it rests no more, but the vendor's limit is still shown
	// (gateway.LimitNotice): Until is when the vendor said it lifts, zero
	// when it named no time, and At when it was refused
	Notice bool      `json:"notice,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

// RestKey is what the gateway rests the key k of a provider by: the
// provider's id while it has one key on, else the id and the key's.
func (p *Provider) RestKey(k KeyInfo) string { return p.RestKeys()(k) }

// RestKeys is RestKey for each of a provider's keys in turn, whether it
// has more than one on found once: found again for every key, a list of
// a thousand keys was read a thousand times over, and the Providers page
// took seconds to draw it, minutes for five thousand (@NetRozee on X).
func (p *Provider) RestKeys() func(KeyInfo) string {
	id, several := p.ID, p.severalOn()
	return func(k KeyInfo) string {
		if several {
			return id + "#" + k.ID
		}
		return id
	}
}

// severalOn is len(p.KeysOn()) > 1 without listing them: a key on after
// the first that isn't the first again.
func (p *Provider) severalOn() bool {
	if p.Key == "" {
		return false
	}
	for _, k := range p.Keys {
		if !k.Off && k.Key != "" && k.Key != p.Key {
			return true
		}
	}
	return false
}

// KeyShown is how a key is shown: by the name the user gave it, else
// masked. Every list, card, log and message names a key through it (or
// KeyInfo.Shown, KeyShownOf), so a key reads the same everywhere
// (quentin_hsu on X: a named key still read as its mask in places).
func KeyShown(name, key string) string {
	if name != "" {
		return name
	}
	return Mask(key)
}

// Shown is KeyShown of a listed key: its name, else masked, else its
// fingerprint.
func (k KeyInfo) Shown() string {
	if k.Name != "" {
		return k.Name
	}
	if k.Masked != "" {
		return k.Masked
	}
	return k.ID
}

// KeyShownOf is how the key of fingerprint kid, one of the provider pid's,
// is shown now: by its name as it is now, so a rename reaches what was
// recorded before it; else kept, what the record kept of it (its name or
// mask then); else kid.
func KeyShownOf(pid, kid, kept string) string {
	if p := lookIn(sharedAll(), pid); p != nil && kid != "" {
		if p.Key != "" && keyID(p.Key) == kid {
			return KeyShown(p.KeyName, p.Key)
		}
		for _, k := range p.Keys {
			if k.Key != "" && keyID(k.Key) == kid {
				return KeyShown(k.Name, k.Key)
			}
		}
	}
	return cmp.Or(kept, kid)
}

// RestParts are the parts of a rest or checkpoint id as the gateway makes
// them (RestKey, ServedID): "pid@user" an account's, "pid#kid" a key's,
// "pid" a provider's with one key, each with "/model" after it for a
// rest of one model. A provider's id holds none of the marks, nor an
// account or a fingerprint a "/", so the first mark ends the id and the
// first "/" the account, whatever the model's id holds.
func RestParts(id string) (pid, user, kid, model string) {
	i := strings.IndexAny(id, "@#/")
	if i < 0 {
		return id, "", "", ""
	}
	pid, mark, rest := id[:i], id[i], id[i+1:]
	if mark == '/' {
		return pid, "", "", rest
	}
	who, model, _ := strings.Cut(rest, "/")
	if mark == '#' {
		return pid, "", who, model
	}
	return pid, who, "", model
}

// RestShown is a rest or checkpoint id (RestParts) as a message shows
// it: the provider's name, and the account or key by how it is shown
// now ("Claude Code (work)", "DeepSeek (team key) · deepseek-v4").
func RestShown(id string) string {
	pid, user, kid, model := RestParts(id)
	name := pid
	if p := lookIn(sharedAll(), pid); p != nil && p.Name != "" {
		name = p.Name
	} else if n, _ := KnownFace(pid); n != "" {
		name = n
	}
	switch {
	case user != "":
		name += " (" + AccountShownOf(pid, user) + ")"
	case kid != "":
		name += " (" + KeyShownOf(pid, kid, "") + ")"
	}
	if model != "" {
		name += " · " + model
	}
	return name
}

func keyID(key string) string {
	// hashed where it is: []byte(key) copied a key longer than 32 bytes
	// to the heap first (as pii's hash of a value does)
	sum := sha256.Sum256(unsafe.Slice(unsafe.StringData(key), len(key)))
	var h [5]byte
	copy(h[:], sum[:5])
	// the fingerprint written before, kept by its own bytes and never by
	// the key: every list of keys (KeyList, TestPicks, AccountIDs, the
	// key groups' rates) named each key again on every Providers refresh
	keyIDs.RLock()
	id, ok := keyIDs.of[h]
	keyIDs.RUnlock()
	if ok {
		return id
	}
	id = hex.EncodeToString(h[:])
	keyIDs.Lock()
	if keyIDs.of == nil || len(keyIDs.of) >= keyIDsCap {
		keyIDs.of = make(map[[5]byte]string)
	}
	keyIDs.of[h] = id
	keyIDs.Unlock()
	return id
}

// keyIDs holds the fingerprints keyID has written, by their bytes; at
// most keyIDsCap, emptied when full, as keys are added and removed.
var keyIDs struct {
	sync.RWMutex
	of map[[5]byte]string
}

const keyIDsCap = 4096

// KeyID is the fingerprint a key is named by, in lists and in the gateway.
func KeyID(key string) string { return keyID(key) }

// KeyList is a provider's keys, in the order requests try them.
func (p *Provider) KeyList() []KeyInfo {
	var out []KeyInfo
	if p.Key != "" {
		out = append(out, KeyInfo{ID: keyID(p.Key), Name: p.KeyName, Masked: Mask(p.Key), Active: true, On: true, Protocol: p.KeyProtocol, Weight: shownWeight(p.KeyWeight, p.KeyWeightTenths), Plan: p.KeyPlan, BalanceAuth: p.keyBalanceAuthInfo(p.Key), AccessKey: p.keyAccessKeyInfo(p.Key), Qianfan: p.qianfanKeyInfo(p.Key), Qianwen: p.qianwenKeyInfo(p.Key)})
	}
	for _, k := range p.Keys {
		out = append(out, KeyInfo{ID: keyID(k.Key), Name: k.Name, Masked: Mask(k.Key), On: !k.Off, OffUntil: keyOffUntil(k), Protocol: k.Protocol, Weight: shownWeight(k.Weight, k.WeightTenths), Plan: k.Plan, BalanceAuth: p.keyBalanceAuthInfo(k.Key), AccessKey: p.keyAccessKeyInfo(k.Key), Qianfan: p.qianfanKeyInfo(k.Key), Qianwen: p.qianwenKeyInfo(k.Key)})
	}
	return out
}

// KeysOn is the keys in use, first to last: the first key, then every
// saved one that's on. A key listed twice — providers.json's "keys"
// naming the first key again, as #1772's did — is one key, asked once.
func (p *Provider) KeysOn() []KeyAccount {
	keysListed.Add(1)
	if p.Key == "" {
		return nil
	}
	out := []KeyAccount{p.first()}
	// a set, not a look along the list for each key: the gateway asks
	// this for every request, and a thousand keys made it half a million
	// looks (@NetRozee on X)
	seen := make(map[string]bool, len(p.Keys)+1)
	seen[p.Key] = true
	for _, k := range p.Keys {
		if !k.Off && k.Key != "" && !seen[k.Key] {
			seen[k.Key] = true
			out = append(out, k)
		}
	}
	return out
}

// keysListed counts KeysOn's lists (KeysListed).
var keysListed atomic.Int64

// KeysListed is how many times a provider's keys on have been listed in
// this process: a test counts them, not the time a page or request took,
// to say they are listed once and not once a key (@NetRozee on X).
func KeysListed() int64 { return keysListed.Load() }

// AddKey saves one more key for a provider, on: it takes requests after
// the ones before it. It becomes the first when the provider has none.
func AddKey(id, name, key string, proto Protocol) error {
	name, key = strings.TrimSpace(name), strings.TrimSpace(key)
	if err := keyProtocolOK(proto); err != nil {
		return err
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.Account != nil {
		return errors.New("a signed-in account has no keys")
	}
	// nothing pasted: the key the provider is asked with when the user has
	// none (OpenCode Zen's public, #1795); for any other, nothing to add
	anon := false
	if key == "" {
		if key = p.AnonymousKey(); key == "" {
			return errors.New("paste the key to add")
		}
		anon = true
	}
	if p.HasKey(key) {
		if anon {
			return fmt.Errorf("%s already has %s, the key its free models answer with none of yours", p.Name, key)
		}
		return fmt.Errorf("%s already has this key", p.Name)
	}
	if p.Key == "" {
		p.Key, p.KeyName, p.KeyProtocol = key, name, proto
	} else {
		p.Keys = append(p.Keys, KeyAccount{Name: name, Key: key, Protocol: proto})
	}
	return Save(*p)
}

// AnonymousKey is the key the provider is asked with when the user has
// none of their own, "" when it has no such key: OpenCode Zen's public,
// which its free models answer (normalize gives it to a Zen provider
// saved with no key).
func (p *Provider) AnonymousKey() string {
	if p.Preset == "opencode-zen" {
		return OpenCodeAnonymousKey
	}
	return ""
}

// HasKey reports whether key is one of the provider's, on or off.
func (p *Provider) HasKey(key string) bool {
	id := keyID(key)
	for _, k := range p.KeyList() {
		if k.ID == id {
			return true
		}
	}
	return false
}

// SplitKeys is the keys in text pasted at once: one a line, or separated
// by commas, semicolons or spaces, trimmed of quotes, each once.
func SplitKeys(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ';' || r == '，' || r == '；' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u3000'
	}) {
		f = strings.Trim(f, "\"'`")
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// AllKeys is every key a provider holds, on or off, in the order its
// list shows them, each once: what Copy all keys and `magpie provider
// keys <id>` give, one a line, for another magpie's Paste several or
// `magpie provider keys <id> add` to take (@emilochen on X: one
// provider's keys from this computer to a magpie in the cloud). Only
// the keys go: their names, protocols and plans are this magpie's.
// A signed-in account has none to give.
func AllKeys(id string) ([]string, error) {
	p, err := Find(id)
	if err != nil {
		return nil, err
	}
	if p.Account != nil {
		return nil, errors.New("a signed-in account has no keys")
	}
	var out []string
	seen := map[string]bool{}
	add := func(k string) {
		if k = strings.TrimSpace(k); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	add(p.Key)
	for _, k := range p.Keys {
		add(k.Key)
	}
	return out, nil
}

// AddKeys saves several keys at once, on, after the ones the provider has,
// with the protocol given: those it has already are passed over. added is
// how many were new, had how many it had.
func AddKeys(id string, keys []string, proto Protocol) (added, had int, err error) {
	if err := keyProtocolOK(proto); err != nil {
		return 0, 0, err
	}
	p, err := Find(id)
	if err != nil {
		return 0, 0, err
	}
	if p.Account != nil {
		return 0, 0, errors.New("a signed-in account has no keys")
	}
	seen := map[string]bool{}
	for _, k := range p.KeyList() {
		seen[k.ID] = true
	}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if seen[keyID(key)] {
			had++
			continue
		}
		seen[keyID(key)] = true
		added++
		if p.Key == "" {
			p.Key, p.KeyName, p.KeyProtocol = key, "", proto
		} else {
			p.Keys = append(p.Keys, KeyAccount{Key: key, Protocol: proto})
		}
	}
	if added == 0 {
		if had > 0 {
			return 0, had, fmt.Errorf("%s already has these keys", p.Name)
		}
		return 0, 0, errors.New("paste the keys to add")
	}
	return added, had, Save(*p)
}

// keyReadsAtOnce is how many of one provider's keys have their balance,
// plan, limits or model list read from the vendor at once. Every key at
// once was a thousand requests to one relay together for a provider of a
// thousand keys (@NetRozee on X); other providers' keys are read beside
// them.
const keyReadsAtOnce = 8

// keySlots is one read's slots, keyReadsAtOnce for each provider.
type keySlots struct {
	sync.Mutex
	m map[string]chan struct{}
}

// take waits for a slot of the provider id's, and gives what frees it. A
// read given up on (ctx done) goes on without one, to fail at once.
func (s *keySlots) take(ctx context.Context, id string) (release func()) {
	s.Lock()
	if s.m == nil {
		s.m = map[string]chan struct{}{}
	}
	c := s.m[id]
	if c == nil {
		c = make(chan struct{}, keyReadsAtOnce)
		s.m[id] = c
	}
	s.Unlock()
	select {
	case c <- struct{}{}:
		return func() { <-c }
	case <-ctx.Done():
		return func() {}
	}
}

// first is the first key as a KeyAccount, and setFirst makes k the first.
func (p *Provider) first() KeyAccount {
	return KeyAccount{Name: p.KeyName, Key: p.Key, Protocol: p.KeyProtocol, Weight: p.KeyWeight, WeightTenths: p.KeyWeightTenths, Plan: p.KeyPlan}
}

func (p *Provider) setFirst(k KeyAccount) {
	p.Key, p.KeyName, p.KeyProtocol, p.KeyWeight, p.KeyWeightTenths, p.KeyPlan = k.Key, k.Name, k.Protocol, k.Weight, k.WeightTenths, k.Plan
}

func keyProtocolOK(proto Protocol) error {
	switch proto {
	case "", Chat, Responses, Anthropic, Gemini:
		return nil
	}
	return fmt.Errorf("unknown protocol %q", proto)
}

// SetKeyProtocol says which one protocol a key works with; empty is any.
func SetKeyProtocol(id, keyRef string, proto Protocol) error {
	if err := keyProtocolOK(proto); err != nil {
		return err
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	if i < 0 {
		p.KeyProtocol = proto
	} else {
		p.Keys[i].Protocol = proto
	}
	return Save(*p)
}

// SetKeyPlan says which of the preset's plans (a Region's id) a key is
// for; empty is the provider's own. Its requests then go to that plan's
// endpoints, with that plan's models (WithKey).
func SetKeyPlan(id, keyRef, plan string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	plan = strings.TrimSpace(plan)
	if plan != "" {
		pr := Preset(p.Preset)
		if pr == nil || !pr.KeyPlans {
			return fmt.Errorf("%s's keys are all on one plan", p.Name)
		}
		if !slices.ContainsFunc(pr.Regions, func(r Region) bool { return r.ID == plan }) {
			return fmt.Errorf("%s has no plan %q", pr.Name, plan)
		}
		// the provider's own plan is kept as none: the key follows the
		// provider when its plan is changed in the editor
		if r := p.regionOf(pr); r != nil && r.ID == plan {
			plan = ""
		}
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	if i < 0 {
		p.KeyPlan = plan
	} else {
		p.Keys[i].Plan = plan
	}
	return Save(*p)
}

// SetKeyWeight sets a key's share of the requests under Weighted routing,
// MinWeight to MaxKeyWeight; 0 takes it back to the default, 1.
func SetKeyWeight(id, keyRef string, weight float64) error {
	if weight != 0 && !weightOK(weight) {
		return fmt.Errorf("a key's weight is %v to %d", MinWeight, MaxKeyWeight)
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	whole, tenths := splitWeight(cmp.Or(weight, 1)) // 1, the default, is kept out of the file
	if i < 0 {
		p.KeyWeight, p.KeyWeightTenths = whole, tenths
	} else {
		p.Keys[i].Weight, p.Keys[i].WeightTenths = whole, tenths
	}
	return Save(*p)
}

// WeightOf is the key's weight as Weighted routing counts it: 1 when none.
func (k KeyAccount) WeightOf() float64 { return joinWeight(k.Weight, k.WeightTenths) }

// FirstKeyWeight is the first key's weight, as KeyAccount.WeightOf: on a
// provider using one key (WithKey), that key's.
func (p *Provider) FirstKeyWeight() float64 { return joinWeight(p.KeyWeight, p.KeyWeightTenths) }

// shownWeight is a key's weight in KeyInfo: 0, left out, for the default.
func shownWeight(whole, tenths int) float64 {
	if w := joinWeight(whole, tenths); w != 1 {
		return w
	}
	return 0
}

// WithKey is p using key k: at k's plan's endpoints when k is for a plan
// of its own (KeyAccount.Plan), and its endpoints narrowed to k's
// protocol when k has one. It has none left when p doesn't serve that
// protocol.
func (p Provider) WithKey(k KeyAccount) Provider {
	p.TakeKey(&k)
	return p
}

// TakeKey is WithKey in place, for a copy of the caller's own.
func (p *Provider) TakeKey(k *KeyAccount) {
	p.setFirst(*k)
	p.moveToKeyPlan(k.Plan)
	p.keyView = true
	if k.Protocol != "" {
		for _, pr := range Protocols {
			if pr != k.Protocol {
				switch pr {
				case Chat:
					p.Chat = ""
				case Responses:
					p.Responses = ""
				case Anthropic:
					p.Anthropic = ""
				}
			}
		}
		// a custom provider's Gemini API, kept for a key made for it only
		// (a relay's key per protocol, corddis_114 on Discord)
		if k.Protocol != Gemini {
			p.Gemini = ""
		}
	}
}

// findKey is where a key is among p.Keys: -1 for the first key, and ok
// false when p has no such key.
func findKey(p *Provider, ref string) (int, bool) {
	if p.Key != "" && keyID(p.Key) == ref {
		return -1, true
	}
	for i, k := range p.Keys {
		if keyID(k.Key) == ref {
			return i, true
		}
	}
	return 0, false
}

// KeyOf is one of a provider's keys, by its id (keyID), for the editor
// to show or copy: a provider of several keys has a row for each, and
// each row copies its own (#1480).
func KeyOf(id, keyRef string) (string, error) {
	p, err := Find(id)
	if err != nil {
		return "", err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return "", fmt.Errorf("%s has no such key", p.ID)
	}
	if i < 0 {
		return p.Key, nil
	}
	return p.Keys[i].Key, nil
}

// UseKey makes one of a provider's keys the first, and turns it on; the
// one it replaces stays on, next in line.
func UseKey(id, keyRef string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	if i < 0 {
		return nil
	}
	k := p.Keys[i]
	rest := append([]KeyAccount{p.first()}, append(p.Keys[:i:i], p.Keys[i+1:]...)...)
	p.setFirst(k)
	p.Keys = rest
	return Save(*p)
}

// promote takes the first key out of use: the next key that's on takes
// its place. ok is false when none is.
func promote(p *Provider) (old KeyAccount, ok bool) {
	for i, k := range p.Keys {
		if !k.Off {
			old = p.first()
			p.setFirst(k)
			p.Keys = append(p.Keys[:i:i], p.Keys[i+1:]...)
			return old, true
		}
	}
	return KeyAccount{}, false
}

// SetKeyOn turns a key on or off. The last key that's on stays on. Either
// way a time it was off until is gone: on is on, off is off until turned
// on again (SetKeyOffFor).
func SetKeyOn(id, keyRef string, on bool) error { return setKeyOn(id, keyRef, on, "") }

// setKeyOn is SetKeyOn, the key turned off until the time until (RFC 3339)
// when there is one.
func setKeyOn(id, keyRef string, on bool, until string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	switch {
	case i >= 0:
		p.Keys[i].Off = !on
		p.Keys[i].OffUntil = ""
		if !on {
			p.Keys[i].OffUntil = until
		}
	case !on:
		old, ok := promote(p)
		if !ok {
			return errors.New("that's the only key in use; turn another on first")
		}
		old.Off, old.OffUntil = true, until
		p.Keys = append([]KeyAccount{old}, p.Keys...)
	default:
		return nil
	}
	return Save(*p)
}

// RemoveKey forgets a key. The last key in use stays: turn another on first.
func RemoveKey(id, keyRef string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	gone := p.Key
	if i >= 0 {
		gone = p.Keys[i].Key
		p.Keys = append(p.Keys[:i], p.Keys[i+1:]...)
	} else if _, ok := promote(p); !ok {
		return errors.New("that's the only key in use; turn another on before removing it")
	}
	if err := Save(*p); err != nil {
		return err
	}
	// its own account's sign-in goes with it (qianfan_plan.go,
	// qianwen_plan.go)
	return errors.Join(forgetQianfanKeys(id, keyID(gone)), forgetQianwenKeys(id, keyID(gone)))
}

// RemoveKeys forgets several keys at once (361 on Discord: hundreds of
// keys, some dead): those named that it has. The first key, when it is
// among them, gives its place to the next one on that stays. One key in
// use always stays: removing every key in use is refused.
func RemoveKeys(id string, refs []string) (removed int, err error) {
	p, err := Find(id)
	if err != nil {
		return 0, err
	}
	gone := map[string]bool{}
	for _, r := range refs {
		gone[r] = true
	}
	var kept []KeyAccount
	var goneIDs []string
	for _, k := range p.Keys {
		if gone[keyID(k.Key)] {
			removed++
			goneIDs = append(goneIDs, keyID(k.Key))
			continue
		}
		kept = append(kept, k)
	}
	firstGone := p.Key != "" && gone[keyID(p.Key)]
	if firstGone {
		removed++
		goneIDs = append(goneIDs, keyID(p.Key))
	}
	if removed == 0 {
		return 0, fmt.Errorf("%s has none of these keys", p.Name)
	}
	p.Keys = kept
	// the first key is always on: only its removal can leave none in use
	if firstGone {
		if _, ok := promote(p); !ok {
			return 0, errors.New("those are all the keys in use; keep one on")
		}
	}
	if err := Save(*p); err != nil {
		return 0, err
	}
	// their own accounts' sign-ins go with them (qianfan_plan.go,
	// qianwen_plan.go)
	return removed, errors.Join(forgetQianfanKeys(id, goneIDs...), forgetQianwenKeys(id, goneIDs...))
}

// RenameKey names one of a provider's keys, "Personal", "Team".
func RenameKey(id, keyRef, name string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return fmt.Errorf("%s has no such key", p.Name)
	}
	name = strings.TrimSpace(name)
	if i < 0 {
		p.KeyName = name
	} else {
		p.Keys[i].Name = name
	}
	return Save(*p)
}

// ReplaceKey puts a new value in place of one of a provider's keys (#1869:
// a key rotated at the vendor or the relay). The key keeps its name, its
// place, its protocol and weight, whether it is on, and what was set for
// it by its fingerprint: the models it serves, its proxy, its concurrency.
// It returns the key's fingerprint before and after; the same value pasted
// again changes nothing and returns the same one twice.
func ReplaceKey(id, keyRef, key string) (was, now string, err error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", errors.New("paste the key's new value")
	}
	p, err := Find(id)
	if err != nil {
		return "", "", err
	}
	i, ok := findKey(p, keyRef)
	if !ok {
		return "", "", fmt.Errorf("%s has no such key", p.Name)
	}
	now = keyID(key)
	if now == keyRef {
		return keyRef, now, nil
	}
	if p.HasKey(key) {
		return "", "", fmt.Errorf("%s already has this key", p.Name)
	}
	if i < 0 {
		p.Key = key
	} else {
		p.Keys[i].Key = key
	}
	moveKeyed(p.AccountModels, keyRef, now)
	moveKeyed(p.AccountModelsAll, keyRef, now)
	moveKeyed(p.AccountModelsSeen, keyRef, now)
	moveKeyed(p.AccountAdded, keyRef, now)
	moveKeyed(p.AccountProxies, keyRef, now)
	moveKeyed(p.AccountConcurrency, keyRef, now)
	moveKeyed(p.KeySpendCaps, keyRef, now)
	moveKeyed(p.AccountCaps, keyRef, now)
	moveKeyed(p.AccountWindowCaps, keyRef, now)
	moveKeyed(p.AccountCapsPermille, keyRef, now)
	moveKeyed(p.AccountWindowCapsPermille, keyRef, now)
	moveKeyed(p.AccountWindowAmounts, keyRef, now)
	moveKeyed(p.AccountWindowPaces, keyRef, now)
	moveKeyed(p.AccountCapModels, keyRef, now)
	moveKeyed(p.KeyOwnBalances, keyRef, now)
	moveKeyed(p.KeyPriceRates, keyRef, now)
	moveKeyed(p.KeyRateFactors, keyRef, now)
	moveKeyed(p.KeyBalanceAuth, keyRef, now)
	moveKeyed(p.KeyAccessKeys, keyRef, now)
	for agent, ref := range p.AgentAccounts {
		if strings.EqualFold(ref, keyRef) {
			p.AgentAccounts[agent] = now // the agent set to the key keeps it
		}
	}
	if err := Save(*p); err != nil {
		return "", "", err
	}
	// its own account's sign-in, kept apart, follows it (qianfan_plan.go,
	// qianwen_plan.go)
	return keyRef, now, errors.Join(moveQianfanKey(id, keyRef, now), moveQianwenKey(id, keyRef, now))
}

// moveKeyed moves m's entry for the key was, if it has one, to now.
func moveKeyed[V any](m map[string]V, was, now string) {
	if v, ok := m[was]; ok {
		delete(m, was)
		m[now] = v
	}
}
