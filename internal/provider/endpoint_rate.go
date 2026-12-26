package provider

// An API's own price rate (@iXerol on X): a router that serves OpenAI's
// and Google's models under one key bills each maker's at its own rate,
// and tells them apart by the API they are asked on. A call that went out
// on an API the user gave a rate of its own bills at it, wherever the
// call is counted (the Usage and Requests pages, a key's spend cap and
// its typed balance); a key's own rate (KeyPriceRates) stands over it, as
// the more particular word, and it stands over a key's rate read from
// the relay and the provider's PriceRate. A price the user set for a
// model stays as set.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// rateEndpoints are the APIs a call's price rate can be set apart for,
// in the order the editor and the CLI list them.
var rateEndpoints = []Protocol{Chat, Responses, Anthropic, Gemini}

// RateEndpoints are the APIs p has of those an API's own price rate is
// set for: one line each in its editor, when it has two or more.
func (p *Provider) RateEndpoints() []Protocol {
	var out []Protocol
	for _, pr := range rateEndpoints {
		if p.Base(pr) != "" {
			out = append(out, pr)
		}
	}
	return out
}

// EndpointCalled is the API a call went out on, from its record's
// Endpoint: the path the agent asked, with " → " and the path asked
// upstream when magpie translated it (gateway's endpointOf). "" for a
// path that is none of the four (an embedding, an image, a count of
// tokens).
func EndpointCalled(path string) Protocol {
	if i := strings.LastIndex(path, "→"); i >= 0 {
		path = path[i+len("→"):]
	}
	path = strings.ToLower(strings.TrimSpace(path))
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	path = strings.TrimRight(path, "/")
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		return Chat
	case strings.HasSuffix(path, "/responses"), strings.HasSuffix(path, "/responses/compact"):
		return Responses
	case strings.HasSuffix(path, "/messages"):
		return Anthropic
	case strings.HasSuffix(path, ":generatecontent"), strings.HasSuffix(path, ":streamgeneratecontent"):
		return Gemini
	}
	return ""
}

// EndpointPriceRate is the price rate the user gave calls on the API
// endpoint, when they gave it one.
func (p *Provider) EndpointPriceRate(endpoint Protocol) (float64, bool) {
	if endpoint == "" {
		return 0, false
	}
	r, ok := p.EndpointPriceRates[string(endpoint)]
	return r, ok && r > 0
}

// atCallRate is p as a call its key keyID sent on the API endpoint bills:
// at the key's own rate the user typed, else the API's, else the key's
// read from the relay, else the provider's (atKeyRate).
func (p Provider) atCallRate(keyID string, endpoint Protocol) Provider {
	if keyID != "" {
		if _, own := p.KeyPriceRate(keyID); own {
			return p.atKeyRate(keyID)
		}
	}
	if r, ok := p.EndpointPriceRate(endpoint); ok {
		p.PriceRate, p.zeroRate, p.keyPeak, p.relayPriced, p.relayRate, p.ownKeyRate = r, false, nil, false, 0, 0
		return p
	}
	return p.atKeyRate(keyID)
}

// EndpointRater answers, for a call's provider id and its record's
// Endpoint, the API the call is priced apart for: "" when the provider
// gave that API no rate of its own, so every other call is priced, and
// cached, as before. Each provider is read once a rater; a rater is for
// one goroutine.
func EndpointRater() func(providerID, endpoint string) string {
	rates := map[string]map[string]float64{}
	return func(id, endpoint string) string {
		if id == "" || endpoint == "" {
			return ""
		}
		m, ok := rates[id]
		if !ok {
			if p, known := byIDOrWas(id); known {
				m = p.EndpointPriceRates
			}
			rates[id] = m
		}
		if len(m) == 0 {
			return ""
		}
		ep := string(EndpointCalled(endpoint))
		if m[ep] > 0 {
			return ep
		}
		return ""
	}
}

// ParseEndpoint reads an API as the CLI takes it: chat, responses,
// anthropic or gemini, or a name of one (openai, messages, claude).
func ParseEndpoint(s string) (Protocol, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "chat", "openai", "completions", "chat-completions":
		return Chat, nil
	case "responses":
		return Responses, nil
	case "anthropic", "messages", "claude":
		return Anthropic, nil
	case "gemini", "google":
		return Gemini, nil
	}
	return "", fmt.Errorf("an API is chat, responses, anthropic or gemini, not %q", s)
}

// apiWords says a key's rate's message of an API's
var apiWords = strings.NewReplacer("a key's own", "an API's own", "a key's", "an API's")

// ParseEndpointPriceRate is the price rate an API's calls bill at, as the
// CLI takes it: 0.5, 1.2x, ×2; default (nil) for the provider's.
func ParseEndpointPriceRate(s string) (*float64, error) {
	r, err := ParseKeyPriceRate(s)
	if err != nil {
		return nil, errors.New(apiWords.Replace(err.Error()))
	}
	return r, nil
}

// SetEndpointPriceRate gives calls on the API endpoint of the provider id
// a price rate of their own, or with nil the provider's again.
func SetEndpointPriceRate(id string, endpoint Protocol, rate *float64) error {
	if rate != nil {
		if bad := KeyPriceRateOK(*rate); bad != "" {
			return fmt.Errorf("%s, not %v", apiWords.Replace(bad), *rate)
		}
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.Account != nil {
		return fmt.Errorf("%s is a subscription: a price rate of an API's own is for a provider of API keys", p.Name)
	}
	if !slices.Contains(p.RateEndpoints(), endpoint) {
		return fmt.Errorf("%s has no %s API", p.Name, endpoint)
	}
	m := map[string]float64{}
	for k, v := range p.EndpointPriceRates {
		m[k] = v
	}
	k := string(endpoint)
	if rate == nil {
		if _, had := m[k]; !had {
			return nil
		}
		delete(m, k)
	} else {
		m[k] = *rate
	}
	p.EndpointPriceRates = m
	return Save(*p)
}

// normalEndpointPriceRates is p's rates as they are kept: for the APIs it
// has, rates that are rates; nil for none, and for a subscription.
func normalEndpointPriceRates(p Provider) map[string]float64 {
	if p.Account != nil {
		return nil
	}
	var out map[string]float64
	for k, r := range p.EndpointPriceRates {
		pr, err := ParseEndpoint(k)
		if err != nil || KeyPriceRateOK(r) != "" || !slices.Contains(p.RateEndpoints(), pr) {
			continue
		}
		if out == nil {
			out = map[string]float64{}
		}
		out[string(pr)] = r
	}
	return out
}

// pricedEndpoint is the API a call to model is priced on before it is
// made, when its client's isn't known (PriceAt): the one it is best asked
// on there (Native), else the first of the four the provider speaks, a
// provider with Google's Gemini API alone among them.
func (p *Provider) pricedEndpoint(model string) Protocol {
	if n := p.Native(model); n != "" {
		return n
	}
	for pr := range p.speaking {
		if slices.Contains(rateEndpoints, pr) {
			return pr
		}
	}
	return ""
}
