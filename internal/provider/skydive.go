package provider

import (
	"net/url"
	"strings"
)

// skydivePrefix begins the ids of ChatGPT's desktop models: sd-fast and
// sd-ultrafast.
const skydivePrefix = "sd-"

// SkydiveModel says id is one of ChatGPT's desktop models, asked for in a
// Skydive session's offer (POST /realtime/sd) and nowhere else. ChatGPT
// lists them for no account, so magpie's lists of a ChatGPT account's
// models never name one.
func SkydiveModel(id string) bool {
	return len(id) > len(skydivePrefix) && strings.HasPrefix(id, skydivePrefix)
}

// skydives says p is a ChatGPT account and model one of its desktop
// models, which no list of its can name (servesUnlisted).
func (p *Provider) skydives(model string) bool {
	return p.SkydiveURL() != "" && SkydiveModel(p.OwnModelID(model))
}

// SkydiveURL is where p's ChatGPT account takes a Skydive session's offer:
// /realtime/sd at the origin of its backend, beside /backend-api. "" for a
// provider that isn't a ChatGPT account.
func (p *Provider) SkydiveURL() string {
	if p.Account == nil || p.Account.Agent != "codex" {
		return ""
	}
	u, err := url.Parse(p.Base(Responses))
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/realtime/sd"
}
