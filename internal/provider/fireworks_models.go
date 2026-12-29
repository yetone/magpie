package provider

// Fireworks Nexus' model list, as Fireworks' own Nexus CLI makes it
// (models.mjs in fw-ai-external/nexus-cli): auto, and for a plan that lets
// a model be chosen, the coding models of /v1/serverless/models with their
// faster and cheaper modes.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// isNexus says p is Fireworks Nexus at Fireworks itself. Moved to a relay's
// address it isn't: the key is the relay's, and Fireworks isn't asked with it.
func (p Provider) isNexus() bool {
	return p.Preset == "fireworks-nexus" && p.Account == nil &&
		p.Host() == "api.fireworks.ai" &&
		!slices.ContainsFunc([]string{p.Chat, p.Responses, p.Anthropic}, func(u string) bool {
			return u != "" && HostOf(u) != "api.fireworks.ai"
		})
}

// nexusModels is what p's key may use: auto alone on a plan held to it.
func (p Provider) nexusModels(ctx context.Context) ([]catalog.Model, error) {
	auto := p.planModels(nil)
	chooses, err := nexusChooses(ctx, p.Key)
	if err != nil {
		return nil, err
	}
	if !chooses {
		return auto, nil
	}
	rows, err := nexusServerless(ctx, p.Key)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(map[string]any{"data": nexusRows(rows)})
	if err != nil {
		return nil, err
	}
	ms, _, _, err := catalog.ReadPage(fireworksAPI+"/v1/serverless/models", b, nil)
	if err != nil {
		return nil, err
	}
	return append(auto, ms...), nil
}

// nexusChooses says whether key's plan lets a model be named. Pro and Team
// take only auto, and answer 403 to any other, unless the plan says
// allowModelChoice; an Enterprise account, and one on no plan or that won't
// tell this key, may name any.
func nexusChooses(ctx context.Context, key string) (bool, error) {
	account, _, err := fireworksVerify(ctx, key)
	if err != nil {
		return false, err
	}
	plans, err := nexusPlans(ctx, key, account)
	if errors.Is(err, errNoBalance) || err == nil && len(plans) == 0 {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	in, found := nexusPlanInForce(plans)
	if !found {
		in = plans[0] // the last one there was
	}
	switch nexusTierName(in.Tier) {
	case "Pro", "Teams":
		return in.AllowModelChoice && in.paid(), nil
	case "":
		return false, errors.New("fireworks: a plan that isn't named")
	}
	return true, nil
}

// nexusServerlessRow is a row of /v1/serverless/models: a model in one
// mode. The name is the model's id; a mode other than standard is asked
// for by its usage_identifier.
type nexusServerlessRow struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Label    string   `json:"display_name"`
	Mode     string   `json:"serverless_mode"`
	UsageID  string   `json:"usage_identifier"`
	UseCases []string `json:"use_cases"`
	whole    map[string]any
}

func (r *nexusServerlessRow) UnmarshalJSON(b []byte) error {
	type plain nexusServerlessRow
	return errors.Join(json.Unmarshal(b, (*plain)(r)), json.Unmarshal(b, &r.whole))
}

func (r nexusServerlessRow) model() string { return cmp.Or(r.Name, r.ID) }
func (r nexusServerlessRow) coding() bool  { return slices.Contains(r.UseCases, "coding") }

// nexusServerless reads the whole list: half of it would take away models
// the user picked.
func nexusServerless(ctx context.Context, key string) ([]nexusServerlessRow, error) {
	var rows []nexusServerlessRow
	path := "/v1/serverless/models"
	for range 20 {
		_, b, status, err := fireworksGet(ctx, key, path)
		if err != nil {
			return nil, err
		}
		var r struct {
			Data  []nexusServerlessRow `json:"data"`
			Next  string               `json:"nextPageToken"`
			Snake string               `json:"next_page_token"`
		}
		if status != http.StatusOK || json.Unmarshal(b, &r) != nil {
			return nil, fireworksRefused(status)
		}
		rows = append(rows, r.Data...)
		next := cmp.Or(r.Next, r.Snake)
		if next == "" {
			return rows, nil
		}
		path = "/v1/serverless/models?pageToken=" + url.QueryEscape(next)
	}
	return nil, errors.New("fireworks: the model list has no end")
}

var nexusModes = map[string]string{"ultrafast": "Ultra-fast", "fast": "Fast", "flex": "Flex"}

// nexusRows are the rows to list, each under the id it is asked for by, and
// a mode's named after it: "GLM 5.3 (Fast)". Left out are Spot, which
// Fireworks refuses (403) to accounts below its Tier 3, Priority, which is
// asked for with the model's own id and a service_tier, and a model not
// tagged for coding. No Flex row is tagged, so a mode goes by its model's.
func nexusRows(rows []nexusServerlessRow) []map[string]any {
	tagged, coding := false, map[string]bool{}
	for _, r := range rows {
		tagged = tagged || len(r.UseCases) > 0
		coding[r.model()] = coding[r.model()] || r.coding()
	}
	out, seen := []map[string]any{}, map[string]bool{"auto": true}
	for _, r := range rows {
		base := r.model()
		if base == "" || lastPart(base) == "auto" {
			continue // auto is already first, with its documented facts
		}
		id, name := base, cmp.Or(r.Label, lastPart(base))
		if r.Mode != "" && r.Mode != "standard" {
			id, name = r.UsageID, name+" ("+cmp.Or(nexusModes[r.Mode], r.Mode)+")"
		}
		if r.Mode == "priority" || strings.HasSuffix(r.Mode, "spot") || seen[id] || id == "" ||
			tagged && !r.coding() && (len(r.UseCases) > 0 || !coding[base]) {
			continue
		}
		seen[id] = true
		if r.whole == nil {
			r.whole = map[string]any{}
		}
		r.whole["id"], r.whole["name"], r.whole["display_name"] = id, name, name
		if r.whole["supports_images"] == nil {
			r.whole["supports_images"] = r.whole["supports_image_input"]
		}
		out = append(out, r.whole)
	}
	return out
}
