package provider

// A model's upstream at OpenRouter (weir2009 on X: "with OpenRouter as the
// provider, how do I make some models use a specific provider?"). OpenRouter
// serves most models from several providers of its own (DeepInfra,
// SiliconFlow, the maker's API …) and picks one per request unless the
// request says, in its top-level provider field. The user picks one for a
// model in its Model settings, kept in settings' ModelUpstreams by
// "<provider id>/<model id>" as an endpoint slug of OpenRouter's (the tag
// its /models/<id>/endpoints list gives: "deepinfra/fp4", "anthropic").
//
// The gateway sends every request for the model to openrouter.ai — Chat,
// Responses and Messages, relayed or translated, picked directly or as a
// routing group's member — with provider {order: [slug], allow_fallbacks:
// false}: that provider alone, as asked. When it can't serve the request
// OpenRouter answers with an error, and magpie's own fallback (the group's
// next member, the provider's fallbacks) goes on from there, as for any
// other refusal. A body naming provider itself (the client's, or what
// magpie put there before: clinePin) goes as it came, and so does a
// request that only counts tokens. The provider's extraBody comes after:
// its own provider field fills in only for a model with no pick, while a
// forced "!provider" still goes over it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
)

// OpenRouterHost is the host whose provider routing field a model's
// upstream is sent as.
const OpenRouterHost = "openrouter.ai"

// PicksUpstream says p's models can each be given an upstream provider at
// OpenRouter: a key's provider with an API at openrouter.ai. Not a plugin's,
// whose requests its own fetch sends.
func (p *Provider) PicksUpstream() bool {
	if p.Account != nil {
		return false
	}
	for _, proto := range []Protocol{Chat, Responses, Anthropic} {
		if HostOf(p.Base(proto)) == OpenRouterHost {
			return true
		}
	}
	return false
}

// ModelUpstream is the upstream the user picked for provider pid's model,
// "" for OpenRouter's own choice. It reads the held settings, as it is
// asked on every request.
func ModelUpstream(pid, model string) string {
	if pid == "" || model == "" {
		return ""
	}
	return heldSettings().ModelUpstreams[pid+"/"+model]
}

// upstreamSlug is an OpenRouter endpoint slug, provider[/variant][/region]
// [/tier] as its docs spell it.
var upstreamSlug = lazyre.New(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*){0,3}$`)

// CleanUpstream reads an upstream as the user wrote it: "" (also auto,
// default, off, none, openrouter) for OpenRouter's choice, else a slug,
// lower-cased.
func CleanUpstream(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "", "auto", "default", "off", "none", "openrouter":
		return "", nil
	}
	if len(v) > 80 || !upstreamSlug.MatchString(v) {
		return "", fmt.Errorf("%q is no provider of OpenRouter's: give its slug, as deepinfra or deepinfra/fp4", v)
	}
	return v, nil
}

// SetModelUpstream sends a provider's model, spelt "provider/model", to the
// upstream slug at OpenRouter; "" gives it OpenRouter's own choice back.
// Only an OpenRouter provider's model takes one (PicksUpstream).
func SetModelUpstream(ref, slug string) error {
	_, err := setModelUpstream(ref, slug)
	return err
}

func setModelUpstream(ref, slug string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	if slug, err = CleanUpstream(slug); err != nil {
		return false, err
	}
	key := p.ID + "/" + model
	if slug != "" && !p.PicksUpstream() {
		return false, errors.New(p.ID + " is not OpenRouter: only a model of a provider at openrouter.ai can be sent to one of its providers")
	}
	s := settings.Load()
	if s.ModelUpstreams[key] == slug {
		return false, nil
	}
	if slug == "" {
		delete(s.ModelUpstreams, key)
	} else {
		if s.ModelUpstreams == nil {
			s.ModelUpstreams = map[string]string{}
		}
		s.ModelUpstreams[key] = slug
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}

// UpstreamOf is the upstream picked for the model ctx says p's request
// asks (WithModel), when that request goes to OpenRouter on to: "" for
// any other provider, API or model.
func (p *Provider) UpstreamOf(ctx context.Context, to Protocol) string {
	if to != Chat && to != Responses && to != Anthropic {
		return ""
	}
	if p.Account != nil || HostOf(p.Base(to)) != OpenRouterHost {
		return ""
	}
	return ModelUpstream(p.ID, p.modelOf(ctx))
}

// Upstream is one provider OpenRouter serves a model from, as the model
// editor's Upstream menu lists it.
type Upstream struct {
	// Slug is what the request names it by (its endpoint's tag)
	Slug string `json:"slug"`
	// Name is OpenRouter's name for the provider ("DeepInfra")
	Name    string `json:"name"`
	Quant   string `json:"quant,omitempty"`
	Context int    `json:"context,omitempty"`
	// Input and Output are its prices, in dollars a million tokens
	Input  float64 `json:"input,omitempty"`
	Output float64 `json:"output,omitempty"`
}

// OpenRouterEndpoints is the providers OpenRouter serves p's model from,
// read from its public /models/<id>/endpoints list (no key is sent): what
// the model editor's Upstream menu offers. The model is magpie's id; the
// list is asked for the vendor's.
func (p *Provider) OpenRouterEndpoints(ctx context.Context, model string) ([]Upstream, error) {
	if !p.PicksUpstream() {
		return nil, errors.New(p.ID + " is not OpenRouter")
	}
	own := p.OwnModelID(model)
	if own == "" || strings.Contains(own, "..") {
		return nil, errors.New("no model")
	}
	segs := strings.Split(own, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+OpenRouterHost+"/api/v1/models/"+strings.Join(segs, "/")+"/endpoints", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OpenRouter answered %d", res.StatusCode)
	}
	var doc struct {
		Data struct {
			Endpoints []struct {
				Tag      string `json:"tag"`
				Provider string `json:"provider_name"`
				Name     string `json:"name"`
				Quant    string `json:"quantization"`
				Context  int    `json:"context_length"`
				Pricing  struct {
					Prompt     string `json:"prompt"`
					Completion string `json:"completion"`
				} `json:"pricing"`
			} `json:"endpoints"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("OpenRouter's list can't be read: %w", err)
	}
	perM := func(s string) float64 {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || f <= 0 {
			return 0
		}
		return f * 1e6
	}
	out := []Upstream{}
	seen := map[string]bool{}
	for _, e := range doc.Data.Endpoints {
		slug, err := CleanUpstream(e.Tag)
		if err != nil || slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		name := e.Provider
		if name == "" {
			name = slug
		}
		out = append(out, Upstream{Slug: slug, Name: name, Quant: e.Quant, Context: e.Context, Input: perM(e.Pricing.Prompt), Output: perM(e.Pricing.Completion)})
	}
	return out, nil
}
