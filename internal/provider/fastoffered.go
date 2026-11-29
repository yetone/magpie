package provider

// A model the user said serves Fast (#8107): a relay whose list offers a
// GPT model no service tier (sub2api's service_tiers: []) may still serve
// it at priority. In the model's settings the user can say so, kept in
// settings' ModelFastOffered by "<provider id>/<model id>". Codex is then
// offered Fast on it, and the gateway sends the priority tier an agent
// asks for. It is an offer, not a speed: the model is still sent at the
// usual one unless the agent asks (ModelTier is the model's own speed),
// and a tier the upstream turns away is asked again once without it, at
// the same effort, which the request's record shows (sent at the usual
// speed).

import (
	"fmt"

	"github.com/yetone/magpie/internal/settings"
)

// FastOffered reports whether the user said provider p serves model at
// Fast (service tier "priority"). Only a provider magpie asks on an OpenAI
// API it was given the address of, by the user or a preset, can be: an
// account, a plugin, another magpie and a cloud say their own tiers.
func FastOffered(p Provider, model string) bool {
	if !FastOfferable(p) || model == "" {
		return false
	}
	return heldSettings().ModelFastOffered[p.ID+"/"+model]
}

// FastOfferable reports whether the user can say p serves a model at Fast
// (SetModelFastOffered).
func FastOfferable(p Provider) bool {
	return p.ID != "" && p.Account == nil && !p.IsPlugin() && !p.IsRemoteMagpie() && !p.IsBedrock() && !p.IsVertex() &&
		(p.Responses != "" || p.Chat != "")
}

// SetModelFastOffered says whether a provider's model, spelt
// "provider/model", serves Fast; false is its vendor's list again.
func SetModelFastOffered(ref string, on bool) error {
	return touchedIf(setModelFastOffered(ref, on))
}

func setModelFastOffered(ref string, on bool) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	key := p.ID + "/" + model
	if on && !FastOfferable(*p) {
		return false, fmt.Errorf("%s is not asked on an OpenAI API of an address magpie was given, so magpie can't offer Fast on it", key)
	}
	s := settings.Load()
	if s.ModelFastOffered[key] == on {
		return false, nil
	}
	if on {
		if s.ModelFastOffered == nil {
			s.ModelFastOffered = map[string]bool{}
		}
		s.ModelFastOffered[key] = true
	} else {
		// the model's own speed, where the user gave it Fast, is kept:
		// it is not asked for while nothing says the model has it
		// (CanFast), and is again once the offer is
		delete(s.ModelFastOffered, key)
	}
	return true, settings.Save(s)
}
