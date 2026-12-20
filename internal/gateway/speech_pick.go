package gateway

import (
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
	switch v := audioPick(kind); v {
	case "off":
		return "", false
	case "":
	default:
		if audioMissing(kind, v) == "" {
			return v, true
		}
	}
	m := FirstServing(kind)
	return m, m != ""
}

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

// AudioMissingOf is audioMissing: what Settings checks a Speech pick with
// before it saves it.
func AudioMissingOf(kind, v string) string { return audioMissing(kind, v) }

// FirstServingIn is FirstServing using serving as ServingAll(kind) already
// returned it, so settingsState scans each provider's models once per kind.
func FirstServingIn(serving []string) string {
	for _, r := range serving {
		pid, id, _ := strings.Cut(r, "/")
		if p, err := provider.Find(pid); err == nil && p.APIModelHidden(id) {
			continue
		}
		return r
	}
	return ""
}

// AudioMissingIn is AudioMissing using serving and groupOK already built
// for kind.
func AudioMissingIn(kind, v string, serving []string, groupOK func(string) bool) string {
	if v == "" || v == "off" {
		return ""
	}
	if !provider.IsGroupRef(v) {
		if slices.Contains(serving, v) {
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
// a model no provider that is on lists for that API (ServingAll), or a
// routing group none of whose members does.
func audioMissing(kind, v string) string {
	if v == "" || v == "off" {
		return ""
	}
	if !provider.IsGroupRef(v) {
		if slices.Contains(ServingAll(kind), v) {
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
					serves = servesKind(kind)
				}
				if serves(m.Provider, m.Model) {
					return true
				}
			}
		}
		return false
	}
}

// audioMember is whether one of ms serves kind's API: listed in serving
// (ServingAll), or served as servesKind judges it.
func audioMember(kind string, ms []provider.Member, serving []string) bool {
	serves := servesKind(kind)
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
	return none
}
