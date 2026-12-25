package gateway

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Settings › Models › Speech (Hank on Discord) picks the model speech is
// turned into text with and the one text is read aloud with, as Images
// picks the one images are drawn with (drawer): empty for Automatic, the
// first one a provider that is on serves (FirstServing); "off"; or a
// model's id (provider/model, group/<id>). A pick magpie can't find any
// more is kept and said, and Automatic's serves in its place. Every route
// that asks for no model in particular takes it: the chat page's voice
// input and read-aloud, a page's dictation and tts, Quick check, and
// /v1/audio/* with no model. A request that names a model is served as
// named.

// audioPick is the Speech setting of kind's API (catalog.ServesSpeech,
// catalog.ServesTranscription).
func audioPick(kind string) string {
	s := provider.HeldSettings()
	if kind == catalog.ServesSpeech {
		return s.TextToSpeech
	}
	return s.SpeechToText
}

// audioModel is the model of kind's API a request that names none is
// served with, and whether there is one: none when it is off.
func audioModel(kind string) (string, bool) {
	c := audioChoice{kind: kind}
	return c.ref, c.choose()
}

// audioChoice is the model Settings › Models › Speech gives a request that
// names none, and the one after it when the vendor answers that Automatic's
// is retired: the request then goes on to it (serveRetrieval), so the user
// hears something. A model the user picked is never changed for another.
type audioChoice struct {
	kind string
	// asIs: the request asks what OpenAI's gpt-transcribe doesn't do
	// (audioForm.asIs)
	asIs bool
	ref  string // the model, provider/model or a group's
	auto bool   // it is Automatic's
	// ended are Automatic's choices so far that turned out retired
	ended []string
}

// choose sets c's model, false when there is none.
func (c *audioChoice) choose() bool {
	c.ref, c.auto = "", false
	switch v := audioPick(c.kind); v {
	case "off":
		return false
	case "":
	default:
		if audioMissing(c.kind, v) == "" {
			c.ref = v
			return true
		}
	}
	a := autoAudio{day: provider.EndToday(), asIs: c.asIs, passed: c.ended}
	servingEach(c.kind, a.take)
	c.ref, c.auto = a.pick(), true
	return c.ref != ""
}

// after is whether Automatic has another model once c's is retired, which
// c's is then.
func (c *audioChoice) after() bool {
	if c == nil || !c.auto {
		return false
	}
	was := *c
	c.ended = append(c.ended, c.ref)
	if !c.choose() || !c.auto {
		*c = was
		return false
	}
	return true
}

// other is whether there is another model than c's, one Automatic would take.
func (c *audioChoice) other() bool {
	a := autoAudio{day: provider.EndToday(), asIs: c.asIs, passed: append(slices.Clone(c.ended), c.ref)}
	servingEach(c.kind, a.take)
	return a.pick() != ""
}

// autoAudio is how Automatic takes a model of the ones serving, offered in
// their order (take): the first the user left ticked whose vendor still
// serves it on day (provider.ModelEndedBy). A model with a last day is kept
// until it: a voice in use doesn't change, nor what it costs, before it
// must. Only another model of the same key that does the same for no more
// (provider.ModelNext) takes its place sooner.
type autoAudio struct {
	day    string   // 2006-01-02
	asIs   bool     // audioChoice.asIs
	passed []string // turned out retired

	ref, pid, next string
	spare          string // one that doesn't do all an asIs request asks
}

// take is offered ref, false once the choice is made.
func (a *autoAudio) take(ref string) bool {
	pid, id, _ := strings.Cut(ref, "/")
	if a.ref != "" && pid != a.pid {
		return false
	}
	if a.ref != "" && id != a.next {
		return true
	}
	p, err := provider.Find(pid)
	if slices.Contains(a.passed, ref) || err == nil && (p.APIModelHidden(id) || p.ModelEndedBy(id, a.day)) {
		return true
	}
	if a.ref != "" {
		a.ref = ref
		return false
	}
	if a.asIs && err == nil && p.OpenAIs() && manyLanguages(id) {
		a.spare = cmp.Or(a.spare, ref)
		return true
	}
	a.ref, a.pid = ref, pid
	if err == nil && !a.asIs {
		a.next = p.ModelNext(id)
	}
	return a.next != ""
}

func (a *autoAudio) pick() string { return cmp.Or(a.ref, a.spare) }

// AudioModel is audioModel's model: "" when it is off or nothing serves
// kind's API.
func AudioModel(kind string) string {
	m, _ := audioModel(kind)
	return m
}

// AudioOff is whether the user turned kind's API off in Settings ›
// Models › Speech.
func AudioOff(kind string) bool { return audioPick(kind) == "off" }

// AudioMissing is the model Settings › Models › Speech names for kind's
// API when magpie can't find it any more, so that FirstServing's serves
// in its place, as DrawerMissing is Images'. "" when none is named, it is
// off, or it resolves.
func AudioMissing(kind string) string { return audioMissing(kind, audioPick(kind)) }

// AudioMissingOf is what Settings checks a Speech pick with before it saves
// it: audioMissing, and one that ended and that no list has any more is
// missing too.
func AudioMissingOf(kind, v string) string {
	if pickEnded(v) && !slices.Contains(ServingAll(kind), v) {
		return v
	}
	return audioMissing(kind, v)
}

// FirstServingIn is FirstServing using serving as ServingAll(kind) already
// returned it, so settingsState scans each provider's models once per kind.
func FirstServingIn(serving []string) string { return firstServingOn(serving, provider.EndToday()) }

// firstServingOn is FirstServingIn on day (2006-01-02).
func firstServingOn(serving []string, day string) string {
	a := autoAudio{day: day}
	for _, r := range serving {
		if !a.take(r) {
			break
		}
	}
	return a.pick()
}

// Ending is what a row of Settings › Models says of a model in use whose
// vendor stops serving it: the model as its vendor names it, the last day
// (2006-01-02), and whether that day has come. No Model is every model of
// OpenAI's text-to-speech API ended, with none left for Automatic.
type Ending struct {
	Model string `json:"model,omitempty"`
	Day   string `json:"day"`
	Past  bool   `json:"past,omitempty"`
}

// PickEnding is the Ending of ref (provider/model), a model the user picked
// in Settings › Models; nil for a group's, or one with no last day known.
func PickEnding(ref string) *Ending {
	pid, id, ok := strings.Cut(ref, "/")
	if !ok || provider.IsGroupRef(ref) {
		return nil
	}
	p, err := provider.Find(pid)
	if err != nil {
		return nil
	}
	day := p.ModelEnds(id)
	if day == "" {
		return nil
	}
	return &Ending{Model: id, Day: day, Past: day <= provider.EndToday()}
}

// AudioEnding is what a Speech row of kind says, picked being its setting
// and serving ServingAll(kind)'s: the last day of the model the user
// picked; for Automatic, of the one it takes when nothing the user has
// would take over that day, so there is time to add a provider.
func AudioEnding(kind, picked string, serving []string) *Ending {
	switch picked {
	case "off":
		return nil
	case "":
	default:
		return PickEnding(picked)
	}
	auto := FirstServingIn(serving)
	if auto == "" {
		if speechEnded(kind) {
			return &Ending{Day: provider.SpeechEndsOn, Past: true}
		}
		return nil
	}
	e := PickEnding(auto)
	if e == nil || firstServingOn(serving, e.Day) != "" {
		return nil
	}
	return e
}

// speechEnded is whether kind is text to speech, OpenAI's models of it have
// all ended (provider.SpeechEndsOn) and a provider that is on is OpenAI's
// own API: why a user who had one has none now.
func speechEnded(kind string) bool {
	return kind == catalog.ServesSpeech && provider.EndToday() >= provider.SpeechEndsOn &&
		slices.ContainsFunc(provider.All(), func(p provider.Provider) bool { return p.On() && !p.DecideOnly() && p.OpenAIs() })
}

// speechEndedSaid is what is said of it, by Quick check in the user's
// language too (i18n.js).
const speechEndedSaid = "OpenAI ended its text-to-speech models on " + provider.SpeechEndsOn + ". Add another provider that has one, such as Gemini."

// pickEnded is whether v, a Speech pick, is a model whose last day has come
// at a provider that is on: its vendor's list may leave it out now, and it
// is still the user's pick, whose failure says why (endedSaid), not one
// magpie knows nothing of.
func pickEnded(v string) bool {
	pid, id, ok := strings.Cut(v, "/")
	if !ok || provider.IsGroupRef(v) {
		return false
	}
	p, err := provider.Find(pid)
	if err != nil || !p.On() || p.DecideOnly() || p.ServesNone() {
		return false
	}
	if _, off := modelOff(*p, id, v); off {
		return false // the user disabled it in magpie
	}
	day := p.ModelEnds(id)
	return day != "" && day <= provider.EndToday()
}

// audioWords are the APIs of Settings › Models › Speech as its texts name
// their models.
var audioWords = map[string]string{
	catalog.ServesSpeech:        "text-to-speech",
	catalog.ServesTranscription: "speech-to-text",
}

// endedSaid is said, the vendor's failure for model at p, after why and
// what to do when p's vendor no longer serves it: c is Settings' choice of
// it, nil for a request that named the model itself. said alone when the
// failure is about something else.
func endedSaid(p provider.Provider, model, kind string, c *audioChoice, retired bool, code int, said string) string {
	word, ok := audioWords[kind]
	day := p.ModelEnds(model)
	past := day != "" && day <= provider.EndToday()
	if !ok || !retired && !(past && (code == http.StatusNotFound || code == http.StatusGone)) {
		return said
	}
	why := fmt.Sprintf("%s no longer serves %s.", p.Name, model)
	if past {
		why = fmt.Sprintf("OpenAI ended %s on %s.", model, day)
	}
	todo := "Ask for another " + word + " model."
	switch {
	case c != nil && !c.other():
		todo = "magpie has no other " + word + " model set up: add a provider that has one, such as Gemini."
	case c != nil:
		todo = "Pick another " + word + " model in magpie's Settings › Models › Speech."
	}
	return why + " " + todo + " (" + said + ")"
}

// AudioMissingIn is AudioMissing using serving and groupOK already built
// for kind.
func AudioMissingIn(kind, v string, serving []string, groupOK func(string) bool) string {
	if v == "" || v == "off" {
		return ""
	}
	if !provider.IsGroupRef(v) {
		if slices.Contains(serving, v) || pickEnded(v) {
			return ""
		}
		return v
	}
	if groupOK(v) {
		return ""
	}
	return v
}

// audioMissing is v, a Speech pick of kind's API, when nothing serves it:
// a model no provider that is on lists for that API (ServingAll), unless
// its last day has come (pickEnded), or a routing group none of whose
// members does.
func audioMissing(kind, v string) string {
	if v == "" || v == "off" {
		return ""
	}
	if !provider.IsGroupRef(v) {
		if slices.Contains(ServingAll(kind), v) || pickEnded(v) {
			return ""
		}
		return v
	}
	if AudioGroup(kind, v) {
		return ""
	}
	return v
}

// AudioGroup is whether the routing group ref has a member that serves
// kind's API, so it may be picked in Settings › Models › Speech; the
// gateway tries its members in its routing's order (serveRetrieval).
func AudioGroup(kind, ref string) bool {
	_, ms, ok := mediaMembers(ref, kind)
	return ok && audioMember(kind, ms, ServingAll(kind))
}

// AudioGroupsIn is AudioGroup for one group after another, with serving
// as ServingAll(kind) gave it: what serves kind's API is listed once, not
// once a group. Settings › Models › Speech judged every group with
// AudioGroup, and each listed every provider's models again: with 30
// providers of 200 models and the groups magpie finds among them, that
// was most of a settings write's 4 to 5 seconds (chen on Discord,
// 12-18: a panel's Hide said so that late).
func AudioGroupsIn(kind string, serving []string) func(ref string) bool {
	hasServesNone := false
	for _, p := range provider.All() {
		if p.On() && !p.DecideOnly() && p.ServesNone() {
			hasServesNone = true
			break
		}
	}
	if len(serving) == 0 && !hasServesNone {
		return func(string) bool { return false }
	}
	servingSet := make(map[string]struct{}, len(serving))
	for _, r := range serving {
		servingSet[r] = struct{}{}
	}
	var serves func(provider.Provider, string) bool
	return func(ref string) bool {
		_, ms, ok := mediaMembers(ref, kind)
		if !ok {
			return false
		}
		for _, m := range ms {
			if _, ok := servingSet[m.Provider.ID+"/"+m.Model]; ok {
				return true
			}
			if m.Provider.ServesNone() {
				if serves == nil {
					serves = audioServes(kind)
				}
				if serves(m.Provider, m.Model) {
					return true
				}
			}
		}
		return false
	}
}

// audioServes is servesKind for what Settings › Models › Speech offers: a
// speech model that needs a voice made for it first reads nothing for the
// pages (needsVoiceMade).
func audioServes(kind string) func(p provider.Provider, model string) bool {
	serves := servesKind(kind)
	return func(p provider.Provider, model string) bool {
		return serves(p, model) && (kind != catalog.ServesSpeech || !needsVoiceMade(p, model))
	}
}

// audioMember is whether one of ms serves kind's API: listed in serving
// (ServingAll), or served as audioServes judges it.
func audioMember(kind string, ms []provider.Member, serving []string) bool {
	serves := audioServes(kind)
	return slices.ContainsFunc(ms, func(m provider.Member) bool {
		return slices.Contains(serving, m.Provider.ID+"/"+m.Model) || serves(m.Provider, m.Model)
	})
}

// audioUnset is what a route that needs kind's model says when there is
// none: that it is off in Settings, or that nothing serves it.
func audioUnset(kind, none string) string {
	if AudioOff(kind) {
		if kind == catalog.ServesSpeech {
			return "text to speech is off in magpie's Settings › Models › Speech"
		}
		return "speech to text is off in magpie's Settings › Models › Speech"
	}
	if speechEnded(kind) {
		return speechEndedSaid
	}
	return none
}
