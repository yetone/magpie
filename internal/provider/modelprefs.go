package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// A model's name is the vendor's, or models.dev's, and agents are shown it
// with the provider after it (Claude Opus 5.5 · Claude Code). The user can
// give one of a provider's models a name of their own instead (Opus): it is
// kept in settings' ModelNames by "<provider id>/<model id>", apart from the
// vendor's list, so a Refresh, a restart or an upgrade leaves it, and the
// same model another provider serves keeps its own. Only the name changes:
// the model's id, and where requests for it go, stay as they were. The
// provider still goes after it (Opus · Claude Code), same as the vendor's
// own name, so a picker full of renamed models can still be told apart by
// vendor; it's left off only when the name given already says it.

// The user can also keep only some of the reasoning levels a model has
// (low, medium and high of its six): settings' ModelEfforts, kept the same
// way. The lists magpie hands out — the gateway's, and those it writes into
// the agents' files — offer only those, in the vendor's order; a request
// for another still reaches the vendor as it did. A model whose levels
// aren't known (one models.dev doesn't list, a custom provider's) can be
// given some of Levels the same way, which it is then taken to have.

// ModelName is the name the user gave a provider's model, if any.
func ModelName(pid, model string) (string, bool) {
	return modelNameIn(settings.Load().ModelNames, pid, model)
}

func modelNameIn(names map[string]string, pid, model string) (string, bool) {
	n, ok := names[pid+"/"+model]
	return n, ok && n != ""
}

// splitRef is "provider/model" as the provider it names, by its id now,
// and the model.
func splitRef(ref string) (*Provider, string, error) {
	r := strings.TrimPrefix(strings.TrimSpace(ref), "magpie/")
	if IsGroupRef(r) {
		return nil, "", errors.New("that is a routing group, not a provider's model")
	}
	pid, model, ok := strings.Cut(r, "/")
	if !ok || pid == "" || model == "" {
		return nil, "", fmt.Errorf("name a model as provider/model, not %q", ref)
	}
	p, err := Find(pid)
	if err != nil {
		return nil, "", err
	}
	return p, model, nil
}

// SetModelName names a provider's model, spelled "provider/model"; an empty
// name gives it back its own. The agents that keep the models in files of
// their own are told (catalog.Touched), as for any other change of the
// catalog.
func SetModelName(ref, name string) error {
	return touchedIf(setModelName(ref, name))
}

// touchedIf tells the agents of a change to the catalog that was made.
func touchedIf(changed bool, err error) error {
	if changed {
		catalog.Touched()
	}
	return err
}

func setModelName(ref, name string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > 80 {
		return false, errors.New("a model's name is at most 80 characters")
	}
	if name != "" && !p.serves(model) {
		return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if s.ModelNames[key] == name {
		return false, nil
	}
	if name == "" {
		delete(s.ModelNames, key)
	} else {
		if s.ModelNames == nil {
			s.ModelNames = map[string]string{}
		}
		s.ModelNames[key] = name
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// SetModelPrice is what a provider's model costs the user, in USD per million
// tokens, kept in settings' ModelPrices the way a name is. A nil price takes
// the user's away, leaving the model at what its provider lists and only then
// at its maker's on models.dev; a price of zero is not that, but a model
// served at no cost. A price no vendor could charge is refused, naming the
// part that is wrong.
//
// Unlike the other model preferences this does not tell the agents. What a
// call costs is not what an agent picks a model by, and the model lists
// magpie keeps in the agents' own files are not its to rewrite over a number
// in a cost report.
func SetModelPrice(id string, p *catalog.Price) error {
	if p == nil {
		_, err := DropModelPrice(id)
		return err
	}
	var key string
	if model, every := strings.CutPrefix(strings.TrimSpace(id), settings.AnyProvider); every {
		// a model from any provider, or from none still there: no provider
		// is asked whether it serves it, since what it prices is mostly
		// usage whose provider is gone, or that never went through magpie
		key = AnyPriceKey(model)
	} else {
		pr, model, err := splitRef(id)
		if err != nil {
			return err
		}
		// a price for a model the provider does not serve is a price that
		// never applies and nothing later says so; the same refusal `magpie
		// model name` makes for the same id.
		if model != "*" && !pr.serves(model) {
			return fmt.Errorf("%s has no model %s (magpie provider %s lists them, and magpie model price '*/%s' prices it from any provider)", pr.ID, model, pr.ID, model)
		}
		// the entry is written under the id the provider has now, the way a
		// name is: a key under a display name is a price the provider is
		// never asked for, and nothing later would say so.
		key = pr.ID + "/" + model
	}
	s := settings.Load()
	m := settings.StatedPrice(*p)
	if err := settings.CheckModelPrice(key, m); err != nil {
		return err
	}
	if s.ModelPrices == nil {
		s.ModelPrices = map[string]settings.ModelPrice{}
	}
	s.ModelPrices[key] = m
	return settings.Save(s)
}

// AnyPriceKey is the key a price for a model from any provider is stored at:
// its id lower-cased, the way a session's bare model is looked up.
func AnyPriceKey(model string) string {
	return settings.AnyProvider + strings.ToLower(strings.TrimSpace(model))
}

// PriceKey is the key a price for pid's model is stored at, and whether the
// provider naming that key is still there at all.
//
// The spelling that was given comes first, because a price outlives the
// provider it was set for and nothing rewrites the key when that provider
// goes: "b/vendor/m" can still be where a price is held while a provider of
// some other id answers to "b" as its display name. Resolving that name
// first would take the second provider's price away instead — none is stored
// under it, so nothing would change, the caller would be told it had, and
// the price the user meant would stay in the file to be counted at. Only
// where nothing is stored under the spelling is the provider looked for, by
// the id it has or the one it was renamed from: that is where SetModelPrice
// keeps a price set through a display name, and the same resolution
// EffectivePrice reads it back under.
func PriceKey(pid, model string) (string, bool) {
	if pid+"/" == settings.AnyProvider {
		return AnyPriceKey(model), false
	}
	key := pid + "/" + model
	if _, under := settings.Shared().ModelPrices[key]; under {
		_, there := byIDOrWas(pid)
		return key, there
	}
	if p, ok := byIDOrWas(pid); ok {
		return p.ID + "/" + model, true
	}
	// and last a display name, which is what a provider of the user's is
	// often asked by. Nothing writes a price under one — SetModelPrice
	// re-keys the way SetModelName does — but the spelling above is the only
	// thing that could have pointed at another provider's key, and a key
	// nothing is stored under reaches no price at all without this.
	if p, err := Find(pid); err == nil {
		return p.ID + "/" + model, true
	}
	return key, false
}

// DropModelPrice takes a user's price away under the key it is stored at,
// without asking whether the provider is still there, and reports whether
// there was one there to take away. A price outlives the provider it was set
// for: that provider can be deleted, and `magpie model prices` still lists
// the price and usage is still counted at it, so a removal that resolved the
// provider first would leave the user no way to take it away. Which of the
// keys a price is ever kept under this one is, is PriceKey's to say.
//
// A key holding no price is still no error — there is nothing there to take
// away, which is the state it is left in either way — but saying so is what
// tells a mistyped id from a price that was cleared: `magpie model price --
// reset` over a price still in the file would have the user believe it gone.
func DropModelPrice(key string) (bool, error) {
	key = strings.TrimPrefix(strings.TrimSpace(key), "magpie/")
	if IsGroupRef(key) {
		return false, errors.New("that is a routing group, not a provider's model")
	}
	pid, model, ok := strings.Cut(key, "/")
	if !ok || pid == "" || model == "" {
		return false, fmt.Errorf("name a model as provider/model, not %q", key)
	}
	key, _ = PriceKey(pid, model)
	s := settings.Load()
	if _, ok := s.ModelPrices[key]; !ok {
		return false, nil
	}
	delete(s.ModelPrices, key)
	return true, settings.Save(s)
}

// Levels are the reasoning levels a model whose own aren't known can be
// given.
var Levels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// SetModelEfforts keeps only these of a provider's model's reasoning
// levels in the lists magpie hands out; none, or all it has, offers them
// all again. They must be levels the model has — or, for a model whose
// levels aren't known, any of Levels, which it is given, and Persistent
// where p can say it (HandLevels); none takes them away.
func SetModelEfforts(ref string, efforts []string) error {
	_, err := ChangeModelEfforts(ref, efforts)
	return err
}

// ChangeModelEfforts is SetModelEfforts, saying whether anything changed:
// levels already kept, or every level a model offers already, change
// nothing, which the caller says rather than a tick over nothing saved
// (@czhhcz on X).
func ChangeModelEfforts(ref string, efforts []string) (bool, error) {
	changed, err := setModelEfforts(ref, efforts)
	return changed, touchedIf(changed, err)
}

func setModelEfforts(ref string, efforts []string) (bool, error) {
	if key := goneSpecKey(ref); key != "" && len(efforts) == 0 {
		// every level again, for a provider that has gone: its levels are
		// taken off the key they are kept under (#8803)
		return dropGoneSpec(key, SpecChange{Reasoning: new(Auto)})
	}
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	keep, err := keptEfforts(p, model, efforts)
	if err != nil {
		return false, err
	}
	s := settings.Load()
	key := p.ID + "/" + model
	// levels given, or all of them again, take back a word that it takes
	// no reasoning ask (SetModelReasonless)
	reasonless := s.ModelReasonless[key]
	delete(s.ModelReasonless, key)
	if slices.Equal(s.ModelEfforts[key], keep) && !reasonless {
		return false, nil
	}
	if len(keep) == 0 {
		delete(s.ModelEfforts, key)
	} else {
		if s.ModelEfforts == nil {
			s.ModelEfforts = map[string][]string{}
		}
		s.ModelEfforts[key] = keep
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// keptEfforts is the levels a user keeps of p's model as ModelEfforts
// holds them: those given, checked against the model's own (or Levels, for
// a model with none known), in the vendor's order, and none when they are
// all of them.
func keptEfforts(p *Provider, model string, efforts []string) ([]string, error) {
	all := p.Known(model)
	var keep []string
	for _, e := range efforts {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if len(all) == 0 && !slices.Contains(p.HandLevels(model), e) {
			return nil, p.notHandLevel(model, e)
		}
		if len(all) > 0 && !slices.Contains(all, e) {
			return nil, fmt.Errorf("%s/%s has no reasoning level %q (it has %s)", p.ID, model, e, strings.Join(all, ", "))
		}
		if !slices.Contains(keep, e) {
			keep = append(keep, e)
		}
	}
	keep = effortsKept(all, keep) // in the vendor's order
	if len(keep) == len(all) {
		keep = nil
	}
	return keep, nil
}

// SetModelReasonless says whether a provider's model, spelt
// "provider/model", takes no reasoning ask, whatever its list says: on,
// it offers no levels (Efforts, the agents' lists, a group's) and the
// gateway sends it no reasoning field on any API — Chat's
// reasoning_effort, Responses' reasoning, Anthropic's thinking and
// output_config effort — as it does a model known not to think
// (yuexian7 on Discord: models.dev lists a model with reasoning, and the
// vendor answers reasoning_effort with 422 while the request without it
// works). Off gives it the levels it had again.
func SetModelReasonless(ref string, on bool) error {
	return touchedIf(setModelReasonless(ref, on))
}

func setModelReasonless(ref string, on bool) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if s.ModelReasonless[key] == on {
		return false, nil
	}
	if on {
		if s.ModelReasonless == nil {
			s.ModelReasonless = map[string]bool{}
		}
		s.ModelReasonless[key] = true
		delete(s.ModelEfforts, key) // none kept of none offered
	} else {
		delete(s.ModelReasonless, key)
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// Reasonless reports whether the user said pid's model takes no reasoning
// ask (SetModelReasonless).
func Reasonless(pid, model string) bool {
	if s := heldSettingsRef(); s != nil {
		return s.ModelReasonless[pid+"/"+model]
	}
	return heldSettings().ModelReasonless[pid+"/"+model]
}

// ModelEfforts are the reasoning levels the user kept of the provider's
// models, by model id.
func (p Provider) ModelEfforts() map[string][]string {
	out := map[string][]string{}
	for k, es := range settings.Shared().ModelEfforts {
		if m, ok := strings.CutPrefix(k, p.ID+"/"); ok && len(es) > 0 {
			out[m] = slices.Clone(es) // the shared settings' own
		}
	}
	return out
}

// effortsKept is all without the levels the user didn't keep, in its own
// order; all of them when none of those kept is among them any more (the
// vendor's list changed). A model with none known has those the user gave
// it.
func effortsKept(all, kept []string) []string {
	if len(kept) == 0 {
		return all
	}
	if len(all) == 0 {
		return slices.DeleteFunc(slices.Clone(anyLevels), func(e string) bool { return !slices.Contains(kept, e) })
	}
	out := slices.DeleteFunc(slices.Clone(all), func(e string) bool { return !slices.Contains(kept, e) })
	if len(out) == 0 {
		return all
	}
	return out
}

// SetModelImage says whether a provider's model takes images, in place
// of what its vendor's list says. nil gives that answer back.
func SetModelImage(ref string, images *bool) error {
	return touchedIf(setModelImage(ref, images))
}

func setModelImage(ref string, images *bool) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	if images != nil && !p.serves(model) {
		return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
	}
	if images != nil {
		if vendor, known := vendorSees(p, model); known && *images == vendor {
			images = nil
		}
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if images == nil {
		if _, ok := s.ModelImages[key]; !ok {
			return false, nil
		}
		delete(s.ModelImages, key)
	} else {
		if cur, ok := s.ModelImages[key]; ok && cur == *images {
			return false, nil
		}
		if s.ModelImages == nil {
			s.ModelImages = map[string]bool{}
		}
		s.ModelImages[key] = *images
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// SetModelAPI says which one of a provider's APIs a model is asked on —
// chat, responses, anthropic or gemini — for a relay whose one key serves some of
// its models on one and others on another (01huadalang on Discord: 有的供应商
// 一个 api 里有很多模型但是不同协议); "" leaves it to the vendor's list and
// the URLs the provider has, as before. It must be an API the provider has
// a URL for: a preset's or a subscription's as well as a custom
// provider's, when it has more than one (01huadalang: OpenCode Go's
// deepseek-v4.1-flash answers on Responses too, and magpie asked it on
// chat alone).
func SetModelAPI(ref, api string) error {
	return touchedIf(setModelAPI(ref, api))
}

func setModelAPI(ref, api string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	proto := Protocol(strings.TrimSpace(api))
	if proto == DecideAPI {
		if !p.TakesDecideAPI() {
			return false, fmt.Errorf("%s has no System One URL beside a conversation one to ask %s on: add it under More endpoints first", p.ID, model)
		}
		if !p.serves(model) {
			return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
		}
	} else if proto != "" {
		if !modelAPI(proto) {
			return false, fmt.Errorf("a model's API is chat, responses, anthropic, gemini or decide (System One), not %q", api)
		}
		// a Mistral key's kind decides whether it has Responses: asked
		// here when not known yet, as after a restart, and said plainly
		// when it isn't a Studio key's (mistral_responses.go); whoami's
		// wait (mistralKindWait) bounds it
		if proto == Responses {
			if err := p.MistralResponsesRefused(context.Background()); err != nil {
				return false, err
			}
		}
		if p.Base(proto) == "" {
			return false, fmt.Errorf("%s has no %s URL to ask %s on: add it under More endpoints first", p.ID, proto, model)
		}
		if !p.serves(model) {
			return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
		}
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if s.ModelAPIs[key] == string(proto) {
		return false, nil
	}
	if proto == "" {
		delete(s.ModelAPIs, key)
	} else {
		if s.ModelAPIs == nil {
			s.ModelAPIs = map[string]string{}
		}
		s.ModelAPIs[key] = string(proto)
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// ModelAPI is the API the user said p's model is asked on, when p has a
// URL for it still.
//
// The Providers page asks it of each model of every provider's list, and
// most have no API set: that is looked up first, and the protocols p
// speaks are counted, not listed (a list made for each model was 12 MB of
// what forty polls allocated with real accounts).
func (p Provider) ModelAPI(model string) (Protocol, bool) {
	proto, ok := p.apiSet(model)
	if !ok {
		return "", false
	}
	if proto == DecideAPI {
		return proto, p.TakesDecideAPI()
	}
	n := 0
	for range p.speaking {
		if n++; n == 2 {
			break
		}
	}
	return p.modelAPIAmong(n, proto)
}

// DecideAPI is the API a model is set to be asked on (SetModelAPI) when it
// is a decision model at its provider's System One URL (axelburks on
// Discord: a relay that serves its chat models and its own decision model
// under one key, the decision model named as the relay names it). Such a
// model is a decision model (DecidesModel): a routing group can ask it as
// a turn begins, and it is refused for a conversation, as Jev is.
const DecideAPI Protocol = "decide"

// TakesDecideAPI reports whether p's models can be set to be asked on its
// System One URL: a key's provider with one beside a conversation URL. A
// provider with a System One URL alone asks every model there already; a
// signed-in account, a plugin and a remote magpie say which of theirs
// decide themselves.
func (p Provider) TakesDecideAPI() bool {
	return p.Decides() && !p.DecideOnly() && p.DecideAPIKind()
}

// DecideAPIKind reports whether p is a provider whose models could be set
// to be asked on System One once it has a URL for it there.
func (p Provider) DecideAPIKind() bool {
	return p.Account == nil && !p.IsRemoteMagpie() && !p.IsVertex()
}

// decideSet reports whether the user set p's model to be asked on System
// One, and p takes it.
func (p Provider) decideSet(model string) bool {
	proto, ok := p.apiSet(model)
	return ok && proto == DecideAPI && p.TakesDecideAPI()
}

// decideSetModels are p's models the user set to be asked on System One,
// in id order.
func (p Provider) decideSetModels() []catalog.Model {
	if !p.TakesDecideAPI() {
		return nil
	}
	var out []catalog.Model
	for k, v := range heldSettings().ModelAPIs {
		if m, ok := strings.CutPrefix(k, p.ID+"/"); ok && Protocol(v) == DecideAPI {
			out = append(out, catalog.Model{ID: m})
		}
	}
	slices.SortFunc(out, func(a, b catalog.Model) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// WithModelAPIs returns a copy of p whose per-model API overrides take
// precedence over saved settings for in-memory probes (testing a model in the
// editor after changing its API and before clicking Save). An empty protocol
// clears a saved override back to Auto.
func (p Provider) WithModelAPIs(apis map[string]Protocol) Provider {
	if len(apis) == 0 {
		return p
	}
	p.modelAPIs = maps.Clone(apis)
	return p
}

// apiSet is the API the user set model to be asked on, false with
// none.
func (p Provider) apiSet(model string) (Protocol, bool) {
	if proto, ok := p.modelAPIs[model]; ok {
		return proto, proto != ""
	}
	var proto Protocol
	if s := heldSettingsRef(); s != nil {
		proto = Protocol(s.ModelAPIs[p.ID+"/"+model])
	} else {
		proto = Protocol(heldSettings().ModelAPIs[p.ID+"/"+model])
	}
	return proto, proto != ""
}

// modelAPIAmong is ModelAPI with the number of protocols p speaks (up to
// two) and the one set found already.
func (p Provider) modelAPIAmong(speaks int, proto Protocol) (Protocol, bool) {
	// Vertex AI's model id says its one API (ListedAPIs)
	if speaks < 2 || p.IsVertex() {
		return "", false
	}
	if !modelAPI(proto) || p.Base(proto) == "" {
		return "", false
	}
	return proto, true
}

// modelAPI is whether proto is one a model can be set to be asked on: the
// three magpie translates between, and a Gemini URL's generateContent
// (Kayphoon on Discord: a custom provider's Gemini format, which a model's
// own choice didn't offer)
func modelAPI(proto Protocol) bool {
	return slices.Contains(Protocols, proto) || proto == Gemini
}

// ModelPref is what the provider editor's Model settings changed of one
// model, sent with its Save: each part left nil is as it was. Name "" gives
// the model its own name back, Efforts [] all its levels, OwnImages the
// vendor's answer for whether it sees images, API "" every API the
// provider has for it, Same "" its own id to merge it with other
// vendors' by (see setModelSame), OwnPrice its list price again in
// place of Price, what the user said it costs (SetModelPrice, #819), and
// Kind "" what its vendor's list says it makes (SetModelKind, #1399).
type ModelPref struct {
	Name    *string   `json:"name,omitempty"`
	Efforts *[]string `json:"efforts,omitempty"`
	// Reasonless, set, is SetModelReasonless's word: true for no
	// reasoning ask, false to take that back
	Reasonless *bool          `json:"reasonless,omitempty"`
	Images     *bool          `json:"images,omitempty"`
	OwnImages  bool           `json:"ownImages,omitempty"`
	API        *string        `json:"api,omitempty"`
	Same       *string        `json:"same,omitempty"`
	Price      *catalog.Price `json:"price,omitempty"`
	OwnPrice   bool           `json:"ownPrice,omitempty"`
	// Kind is what the model makes, as SetModelKind takes it: "image",
	// "video", "speech", "transcription", or "" for what its vendor's
	// list and name say (#1399)
	Kind *string `json:"kind,omitempty"`
	// ID is the id the model is listed by at its provider, as SetModelID
	// takes it: "" for the provider's own. It is applied after every
	// other change of the save, so those go with the model to its id.
	ID *string `json:"id,omitempty"`
	// Headers are the model's own request headers, as SetModelHeaders
	// takes them, in place of those it had: none takes them away
	Headers *map[string]string `json:"headers,omitempty"`
	// System is the model's own system prompt, as SetModelSystemPrompt
	// takes it, in place of the one it had: "" takes it away
	System *string `json:"system,omitempty"`
	// Tier is the model's own speed, as SetModelTier: "" usual, "priority"
	// or "ultrafast".
	Tier *string `json:"tier,omitempty"`
	// Note is the model's own one-line note, as SetModelNote: shown in
	// Claude Desktop's model menu only.
	Note *string `json:"note,omitempty"`
	// Override is the reasoning levels the model takes, in place of its
	// vendor's list's (#8107), as `magpie model spec --reasoning-override`
	// takes them: none gives the vendor's back
	Override *[]string `json:"override,omitempty"`
	// FastOffered, set, is SetModelFastOffered's word: true for a model
	// that serves Fast though its vendor's list offers no tier
	FastOffered *bool `json:"fastOffered,omitempty"`
	// Upstream is the provider at OpenRouter the model is sent to, as
	// SetModelUpstream takes it: "" for OpenRouter's own choice
	Upstream *string `json:"upstream,omitempty"`
	// Proxy is the model's own way out, as SetModelProxy takes it: "" for
	// the provider's
	Proxy *string `json:"proxy,omitempty"`
	// EffortBy is the decision model that picks the model's reasoning for
	// each turn, as SetModelEffortBy takes it: "" for the agent's
	EffortBy *string `json:"effortBy,omitempty"`
}

// SetModelPrefs makes the changes to a provider's models, by model id, as
// SetModelName, SetModelEfforts, SetModelImage, SetModelAPI and
// setModelSame do, and tells the agents
// once, after them all, rather than once a change. It stops at the first
// that fails, telling the agents of those made before it.
func SetModelPrefs(pid string, prefs map[string]ModelPref) error {
	changed := false
	set := func(c bool, err error) error {
		changed = changed || c
		return err
	}
	err := func() error {
		for _, model := range slices.Sorted(maps.Keys(prefs)) {
			m, ref := prefs[model], pid+"/"+model
			// the API it is asked on first, which says whether it can be
			// given Persistent (CanSayPersistent)
			if m.API != nil {
				if err := set(setModelAPI(ref, *m.API)); err != nil {
					return err
				}
			}
			// a tick of Persistent beside an API with no word for it goes
			// without saying, as a level kept from before does: the page
			// greys it once that API is picked
			for _, l := range []**[]string{&m.Override, &m.Efforts} {
				if *l == nil || !slices.Contains(**l, PersistentEffort) {
					continue
				}
				if p, id, err := splitRef(ref); err == nil {
					*l = new(p.Sayable(id, **l))
				}
			}
			// then the levels it takes: those it keeps are of them
			if m.Override != nil {
				if err := set(setModelEffortOverride(ref, *m.Override)); err != nil {
					return err
				}
			}
			if m.FastOffered != nil {
				if err := set(setModelFastOffered(ref, *m.FastOffered)); err != nil {
					return err
				}
			}
			if m.Name != nil {
				if err := set(setModelName(ref, *m.Name)); err != nil {
					return err
				}
			}
			if m.Efforts != nil {
				if err := set(setModelEfforts(ref, *m.Efforts)); err != nil {
					return err
				}
			}
			if m.Reasonless != nil {
				if err := set(setModelReasonless(ref, *m.Reasonless)); err != nil {
					return err
				}
			}
			if m.Images != nil || m.OwnImages {
				images := m.Images
				if m.OwnImages {
					images = nil
				}
				if err := set(setModelImage(ref, images)); err != nil {
					return err
				}
			}
			if m.Same != nil {
				if err := set(setModelSame(ref, *m.Same)); err != nil {
					return err
				}
			}
			// nor are a model's headers, which go on its requests alone
			if m.Headers != nil {
				if _, err := setModelHeaders(ref, *m.Headers); err != nil {
					return err
				}
			}
			// nor is its own system prompt, which the gateway adds to
			// its requests
			if m.System != nil {
				if _, err := setModelSystemPrompt(ref, *m.System); err != nil {
					return err
				}
			}
			// nor is its note, which only the gateway's model list reads
			if m.Note != nil {
				if _, err := setModelNote(ref, *m.Note); err != nil {
					return err
				}
			}
			// nor is its speed, which the gateway reads for each request
			if m.Tier != nil {
				if _, err := setModelTier(ref, *m.Tier); err != nil {
					return err
				}
			}
			// nor is its upstream at OpenRouter, read for each request
			if m.Upstream != nil {
				if _, err := setModelUpstream(ref, *m.Upstream); err != nil {
					return err
				}
			}
			// nor is its proxy, read for each request (modelproxy.go)
			if m.Proxy != nil {
				if _, err := setModelProxy(ref, *m.Proxy); err != nil {
					return err
				}
			}
			// nor is who picks its reasoning, read for each request
			// (modeleffortby.go)
			if m.EffortBy != nil {
				if _, err := setModelEffortBy(ref, *m.EffortBy); err != nil {
					return err
				}
			}
			// nor is what a model makes: its chat list stays as it was,
			// and the gateway reads it for each request (#1399)
			if m.Kind != nil {
				if _, err := setModelKind(ref, *m.Kind); err != nil {
					return err
				}
			}
			// a price isn't what an agent picks a model by: the agents
			// aren't told of it
			if m.Price != nil || m.OwnPrice {
				price := m.Price
				if m.OwnPrice {
					price = nil
				}
				if err := SetModelPrice(ref, price); err != nil {
					return err
				}
			}
		}
		return setModelIDs(pid, prefs, set)
	}()
	return touchedIf(changed, err)
}

// setModelIDs gives the models of one save the ids it lists them by
// (ModelPref.ID), after everything else it changed. Two of them given one
// id are refused before either is: one id is one model of a provider.
func setModelIDs(pid string, prefs map[string]ModelPref, set func(bool, error) error) error {
	to := map[string]string{}
	for _, model := range slices.Sorted(maps.Keys(prefs)) {
		id := prefs[model].ID
		if id == nil {
			continue
		}
		want := strings.TrimSpace(*id)
		if want == "" {
			continue
		}
		if other, ok := to[want]; ok {
			return fmt.Errorf("%s and %s can't both be listed as %s: one id is one model of a provider", other, model, want)
		}
		to[want] = model
	}
	for want, model := range to {
		if other := prefs[want].ID; other != nil && want != model && strings.TrimSpace(*other) != want {
			return fmt.Errorf("%s is listed as another id in the same save that gives its id to %s: save one, then the other", want, model)
		}
	}
	for _, model := range slices.Sorted(maps.Keys(prefs)) {
		if id := prefs[model].ID; id != nil {
			if _, c, err := setModelID(pid+"/"+model, *id); set(c, err) != nil {
				return err
			}
		}
	}
	return nil
}

// setModelSame says which model a provider's model, spelt "provider/model",
// is the same as, for one a vendor names its own way (Volcengine Ark's
// dated ids, kyzhouxu on #583): the routing groups magpie finds merge it
// with that model from every other provider (autoGroups), and a call to
// it no list prices is costed at that model's maker's price (SamePriceIn,
// #2344). The name is a
// model's id as any vendor spells it ("deepseek-v4.1-flash", or with a
// vendor's prefix); "" — or a name that is the model's own however spelt —
// merges it by its own id again.
func setModelSame(ref, same string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	same = strings.TrimSpace(same)
	if len([]rune(same)) > 80 {
		return false, errors.New("the model a model is the same as is at most 80 characters")
	}
	if same != "" && Slug(sameModel(same)) == "" {
		return false, fmt.Errorf("%q names no model: give a model's id, as deepseek-v4.1-flash", same)
	}
	if sameModel(same) == sameModel(model) {
		same = "" // its own id: merged by it already
	}
	if same != "" && !p.serves(model) {
		return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if s.ModelSameAs[key] == same {
		return false, nil
	}
	if same == "" {
		delete(s.ModelSameAs, key)
	} else {
		if s.ModelSameAs == nil {
			s.ModelSameAs = map[string]string{}
		}
		s.ModelSameAs[key] = same
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// priceLinksKey names the models the user said a model is the same as or
// priced like (settings' ModelSameAs: the provider editor's Same as and
// Usage's Set price…), "" with none. A model no list prices is counted at
// that one's whole price, cache read and write included (SamePriceIn), so
// a cache of costs keyed on it prices past calls again when a link is
// made, changed or taken away: Usage → Requests kept such calls unpriced
// (StudyingPython on X). It is in KeyRatesKey, as the request index's own
// files are what its disk cache is named by (rowSource).
func priceLinksKey() string {
	same := heldSettings().ModelSameAs
	if len(same) == 0 {
		return ""
	}
	b, _ := json.Marshal(same)
	return "|same:" + string(b)
}

// SetPriceLike says a model from any provider costs what another model's
// maker sells it at: the Usage page's Set price… for a model a relay
// renamed, which no list prices (Kelen_Yc on X: gemini-4-neon-cc-format,
// claude-opus-5-5-medium-thinking). It is kept as the model's "same as"
// at its "*/" key (settings' ModelSameAs, PriceLikeIn) and read last, after
// a price the user set and every list price (SamePriceIn), so it never
// stands over one; the price follows the maker's when that changes. ""
// takes it away. like must be a model whose maker's price magpie knows.
func SetPriceLike(model, like string) error {
	model, like = strings.TrimSpace(model), strings.TrimSpace(like)
	if model == "" || strings.HasPrefix(model, settings.AnyProvider) {
		return errors.New("name one model")
	}
	if len([]rune(like)) > 80 {
		return errors.New("the model a model is priced like is at most 80 characters")
	}
	if like != "" {
		if sameModel(like) == sameModel(model) {
			return fmt.Errorf("%s can't be priced like itself", model)
		}
		if _, ok := MakerPrice(like); !ok {
			return fmt.Errorf("no maker's price is known for %q", like)
		}
	}
	s := settings.Load()
	key := AnyPriceKey(model)
	if s.ModelSameAs[key] == like {
		return nil
	}
	if like == "" {
		delete(s.ModelSameAs, key)
	} else {
		if s.ModelSameAs == nil {
			s.ModelSameAs = map[string]string{}
		}
		s.ModelSameAs[key] = like
	}
	return settings.Save(s)
}

// ImageOverride is the user's answer for whether pid's model takes images.
func ImageOverride(pid, model string) (bool, bool) {
	return ImageOverrideIn(*heldSettings(), pid, model)
}

// ImageOverrideIn is ImageOverride from settings s already read: a list of
// many models reads them once, not for each (lml on Discord, Windows).
func ImageOverrideIn(s settings.Settings, pid, model string) (bool, bool) {
	v, ok := s.ModelImages[pid+"/"+model]
	return v, ok
}

// ApplyImage is what magpie tells of model: the user's answer when they
// gave one, else images as the vendor's list has it (known is that list's
// explicit answer, nil when it didn't say).
func ApplyImage(pid, model string, images bool, known *bool) (bool, *bool) {
	if v, ok := ImageOverride(pid, model); ok {
		return v, &v
	}
	return images, known
}

// vendorSees is whether p's list says model takes images, and whether it
// said so at all.
func vendorSees(p *Provider, model string) (bool, bool) {
	for _, m := range p.Available() {
		if m.ID != model {
			continue
		}
		if m.ImageInput != nil {
			return *m.ImageInput, true
		}
		return m.Images || catalog.SeesImages(m.ID), false
	}
	return false, false
}

// renameModelPrefs moves the names, levels, image answers and everything
// else the user said of a provider's models to the id it has now. The
// settings walk their per-model maps themselves — settings.RenamePerModel,
// by the convention a Model* field of type map[string]X — and move each of
// them whether or not the ones before it moved anything, so a map added to
// them later is moved as well and there is nothing here to write for it.
func renameModelPrefs(s *settings.Settings, from, to string) bool {
	moved := s.RenamePerModel(from, to)
	// the models a user has hidden from a picker are keyed by provider as
	// well, and are not one of the per-model preference maps: they say
	// which models are shown, not what a model is called or costs
	// (and so is the order they are listed in, the ones picked for an agent
	// shown only its picks, and the ones sent fast or Ultrafast)
	hidden := false
	for _, m := range []map[string][]string{s.HiddenModels, s.PickedModels, s.OrderedModels, s.FastPicks, s.UltraPicks} {
		for _, ids := range m {
			for i, id := range ids {
				if rest, ok := strings.CutPrefix(id, from+"/"); ok {
					ids[i], hidden = to+"/"+rest, true
				}
			}
		}
	}
	// and the fallbacks every provider goes on to name it by provider too
	// (a copy: the loaded slice may be the one settings.Shared reads)
	fell := false
	if slices.ContainsFunc(s.Fallback, func(id string) bool { return strings.HasPrefix(id, from+"/") }) {
		var out []string
		for _, id := range s.Fallback {
			if rest, ok := strings.CutPrefix(id, from+"/"); ok {
				id = to + "/" + rest
			}
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		s.Fallback, fell = out, true
	}
	// and the decision models that pick a model's reasoning name it too
	decides := mapEffortDeciders(s, func(m string) string { return renamedRef(m, from, to) })
	// and every other setting that picks or lists the provider by its id
	// (moveProviderRefs): the models turned off, those picked for a job,
	// the searchers, the tray's and Usage page's cards (#8934)
	renamed := moveProviderRefs(s, from, to)
	return moved || hidden || fell || decides || renamed
}

// Label is how an agent's list names the entry: its name (the user's own,
// when they gave one, else the vendor's) with its provider's after it, or
// "routing group" for a group's — dropped only when a name of the user's
// own already carries the provider's, so it isn't said twice.
//
// A Remote magpie's model, with its upstream names on (UpstreamProviders), is
// named by its name there alone and the provider serving it there after
// this one's: "Claude Sonnet 5 · Office › RelayA" (lcc580 on X).
func (e Entry) Label() string {
	name, by, said := e.labelParts()
	if said {
		return name
	}
	return name + " · " + by
}

// firstLabel is Label with the provider's before the name (SuffixFirst):
// "DeepSeek · DeepSeek V4", "Routing group · Sol". An agent's picker that
// sorts by name puts each provider's together, and one that cuts a long
// name at its end keeps the provider (Sinian__ on X).
func (e Entry) firstLabel() string {
	name, by, said := e.labelParts()
	if said {
		return name
	}
	if e.Group != "" {
		by = "Routing group"
	}
	return by + " · " + name
}

// labelParts are what Label is made of: the name, its provider's (or
// "routing group"), and whether the name, one the user gave, carries the
// provider's already, so it is said alone.
func (e Entry) labelParts() (name, by string, said bool) {
	by, name = e.Provider.Shown(), cmp.Or(e.Listed, e.Name)
	if e.Group != "" {
		by = "routing group"
	} else if up := e.upstream(); up != "" {
		by = e.Provider.Shown() + " › " + up
		if e.Default == "" {
			name = e.PlainName()
		}
	}
	return name, by, e.Default != "" && strings.Contains(strings.ToLower(name), strings.ToLower(by))
}

// ProviderLabel is the provider's name as Label writes it after the
// model's, for a list that shows the two apart (the chat page's picker):
// "" for a routing group, and for a name of the user's own that carries it
// already.
func (e Entry) ProviderLabel() string {
	if _, by, said := e.labelParts(); !said && e.Group == "" {
		return by
	}
	return ""
}

// upstream is the provider a Remote magpie's model is served by there,
// when its upstream names are on and that magpie's list said which; ""
// otherwise (a magpie from before magpie_by says none).
func (e Entry) upstream() string {
	if e.Group != "" || !e.Provider.UpstreamProviders || !e.Provider.IsRemoteMagpie() {
		return ""
	}
	return cmp.Or(e.ByShown, e.By)
}

// ServedBy is the provider this magpie's list tells another magpie serves
// the entry (magpie_by): its own provider, or, for a model it has from a
// magpie further on, the one there, the first in the chain; "routing
// group" for a group's.
func (e Entry) ServedBy() string {
	switch {
	case e.Group != "":
		return catalog.ByGroup
	case e.Provider.IsRemoteMagpie() && e.By != "":
		return e.By
	}
	return e.Provider.Name
}

// ServedByShown is ServedBy as this magpie's own lists say it
// (magpie_by_shown): the name the user gave a subscription (Provider.Shown).
func (e Entry) ServedByShown() string {
	switch {
	case e.Group != "":
		return catalog.ByGroup
	case e.Provider.IsRemoteMagpie() && e.By != "":
		return cmp.Or(e.ByShown, e.By)
	}
	return e.Provider.Shown()
}

// RemoteGroup reports whether the entry is one of a Remote magpie's
// routing groups, as its list said (magpie_by): a model of that provider
// here, which the GUI draws with the routing groups (maohy915 on X).
func (e Entry) RemoteGroup() bool {
	return e.Group == "" && e.Provider != nil && e.Provider.IsRemoteMagpie() && e.By == catalog.ByGroup
}

// LocalServer is the logo of the server on one of the user's computers
// that runs the entry's model: its provider's, one of KindLocal here
// (Ollama, LM Studio, oMLX, ...), or, for a Remote magpie's model, the
// one its list said runs it there (magpie_local), through a chain of
// magpies too. "" for a vendor's, a relay's or a routing group's. This
// magpie's list tells another magpie it (magpie_local), whose GUI draws
// those models apart from that magpie's others (maohy915 on X:
// 远程magpie中Ollama的还没有单独列出).
func (e Entry) LocalServer() string {
	if e.Group != "" || e.Provider == nil || e.RemoteGroup() {
		return ""
	}
	if e.Provider.IsRemoteMagpie() {
		return e.Local
	}
	p := Preset(e.Provider.Preset)
	if p == nil || p.Kind != KindLocal {
		return ""
	}
	// a picture of the user's own (file:) is on this computer alone
	if ic := e.Provider.Icon; ic != "" && !strings.HasPrefix(ic, "file:") {
		return ic
	}
	return cmp.Or(p.Icon, "generic")
}

// Labels are how an agent's list names each of es, in order: as Label, or,
// when the user wants names plain (settings' PlainNames, #335), by the
// name alone — but for two or more models the list would call the same,
// which keep their provider's after it to tell them apart, and a routing
// group named as anything else in the list (the group found for a model,
// with that model left in it), which keeps "· routing group" while the
// model it is named as stays plain. With
// their own names plain (PlainOwnNames, #92), a name the user gave — a
// model's, or a routing group's they made (#868: "· routing group" was
// what an agent's narrow menu cut off) — is that name just as they wrote
// it, but for two the list would call the same, and the rest keep Label's.
func Labels(es []Entry) []string { return LabelsFor("", es) }

// LabelsFor is Labels as the agent of that id's lists name es: by its own
// Provider in model names (settings.AgentSuffix, KillTry27355 on X: one
// agent's narrow menu wants names plain while another's wants the
// provider), else by the one for every agent. "" is every agent's.
func LabelsFor(agent string, es []Entry) []string {
	mode := suffixModeOf(*heldSettings(), agent)
	switch mode {
	case SuffixID:
		return idLabels(es)
	case SuffixFirst:
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = e.firstLabel()
		}
		return out
	}
	out := make([]string, len(es))
	plain := mode == SuffixOff
	own := mode == SuffixOwn
	// models and groups by name: a group is told apart by its "· routing
	// group", so a model it shares a name with stays plain (nb5p on
	// Discord: one relay's GPT-6.1 Terra kept "· MyGateway" beside the
	// group found for it while its GPT-6.1 Sol had none)
	var named map[string]NameCount
	if plain || own {
		named = countNames(es)
	}
	for i, e := range es {
		out[i] = e.Label()
		mine := own && (e.Default != "" || e.Named)
		name := e.PlainName()
		if !(plain || mine) || name == "" {
			continue
		}
		// a Remote magpie's model named by its provider there keeps it
		// under Off too: the user turned that on for this one (lcc580)
		if e.upstream() != "" && !mine {
			continue
		}
		if n := named[strings.ToLower(name)]; e.Group == "" && n.Models == 1 || e.Group != "" && n.Models == 0 && n.Groups == 1 {
			out[i] = name
		}
	}
	return out
}

// VendorLabels are labels, what LabelsFor(agent, es) gave, with no name in
// them that the user gave a subscription (Provider.Shown): its vendor's
// stands there. For where a model's label goes into what a model reads
// (Codex writes its description into spawn_agent's), and for another
// magpie, which is told both.
func VendorLabels(agent string, es []Entry, labels []string) []string {
	var named []Entry
	of := map[*Provider]*Provider{} // one copy a provider, not one a model
	for i, e := range es {
		shown := e.Provider != nil && e.Provider.ShownAs != ""
		if !shown && e.Listed == "" && e.ByShown == "" {
			continue
		}
		if named == nil {
			named = slices.Clone(es)
		}
		if shown {
			p := of[e.Provider]
			if p == nil {
				q := *e.Provider
				q.ShownAs = ""
				p, of[e.Provider] = &q, &q
			}
			e.Provider = p
		}
		e.Listed, e.ByShown = "", ""
		named[i] = e
	}
	if named == nil {
		return labels
	}
	return LabelsFor(agent, named)
}

// NameCount is how many of the models, and how many of the routing
// groups, an agent's list shows by one name (Entry.PlainName, in lower
// case). Under Off and Not on names I set, a model's name stands alone
// only when Models is 1, and a group's only when Models is 0 and Groups
// 1: the others keep their provider's or "· routing group" to be told
// apart (LabelsFor).
type NameCount struct {
	Models int `json:"models,omitempty"`
	Groups int `json:"groups,omitempty"`
}

func countNames(es []Entry) map[string]NameCount {
	out := map[string]NameCount{}
	for _, e := range es {
		k := strings.ToLower(e.PlainName())
		n := out[k]
		if e.Group == "" {
			n.Models++
		} else {
			n.Groups++
		}
		out[k] = n
	}
	return out
}

// NamesListed is NameCount for each name the agent of that id's list
// shows ("" every agent's), for magpie's window to say what a group or a
// model is called there: the Routing page said a group named as a model
// was listed as its name alone, under Off, while the agents' lists said
// "GPT 6.1 Sol · routing group" (an X user). Kept with the catalog it
// counts (keptOf), shared and only for reading: counted again for every
// Providers poll, it was ~6% of what the page allocated.
func NamesListed(agent string) map[string]NameCount {
	return keptOf("names-listed\x00"+agent, func() map[string]NameCount {
		return countNames(catalogKept(agent).shown)
	})
}

// idLabels are Labels by the ids models are asked for by (SuffixID,
// #8645: "codex/gpt-5.5", not "GPT-5.5 · ChatGPT"), a routing group's
// too, "auto/sol" or "group/<id>". A name the user gave a model is still
// that name as they wrote it, over the setting, as the issue asked; but
// for one the list has twice, or as another's id, which is named by its
// id too.
func idLabels(es []Entry) []string {
	out := make([]string, len(es))
	n := map[string]int{}
	for _, e := range es {
		n[strings.ToLower(e.ID)]++
		if e.Default != "" {
			n[strings.ToLower(e.Name)]++
		}
	}
	for i, e := range es {
		out[i] = e.ID
		if e.Default != "" && e.Name != "" && n[strings.ToLower(e.Name)] == 1 {
			out[i] = e.Name
		}
	}
	return out
}

// ShownName is what magpie's own window, TUI and lists call the model of
// that ref (provider/model) whose name is name: name itself, or, with
// Model IDs as names on (settings.IDNames), the ref, as idLabels names it
// in the agents' lists. #8645: imty42 kept 500 names of the form
// "codex/gpt-5.5": "codex/gpt-5.5" to see in magpie what those lists
// show. A name the user gave the model is kept, as it is there. A routing
// group keeps its name: the user gave it on the Routing page, and its id
// (group/<slug>) is made from it. s is the settings, read once for a list.
func ShownName(s settings.Settings, ref, name string) string {
	pid, model, ok := strings.Cut(ref, "/")
	if !s.IDNames || !ok || IsGroupRef(ref) {
		return name
	}
	if n, ok := modelNameIn(s.ModelNames, pid, model); ok {
		return n
	}
	return ref
}

// Shown is ShownName for the entry: its Name, or under Model IDs as names
// its ID, unless the user named it or it is a routing group.
func (e Entry) Shown(s settings.Settings) string {
	if !s.IDNames || e.Default != "" || e.Group != "" {
		return cmp.Or(e.Listed, e.Name)
	}
	return e.ID
}

// AgentNamed is the catalog id of the one model the agent of that id's
// list names name (LabelsFor), for an agent that asks for a model by the
// name its list shows: WorkBuddy shows a model's id after its name
// ("GLM-5.3:workbuddy/glm-5.3", elis_pina on X), so with the provider left
// out of the names it is given the name as the id too. A name of now goes
// before one it was given before (NoteNamesGiven), which a conversation
// started then still asks for, and a model's own id before that. false
// when no model shown, or more than one, is named so and none was.
func AgentNamed(agent, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	shown := catalogKept(agent).shown
	id, n := "", 0
	for i, l := range LabelsFor(agent, shown) {
		if l == name {
			id, n = shown[i].ID, n+1
		}
	}
	if n == 1 {
		return id, true
	}
	id = NameGiven(agent, name)
	if id == "" || slices.ContainsFunc(shown, func(e Entry) bool { return e.ID == name }) ||
		!slices.ContainsFunc(shown, func(e Entry) bool { return e.ID == id }) {
		return "", false
	}
	return id, true
}

// PlainName is the entry's name alone: a remote magpie's model's without
// the provider its list put after it by that magpie's own setting, which
// this one's Provider in model names Off leaves out as well (ARNO on
// Discord: "· Relay A" and "· routing group" stayed under Off).
func (e Entry) PlainName() string { return cmp.Or(e.Plain, e.Name) }

// Thinks is whether the model thinks, as /v1/models says it and every
// agent's list is told it: a model with levels, or one marked Reasoning
// with a thinking switch alone. An export that read the levels alone
// marked Trae CN's kimi-k3-max, which always thinks and has no levels
// magpie knows, not reasoning for Pi, and `magpie pi effort high` was
// clamped to off (#2380).
func (e Entry) Thinks() bool { return e.Reasoning || len(e.Efforts) > 0 }

// The ways the agents' lists name models (SuffixMode): every name with its
// provider's after it, as by default; all but the names the user gave
// models (#92); none (#335); each model by its id instead of its name
// (#8645); or every name with its provider's before it, so an agent's
// picker that sorts by name keeps each provider's together (Sinian__ on
// X). The ids the agents ask for are the same in each.
const (
	SuffixOn    = "on"
	SuffixOwn   = "own"
	SuffixOff   = "off"
	SuffixID    = "id"
	SuffixFirst = "first"
)

// SuffixMode is how the agents' lists name models: SuffixOn, SuffixOwn,
// SuffixOff, SuffixID or SuffixFirst.
func SuffixMode() string { return suffixModeOf(settings.Load(), "") }

// SuffixModeFor is how the lists of the agent of that id name models: its
// own mode (AgentSuffix), else SuffixMode.
func SuffixModeFor(agent string) string { return suffixModeOf(settings.Load(), agent) }

// AgentSuffix is the agent's own mode, "" when it follows every agent's.
func AgentSuffix(agent string) string {
	return settings.Shared().AgentSuffix[suffixKey(agent)]
}

// suffixKey is the id an agent's own mode is kept by: a WSL copy and a
// named profile (omp#work) keep their lists by the agent's, as
// Agent.ListsFor does
func suffixKey(agent string) string {
	id, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(agent)), "@wsl:")
	id, _, _ = strings.Cut(id, "#")
	return id
}

func suffixModeOf(s settings.Settings, agent string) string {
	if agent != "" {
		switch m := s.AgentSuffix[suffixKey(agent)]; m {
		case SuffixOn, SuffixOwn, SuffixOff, SuffixID, SuffixFirst:
			return m
		}
	}
	switch {
	case s.IDNames:
		return SuffixID
	case s.ProviderFirst:
		return SuffixFirst
	case s.PlainNames:
		return SuffixOff
	case s.PlainOwnNames:
		return SuffixOwn
	}
	return SuffixOn
}

// SetAgentSuffix gives the agent of that id a Provider in model names of
// its own, mode (SuffixOn, SuffixOwn, SuffixOff, SuffixID or SuffixFirst), over the one for every
// agent; "" takes it away, and the agent follows that one again. The
// agents are told when it changes.
func SetAgentSuffix(agent, mode string) error {
	agent = suffixKey(agent)
	if agent == "" {
		return errors.New("no agent")
	}
	switch mode {
	case "", SuffixOn, SuffixOwn, SuffixOff, SuffixID, SuffixFirst:
	default:
		return fmt.Errorf("provider in model names: on, own, off, id, first or \"\" for every agent's, not %q", mode)
	}
	s := settings.Load()
	if s.AgentSuffix[agent] == mode {
		return nil
	}
	s.AgentSuffix = maps.Clone(s.AgentSuffix)
	if mode == "" {
		delete(s.AgentSuffix, agent)
	} else {
		if s.AgentSuffix == nil {
			s.AgentSuffix = map[string]string{}
		}
		s.AgentSuffix[agent] = mode
	}
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// SetSuffixMode has the agents' model lists name models as mode says (see
// Labels), and the agents told when it changes. SuffixID and SuffixFirst
// keep the mode they are set over (IDNames or ProviderFirst beside
// PlainNames and PlainOwnNames), so turning one off in Settings' Advanced
// gives the names back as they were; any other mode turns both off, and
// each turns the other off.
func SetSuffixMode(mode string) error {
	s := settings.Load()
	plain, own, ids, first := s.PlainNames, s.PlainOwnNames, false, false
	switch mode {
	case SuffixOn:
		plain, own = false, false
	case SuffixOwn:
		plain, own = false, true
	case SuffixOff:
		plain, own = true, false
	case SuffixID:
		ids = true
	case SuffixFirst:
		first = true
	default:
		return fmt.Errorf("provider in model names: on, own, off, id or first, not %q", mode)
	}
	if s.PlainNames == plain && s.PlainOwnNames == own && s.IDNames == ids && s.ProviderFirst == first {
		return nil
	}
	s.PlainNames, s.PlainOwnNames, s.IDNames, s.ProviderFirst = plain, own, ids, first
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// SetCodexAgentsV1 turns settings.CodexAgentsV1 on or off, and has Codex's
// lists written and asked for again.
func SetCodexAgentsV1(on bool) error {
	s := settings.Load()
	if s.CodexAgentsV1 == on {
		return nil
	}
	s.CodexAgentsV1 = on
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// SetCodexAutoReview sets settings.CodexAutoReview, the model Codex's
// auto-review runs on ("" for Codex's own pick), and has Codex's lists
// written and asked for again.
func SetCodexAutoReview(id string) error {
	s := settings.Load()
	if s.CodexAutoReview == id {
		return nil
	}
	s.CodexAutoReview = id
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// SetCodexImages sets settings.CodexImages, where Codex's own image tool
// draws: "" on the ChatGPT accounts, settings.CodexImagesSession on the
// conversation's provider, or an image model's id.
func SetCodexImages(id string) error {
	s := settings.Load()
	if s.CodexImages == id {
		return nil
	}
	s.CodexImages = id
	return settings.Save(s)
}

// SetCodexAsyncCompact sets Codex's background compaction
// (settings.CodexAsyncCompact) and the share of a model's window it starts
// at, 1–100 or 0 for Codex's own, and has Codex's config written again.
func SetCodexAsyncCompact(on bool, percent int) error {
	if percent < 0 || percent > 100 {
		return fmt.Errorf("Codex compacts in the background past 1 to 100%% of a model's window, not %d%%", percent)
	}
	s := settings.Load()
	if s.CodexAsyncCompact == on && s.CodexAsyncCompactPercent == percent {
		return nil
	}
	s.CodexAsyncCompact, s.CodexAsyncCompactPercent = on, percent
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// SetFullContext turns settings.FullContext on or off: Codex and Claude
// Code are told a model's whole window, or the working one, again. Either
// way Default window (settings.DefaultWindow) is off.
func SetFullContext(on bool) error {
	return setWholeWindow(on, false)
}

// SetDefaultWindow has Codex, Claude Code and Grok Build told each model
// the window its list gives by default, with no working window over it and
// not the most it takes (settings.DefaultWindow): Long conversations'
// Default window.
func SetDefaultWindow() error {
	return setWholeWindow(true, true)
}

func setWholeWindow(on, listed bool) error {
	s := settings.Load()
	if s.FullContext == on && s.DefaultWindow == listed {
		return nil
	}
	s.FullContext, s.DefaultWindow = on, listed
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// SetPlainNames has the agents' model lists name models by their names
// alone (see Labels), or with their providers' again, and the agents told.
func SetPlainNames(on bool) error {
	if on {
		return SetSuffixMode(SuffixOff)
	}
	return SetSuffixMode(SuffixOn)
}

// ModelNames are the names the user gave the provider's models, by model id.
func (p Provider) ModelNames() map[string]string {
	out := map[string]string{}
	for k, n := range settings.Shared().ModelNames {
		if m, ok := strings.CutPrefix(k, p.ID+"/"); ok && n != "" {
			out[m] = n
		}
	}
	return out
}

// EffortsOf is the reasoning levels one of a provider's listed models has,
// before any the user left out.
func EffortsOf(m catalog.Model) []string { return effortsOf(m) }

// serves reports whether model is one of the provider's, listed or exposed:
// a name given to a model it doesn't have would never be shown.
func (p Provider) serves(model string) bool {
	avail := p.Available() // read once: Exposed would read it again
	if _, ok := modelOf(avail, model); ok {
		return true
	}
	_, ok := modelOf(p.ExposedOf(avail), model)
	return ok
}

// ServesModel is whether the provider really serves model, listed or
// exposed: the question SetUpstreamName asks before it keeps a name for
// one, and the same one, since a name given for a model the provider does
// not serve is a request magpie would never send it. It is the answer a
// caller told to take a name off needs as well: a model the provider has
// nothing like is not asked for by any name, so reporting which one is in
// force for it would say magpie asks for a model it does not know.
func ServesModel(p Provider, model string) bool { return p.serves(model) }

// UpstreamName is the name to send a provider for one of its models: the one
// the user gave, for the model or for every model of that provider, else the
// name magpie knows the model by. Every "*" in the name the user gave is that
// model, wherever it stands: "vendor-c/*" for a provider's every model sends
// vendor-c/model-3 for model-3, so one name covers a relay that namespaces
// its models and still asks for each of them by its own, and "vendor/*/pro"
// sends vendor/model-3/pro. A name with no "*" in it is that one name for
// every model of the key, which is the right answer only for a relay that
// does serve them all alike.
//
// The two are deliberately different things. Everything a user or an agent
// sees — the catalog, the routing groups' membership, what a call is recorded
// and priced as — is in magpie's name for the model, so a rename upstream
// never renames a model here. Only the request that goes out carries the
// vendor's name, and what a reply says answered is compared with it, so a
// model asked for by the name the vendor serves it under is not read as
// another one.
//
// A relay's effort family offered as one model (effort_variants.go) is
// asked for by the id of its default effort, as a request with no effort
// is (Provider.SentIDAt): the Test button and the key check try the id the
// relay lists.
func UpstreamName(p Provider, model string) string {
	return UpstreamNameAsIn(settings.Load().Wires(), p.ID, model, p.SentIDAt(model, ""))
}

// UpstreamNameIn is UpstreamName over a settings' ModelWires already read,
// for a caller that walks a whole ledger of models in a row. A name that is
// only whitespace — one an older magpie stored, or one hand-edited into the
// file — is no name, as it is where one is given.
func UpstreamNameIn(wires map[string]string, pid, model string) string {
	n := strings.TrimSpace(wires[pid+"/"+model])
	if n == "" {
		n = strings.TrimSpace(wires[pid+"/*"])
	}
	if n == "" {
		return model
	}
	return strings.ReplaceAll(n, "*", model)
}

// UpstreamNameAs is UpstreamName for a request that goes out asking for sent,
// which is not always the model magpie knows: an Antigravity account is asked
// for the variant of it the effort picks, and that is the id the body carries.
// The two levels of the lookup are kept apart, since they are about different
// things. A name given for the model itself is the model's, whichever variant
// answers for it, so a "*" in it is that model and not the variant: the vendor
// is asked for the model by the name its owner gave, as it is everywhere else
// in magpie, and not for a "*" it never heard of. A "*" in the provider's own
// name is whatever the request is going out under, so one name for a provider
// asks for gemini-3.7-flash-high and gemini-3.7-flash-low each by its own,
// rather than for the one id whatever level the effort picked.
func UpstreamNameAs(p Provider, model, sent string) string {
	return UpstreamNameAsIn(settings.Load().Wires(), p.ID, model, sent)
}

// UpstreamNameAsIn is UpstreamNameAs over a settings' ModelWires already
// read. A name that is only whitespace is no name, as it is in
// UpstreamNameIn: the lookup falls through to the level below it, and a
// request with no name at all goes out under the id it was built with.
func UpstreamNameAsIn(wires map[string]string, pid, model, sent string) string {
	if sent == model {
		return UpstreamNameIn(wires, pid, model)
	}
	if n := strings.TrimSpace(wires[pid+"/"+model]); n != "" {
		return strings.ReplaceAll(n, "*", model)
	}
	if n := strings.TrimSpace(wires[pid+"/*"]); n != "" {
		return strings.ReplaceAll(n, "*", sent)
	}
	return sent
}

// SentNameIn is the name a call on the provider's model goes out under at
// that effort: the name the vendor would be asked for now, which is the one
// magpie knows the model by unless the user gave one. It is UpstreamNameAs for
// the id that call asks for, which is not the model magpie knows everywhere:
// on an Antigravity account it is the variant of it that effort picks, so a
// name given for the provider asks for each level by its own id, and a ledger
// reading a record back reads the vendor's reply against the name that
// really went out — the same one the gateway sent — rather than against the
// family it is one level of.
//
// The effort is the one the gateway sent, already fitted to the model's own
// levels, which is what a record keeps of it, so a level of the model's own
// is one of its variants and goes out as that one. An effort that is no
// level of the family names the same id the gateway asked for all the same:
// the level of the family's own nearest (AntigravitySentID), which is where
// the envelope went out.
//
// It is SentNameOnIn for the caller that has nothing but the id — a record in
// the ledger, which keeps the id the call went out on and nothing else. A
// provider that is an account is built with that account's own id as its own
// (googleProvider and the rest of the account providers), so the id says
// which account it was, and a provider of the user's own is no account's
// whatever its id is. A record's provider need not even be signed in now,
// which is why nothing here goes looking for the account behind the id: the
// id a call went out on is all a record has and all it can be read by.
func SentNameIn(wires map[string]string, pid, model, effort string) string {
	return SentNameOnIn(wires, pid, pid, model, effort)
}

// SentNameOnIn is SentNameIn for a caller holding the provider itself, and so
// the account behind it: the call goes out on that account, and it is the
// account the id the effort picks is a question about. A provider's id is
// that account's own id today (googleProvider and the rest of the account
// providers build each one with it), so passing the id for the account reads
// the same — but the two are one id by construction rather than by rule, and
// a provider of the user's own has no account at all whatever its id is. So
// the route, which is holding the provider, asks about the account and lets
// the gateway's dispatch (codeAssistID, on the same agent) be the one rule.
func SentNameOnIn(wires map[string]string, pid, account, model, effort string) string {
	if account == "antigravity" {
		// a family the user lists by an id of theirs (SetModelID) goes
		// out as the variant of its own id the effort picks, as the
		// gateway's envelope does (codeAssistBody)
		if own := modelIDsOf(pid).ownOf(model); own != model {
			return UpstreamNameAsIn(wires, pid, own, antigravitySentID(account, own, effort))
		}
	}
	if account != "antigravity" {
		// a relay's effort family goes out as the id of the effort sent
		// (effort_variants.go), as the gateway asked for it
		return UpstreamNameAsIn(wires, pid, model, SentIDOf(pid, model, effort))
	}
	return UpstreamNameAsIn(wires, pid, model, antigravitySentID(account, model, effort))
}

// antigravitySentID is the id a call on the model goes out under at that
// effort on an Antigravity account. Every other account is asked for the
// model magpie knows, and so is one of a model this account does not serve
// as a family of levels.
func antigravitySentID(account, model, effort string) string {
	if account != "antigravity" {
		return model
	}
	return AntigravitySentID(model, effort)
}

// AntigravitySentID is the id a request for model goes out under at that
// effort on an Antigravity account: the variant of the family the effort
// picks, at the level of that family nearest the effort asked for; with no
// effort asked for, the family's own default. One of the family's own
// variant ids — an id a pick or an agent's model list kept from before the
// families were one model — goes as it is when no effort is asked for, and
// at the level the effort picks otherwise, since the effort the client
// asks for wins, as it does for the family. Any other id goes as it is.
//
// The gateway sends the envelope under this and the ledger judges what the
// vendor answered against it, so there is one of it rather than one each:
// a reply naming the id a call went out under is that model answering, and
// read against the family instead every level of it reads as another
// model having swapped in, in the routing view and in the ledger alike.
func AntigravitySentID(model, effort string) string {
	if base, _, ok := AntigravityBase(model); ok {
		if effort == "" {
			return model
		}
		model = base
	}
	vs, ok := AntigravityVariants(model)
	if !ok {
		return model
	}
	if effort == "" {
		return vs[""]
	}
	var levels []string
	for _, l := range Levels {
		if vs[l] != "" {
			levels = append(levels, l)
		}
	}
	if id := vs[nearestEffort(effort, levels)]; id != "" {
		return id
	}
	return vs[""]
}

// nearestEffort is the level of levels nearest want in Levels' order, a tie
// going up, or want itself where the levels are none or hold it: an effort a
// family does not take is asked at the level of its own nearest, the rule
// the gateway fits an effort to a model's levels by on the way out
// (fitEffort), kept here where a ledger reading a record back can reach it
// too.
func nearestEffort(want string, levels []string) string {
	at := slices.Index(Levels, want)
	if len(levels) == 0 || at < 0 || slices.Contains(levels, want) {
		return want
	}
	best, dist := want, len(Levels)
	for _, l := range levels {
		i := slices.Index(Levels, l)
		if i < 0 || l == "none" {
			continue
		}
		d := i - at
		if d < 0 {
			d = -d
		}
		if d < dist || d == dist && i > at {
			best, dist = l, d
		}
	}
	return best
}

// SetUpstreamName is the name to send a provider for one of its models; an
// empty name takes the user's away and sends the one magpie knows. A name is
// only given for a model the provider really serves: a relay lists the model
// under the id magpie knows it by and asks for it under the vendor's own, and
// one it does not list is a request magpie would never send, so naming it is
// refused here, as a price and a limit are for the same id. A "*" stands
// for every model of the provider rather than for one, and a removal is
// exempt, so an entry left for a model that has since gone can still be
// taken away.
//
// A provider magpie asks through an agent's own backend has no model field
// to put a name in — the request goes out carrying the id the agent knows —
// so a name given for one of its models would never be sent (asksOwnBackend).
//
// The ref is taken as the provider it names, by its id now, and the name is
// kept under that id: a ref is as likely to be spelled with an id the
// provider had before a rename (Was) or with the name it is shown by, and
// every lookup of a wire name goes by the id the provider has (UpstreamName).
// A name under any other spelling of the provider is one no lookup will ever
// match — a name the provider is never asked for, and a removal that takes
// away nothing.
//
// The key is checked here, where it is given, and not as the whole settings
// are written: a hand-edited key no lookup will ever match is a no-op of the
// user's own making, and must not keep every other setting from being saved.
//
// Kept in settings, and saved without telling the agents, like a price: which
// model an agent picks, and what it is called, have not changed — only the
// name the request goes out under.
//
// A removal goes to DropUpstreamName, which works off the key rather than
// off this provider, so that taking a name away is the same operation
// whether or not the provider it was given for is still there.
//
// A blank name is a removal, and whether there was a name there to take away
// is DropUpstreamName's to say, not this one's: a caller with something of
// its own to say about a name that was not there — `magpie model wire --
// reset`, which tells a mistyped id from a model already asked for by the
// name magpie knows it by — asks DropUpstreamName for the removal itself,
// the way `magpie model price --reset` asks DropModelPrice. A caller that
// only wants the model left as it is has nothing to tell the user either
// way, which is why a blank name is an error and not a second answer.
func SetUpstreamName(ref, name string) error {
	p, model, err := splitRef(ref)
	if err != nil {
		return err
	}
	key := p.ID + "/" + model
	if err := settings.CheckModelKey("wire name", key); err != nil {
		return err
	}
	if name = strings.TrimSpace(name); name == "" {
		_, err := DropUpstreamName(key)
		return err
	}
	if model != "*" && !p.serves(model) {
		return fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
	}
	if p.asksOwnBackend() {
		return fmt.Errorf("%s is %s's own account: magpie asks it for the model by the id it knows, so there is no upstream name to give it", p.Name, p.Account.Agent)
	}
	s := settings.Load()
	if s.ModelWires == nil {
		s.ModelWires = map[string]string{}
	}
	s.ModelWires[key] = name
	return settings.Save(s)
}

// DropUpstreamName takes a name off under the key it is stored at, and says
// whether there was one to take. A name outlives the provider it was given
// for: that provider can be deleted, and the name is then in force for
// whichever provider takes that id next — its requests would go out renamed
// to a vendor that never heard of it, and nothing would say so — so a
// removal that resolved the provider first would leave the user no way to
// take away the one name doing that. A key holding no name is not an error:
// there is nothing there to take away, which is the state it is left in
// either way, and false says so to a caller that has something else to say.
//
// Which key a ref is taken at is wireKey's: the name comes off from where it
// is really kept, rather than from under whichever provider the ref names
// now.
func DropUpstreamName(key string) (bool, error) {
	key = strings.TrimPrefix(strings.TrimSpace(key), "magpie/")
	if IsGroupRef(key) {
		return false, errors.New("that is a routing group, not a provider's model")
	}
	pid, model, ok := strings.Cut(key, "/")
	if !ok || pid == "" || model == "" {
		return false, fmt.Errorf("name a model as provider/model, not %q", key)
	}
	s := settings.Load()
	key = wireKey(s.ModelWires, pid, model)
	if err := settings.CheckModelKey("wire name", key); err != nil {
		return false, err
	}
	if _, ok := s.ModelWires[key]; !ok {
		return false, nil
	}
	delete(s.ModelWires, key)
	return true, settings.Save(s)
}

// HasUpstreamName reports whether a name is kept under exactly the key it is
// given, the provider's part spelled as it is. No other spelling of the
// provider is tried: a caller deciding whether to remove a name by this key
// has to know that this key is the one a name is kept under, which is the
// one question wireKey's order is about.
//
// A key spelled as an agent spells one — with magpie/ in front of it, and
// the spaces a ref is typed with — is that same key, as it is for a removal
// (DropUpstreamName): a name kept under it is there whichever way it is
// spelled, and a check that answered for one spelling only would say a name
// was not kept where it is. The one caller has had that prefix taken off
// already (splitModelRef), so nothing depends on it yet.
func HasUpstreamName(key string) bool {
	key = strings.TrimPrefix(strings.TrimSpace(key), "magpie/")
	_, ok := settings.Shared().ModelWires[key]
	return ok
}

// wireKey is the key a name for "pid/model", as the user spelled it, is kept
// under and taken off by, and the three spellings are tried in one order:
// the ref as it is given, the id the provider has or had, the name it is
// shown by. The first is where a name really is once the provider it was
// given for is gone — nothing rewrites the key, so it is still there under
// an id no provider has now, and it is the one a removal has to reach.
// Resolving that id through the name another provider is shown by instead
// would take away that provider's own name instead, and leave the one that
// is in force for whoever takes the id next in the file.
//
// The id a provider has, or had before a rename (Was), is where a name is
// written and read (SetUpstreamName, UpstreamName), and the name a provider
// is shown by is the last of the three, for a ref spelled that way and with
// nothing kept under either of the other two.
func wireKey(wires map[string]string, pid, model string) string {
	key := pid + "/" + model
	if _, ok := wires[key]; ok {
		return key
	}
	if p, ok := byIDOrWas(pid); ok {
		return p.ID + "/" + model
	}
	if p, err := Find(pid); err == nil {
		return p.ID + "/" + model
	}
	return key
}

// UpstreamProviders are the names the user gave the provider's models, by model
// id, with the one given for all of them under "*" — each as it will be sent,
// trimmed, "*" and all, which is what a list of them shows. A name that is
// only whitespace is none, and is not listed.
func (p Provider) UpstreamNames() map[string]string {
	out := map[string]string{}
	for k, n := range settings.Load().ModelWires {
		if m, ok := strings.CutPrefix(k, p.ID+"/"); ok {
			if n = strings.TrimSpace(n); n != "" {
				out[m] = n
			}
		}
	}
	return out
}

// asksOwnBackend reports whether p is a signed-in account magpie reaches
// through that agent's own backend rather than through a vendor API: the
// request goes out carrying the model id the agent already knows, with no
// model field for magpie to name differently, so a wire name given for one
// of its models would never be sent. It is the account dispatch in
// internal/gateway that decides which agents those are, so this and that
// have to keep saying the same thing — a name accepted for an account the
// gateway asks its own way is a name never sent — and
// TestAsksOwnBackendAgreesWithTheGatewayDispatch reads the dispatch itself
// rather than a list written out a second time to keep them so.
//
// Codex is deliberately not among them: it is served by the ChatGPT backend
// (codex_backend.go), which has no provider id to key a name by.
func (p Provider) asksOwnBackend() bool {
	if p.Account == nil {
		return false
	}
	switch p.Account.Agent {
	case "claude":
		return true
	}
	return false
}
