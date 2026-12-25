package usageapi

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// RemoteDays are this computer's calls of the days from from to to, as a
// Remote magpie's key that may see them is told (usage.RemoteDays), with
// what each provider in them is called here, or why there is no answer.
func RemoteDays(from, to time.Time, most int) (usage.RemoteAnswer, *usage.LogFault) {
	a, fault := usage.RemoteDays(from, to, most)
	if fault != nil {
		return a, fault
	}
	told := toldProviders(provider.All())
	a.Providers = map[string]usage.RemoteFace{}
	for _, d := range a.Days {
		for i := range d.Calls {
			c := &d.Calls[i]
			id := c.Provider
			if id != "" && id != usage.UnknownProvider {
				as, face := told(id)
				c.Provider, a.Providers[as] = as, face
			}
			// a model said with a provider, this one's or another's: provider/model
			for _, w := range []*string{&c.Requested, &c.Model, &c.Served, &c.Wire} {
				if of, model, ok := strings.Cut(*w, "/"); ok && of != "" {
					as, _ := told(of)
					*w = as + "/" + model
				}
			}
		}
	}
	return a, nil
}

// customFace is what a provider that goes by its address is told as: an id
// of no meaning, the same for the same id, and the name of its preset.
func customFace(id, preset string) (as, name string) {
	if preset != "" {
		name, _ = provider.KnownFace(preset)
	}
	sum := sha256.Sum256([]byte(id))
	// two bytes: enough to tell one computer's few apart, too few to find
	// the address by
	return "custom-" + hex.EncodeToString(sum[:2]), cmp.Or(name, "Custom provider")
}

// toldProviders gives the id and the face another computer is told for a
// provider's id in the usage log: its own, or for one that goes by its
// address, as one added by its address alone does, an id of no meaning
// and the name of what it is.
func toldProviders(all []provider.Provider) func(id string) (string, usage.RemoteFace) {
	set := map[string]provider.Provider{}
	for _, p := range all {
		set[p.ID] = p
	}
	name := providerFaces(all)
	type told struct {
		id   string
		face usage.RemoteFace
	}
	had := map[string]told{}
	return func(id string) (string, usage.RemoteFace) {
		if t, ok := had[id]; ok {
			return t.id, t.face
		}
		p := set[id]
		t := told{id, usage.RemoteFace{Name: name(id).Name, Preset: p.Preset}}
		host, _, _ := strings.Cut(strings.ToLower(p.Host()), ":")
		if k := provider.Preset(p.Preset); k != nil && k.Chat+k.Responses+k.Anthropic != "" {
			host = "" // a vendor magpie knows, whose name may be its site's
		}
		says := func(s string) bool {
			s = strings.ToLower(s)
			return usage.SaysAddress(s) || strings.Contains(host, ".") &&
				(strings.Contains(s, host) || strings.Contains(s, provider.Slug(host)) || strings.Contains(s, ".") && strings.HasSuffix(host, "."+s))
		}
		if says(t.face.Name) || says(id) {
			t.id, t.face.Name = customFace(id, p.Preset)
		}
		had[id] = t
		return t.id, t.face
	}
}
