package provider

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// What a model makes, as the user says it (shen-joe, #1399): a provider set
// up with a base URL tells magpie its image and video models by its own
// model list ("kind": "image" or "video") or, for images, by a model's name.
// A relay whose list says neither — most don't — leaves a video model
// making nothing, and an image model with an odd name drawing nothing. The
// user can say so of one model instead, kept in settings' ModelKinds by
// "<provider id>/<model id>" as a model's name is: an image model is drawn
// with at the images API under the provider's base, a video model asked at
// its videos API, as one its list marks is (gateway's Drawers and
// customVideomakers).
//
// A speech or transcription model is said so the same way (Hank on
// Discord: Volcengine's doubao-seed-asr-2.0, added by hand, could only be
// said to make images or videos): it is listed under Text to speech or
// Speech to text and taken for /v1/audio/speech or
// /v1/audio/transcriptions, as one its name says is (catalog.ServesOf).
const (
	KindImage         = "image"
	KindVideo         = "video"
	KindSpeech        = catalog.ServesSpeech
	KindTranscription = catalog.ServesTranscription
)

// isKind is whether k is a kind a model can be said to make.
func isKind(k string) bool {
	switch k {
	case KindImage, KindVideo, KindSpeech, KindTranscription:
		return true
	}
	return false
}

// MarksKinds is whether p's models can be said to make images, videos or
// speech, or to transcribe it: a
// provider set up with a base URL, which magpie asks at the OpenAI-shaped
// images and videos APIs under it. A subscription's account, another magpie
// (whose own list says) and a decision API's can't.
func (p *Provider) MarksKinds() bool {
	return p.Account == nil && !p.IsRemoteMagpie() && !p.DecideOnly() &&
		(p.Base(Chat) != "" || p.Base(Responses) != "")
}

// ModelKind is what the user said p's model makes: KindImage, KindVideo,
// KindSpeech, KindTranscription, or "" when they said nothing, or p can't
// be told (MarksKinds).
func (p *Provider) ModelKind(model string) string {
	if !p.MarksKinds() {
		return ""
	}
	if s := heldSettingsRef(); s != nil {
		return modelKindIn(s.ModelKinds, p.ID, model)
	}
	return modelKindIn(heldSettings().ModelKinds, p.ID, model)
}

// modelKinds is ModelKind with whether p marks kinds and the settings'
// marks read once, for a look at each model of a list: each ModelKind
// asked for p's URLs and copied the whole settings.
func (p *Provider) modelKinds() func(model string) string {
	if !p.MarksKinds() {
		return noKind
	}
	kinds := heldSettings().ModelKinds
	if len(kinds) == 0 {
		return noKind
	}
	// the id alone: a closure over p puts the whole Provider on the heap
	pid := p.ID
	return func(model string) string {
		if k := kinds[pid+"/"+model]; isKind(k) {
			return k
		}
		return ""
	}
}

func modelKindIn(kinds map[string]string, pid, model string) string {
	if k := kinds[pid+"/"+model]; isKind(k) {
		return k
	}
	return ""
}

// ServesOf is the audio API p's model is made for, as ServesOf says of
// its id, unless the user said otherwise (ModelKind): KindSpeech or
// KindTranscription as they said, "" for one they said draws or films,
// else what its plugin says it gives (PluginServing, #8663), else
// catalog.ServesOf(model).
func (p *Provider) ServesOf(model string) string {
	return p.servesOfKind(p.ModelKind(model), model)
}

func noKind(string) string { return "" }

// servesOfKind is ServesOf with the user's word on the model, k, read
// already.
func (p *Provider) servesOfKind(k, model string) string {
	switch k {
	case KindSpeech, KindTranscription:
		return k
	case KindImage, KindVideo:
		return ""
	}
	if kind, found := PluginServing(*p, model); found {
		return kind
	}
	return catalog.ServesOf(model)
}

// KindModels are the ids of p's models the user said make kind, those it
// still serves, sorted (a provider's id has no "/", so a model's may:
// OpenRouter's).
func (p *Provider) KindModels(kind string) []string {
	if !p.MarksKinds() {
		return nil
	}
	var out []string
	prefix := p.ID + "/"
	for key, k := range heldSettings().ModelKinds {
		if model, ok := strings.CutPrefix(key, prefix); ok && k == kind && model != "" {
			out = append(out, model)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return slices.DeleteFunc(out, func(m string) bool { return !p.hasKindable(m) })
}

// hasKindable is whether p has model: one it serves to chat with, or one
// its fetched list has that it leaves out of those, as making images or
// videos.
func (p *Provider) hasKindable(model string) bool {
	if p.serves(model) {
		return true
	}
	all, _ := catalog.LiveAll(p.ID)
	return slices.ContainsFunc(all, func(m catalog.Model) bool { return m.ID == model })
}

// SetModelKind says what a provider's model, spelt "provider/model", makes:
// KindImage, KindVideo, KindSpeech, KindTranscription, or "" to leave it
// to its vendor's list and name.
func SetModelKind(ref, kind string) error {
	_, err := setModelKind(ref, kind)
	return err
}

func setModelKind(ref, kind string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	kind = strings.TrimSpace(kind)
	if kind != "" && !isKind(kind) {
		return false, fmt.Errorf("a model makes %q, %q, %q or %q, not %q", KindImage, KindVideo, KindSpeech, KindTranscription, kind)
	}
	if kind != "" {
		if !p.MarksKinds() {
			return false, errors.New(p.ID + " makes images, videos and speech only as its own API does: none of its models can be said to make them")
		}
		if !p.hasKindable(model) {
			return false, fmt.Errorf("%s has no model %s (magpie provider %s lists them)", p.ID, model, p.ID)
		}
	}
	s := settings.Load()
	key := p.ID + "/" + model
	if s.ModelKinds[key] == kind {
		return false, nil
	}
	if kind == "" {
		delete(s.ModelKinds, key)
	} else {
		if s.ModelKinds == nil {
			s.ModelKinds = map[string]string{}
		}
		s.ModelKinds[key] = kind
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// DrawerHidden is whether the user unticked p's image model in its editor
// (HiddenDrawers): it is left out of the lists an image model is picked
// from and of Automatic's choice, and still draws when named.
func (p *Provider) DrawerHidden(model string) bool {
	return slices.Contains(p.HiddenDrawers, model)
}

// VideomakerHidden is whether the user unticked p's video model in its
// editor (HiddenVideomakers): it is left out of the lists a video model is
// picked from and of Automatic's choice, and still makes videos when
// named.
func (p *Provider) VideomakerHidden(model string) bool {
	return slices.Contains(p.HiddenVideomakers, model)
}

// APIModelHidden is whether the user unticked p's embedding, rerank or
// audio model in its editor (HiddenAPIModels): it is left out of the
// lists such a model is picked from and of Speech's Automatic, and is
// still served when named.
func (p *Provider) APIModelHidden(model string) bool {
	return slices.Contains(p.HiddenAPIModels, model)
}
