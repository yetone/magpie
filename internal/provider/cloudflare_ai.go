package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// CloudflarePreset is Cloudflare Workers AI. It served Jev, and then Clef,
// before its chat models were offered, and keeps the id it had then: the
// groups, agents and usage of whoever had it go on naming it.
const CloudflarePreset = "cloudflare-jev"

// cloudflareCatalog is Workers AI on models.dev: its models' names, reply
// limits and prices.
const cloudflareCatalog = "cloudflare-workers-ai"

// cloudflareChat is the chat address of the Workers AI at api
// (…/client/v4), under an account that is named only when a request is
// sent (cloudflareAt).
// https://developers.cloudflare.com/workers-ai/configuration/open-ai-compatibility/
func cloudflareChat(api string) string { return api + "/accounts/{account_id}/ai/v1" }

// IsCloudflareAI reports whether p is Cloudflare Workers AI with a key
// (rigentei on X), made from its preset. A provider the user added by the
// same address keeps what they gave it.
func (p *Provider) IsCloudflareAI() bool {
	return p.Preset == CloudflarePreset && p.Account == nil && !p.IsPlugin()
}

// cloudflareSaved fills in a Workers AI provider saved while it offered its
// decision models alone: its chat address, and, where the user had picked
// nothing, the three models it served then as picks, so no agent and no
// group gets a model its user didn't tick.
func (p *Provider) cloudflareSaved() {
	if !p.IsCloudflareAI() {
		return
	}
	if p.Catalog == "" {
		p.Catalog = cloudflareCatalog
	}
	if p.Chat != "" || p.DecideVia() != ViaCloudflare {
		return
	}
	api, _ := p.cloudflareBase()
	p.Chat = cloudflareChat(api)
	if len(p.Models) == 0 && !p.NoModels && len(p.Match) == 0 && !p.BestInFamily && !p.FreeOnly {
		for _, m := range cloudflareDecideModels {
			p.Models = append(p.Models, m.ID)
		}
	}
}

// decidesAlone reports whether p is Workers AI serving nothing but
// decision models, as one saved before its chat models were offered does:
// it is tested as it was then, on its key, with no question paid for.
func (p *Provider) decidesAlone() bool {
	return p.IsCloudflareAI() && p.DecideVia() == ViaCloudflare &&
		!slices.ContainsFunc(p.Exposed(), func(m catalog.Model) bool { return !p.OnlyDecides(m.ID) })
}

// noAccountNamed reports whether s, where a Workers AI address names its
// account, is a placeholder left in ($CLOUDFLARE_ACCOUNT_ID, {account_id},
// <id>, :id) or nothing.
func noAccountNamed(s string) bool {
	return s == "" || strings.ContainsAny(s[:1], "$:{<")
}

// cloudflareAt puts the account a request to Workers AI is for in place of
// the placeholder in its address: the account p's endpoints name, else the
// one its token works in (cloudflareAccount). An address that names one is
// left alone.
func (p *Provider) cloudflareAt(ctx context.Context, req *http.Request) error {
	before, after, ok := strings.Cut(req.URL.Path, "/accounts/")
	if !ok {
		return nil
	}
	named, rest, _ := strings.Cut(after, "/")
	if !noAccountNamed(named) {
		return nil
	}
	_, acct := p.cloudflareBase()
	if acct == "" {
		var err error
		if acct, err = p.cloudflareAccount(ctx); err != nil {
			return err
		}
	}
	req.URL.Path, req.URL.RawPath = before+"/accounts/"+acct+"/"+rest, ""
	return nil
}

// cloudflarePerPage is how many models a page of Workers AI's list is
// asked for (its default), and cloudflarePages how many pages are read
// before the list is taken not to end.
const (
	cloudflarePerPage = 100
	cloudflarePages   = 30
)

// cloudflareRow is a model as Workers AI lists it (GET
// /accounts/{account_id}/ai/models/search): its name is the id it is asked
// by, its task says what kind of model it is, and its properties are what
// Cloudflare's docs show on the model's page.
type cloudflareRow struct {
	Name string `json:"name"`
	Task struct {
		Name string `json:"name"`
	} `json:"task"`
	CreatedAt  string `json:"created_at"`
	Properties []struct {
		ID    string          `json:"property_id"`
		Value json.RawMessage `json:"value"`
	} `json:"properties"`
}

// cloudflareModels is Workers AI's own list, as p's token sees it, every
// page of it: the models magpie can ask, the newest first, and the
// decision models after them. Jev isn't in it (Cloudflare serves it from
// TypeSafe) and is always there. A page that can't be read fails the list,
// which leaves the one read before in place.
func (p *Provider) cloudflareModels(ctx context.Context) ([]catalog.Model, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	api, acct := p.cloudflareBase()
	if acct == "" {
		var err error
		if acct, err = p.cloudflareAccount(ctx); err != nil {
			return nil, "", err
		}
	}
	list := api + "/accounts/" + acct + "/ai/models/search"
	var chat, decide []catalog.Model
	seen := map[string]bool{}
	for page := 1; ; page++ {
		if page > cloudflarePages {
			return nil, "", errorf("%s: the list didn't end after %d pages", list, cloudflarePages)
		}
		rows, size, err := p.cloudflarePage(ctx, fmt.Sprintf("%s?per_page=%d&page=%d", list, cloudflarePerPage, page))
		if err != nil {
			return nil, "", err
		}
		fresh := false
		for _, r := range rows {
			if r.Name == "" || seen[r.Name] {
				continue
			}
			seen[r.Name], fresh = true, true
			if m, ok := cloudflareModel(r); ok && m.Decides {
				decide = append(decide, m)
			} else if ok {
				chat = append(chat, m)
			}
		}
		if !fresh || len(rows) < size {
			break
		}
	}
	if len(seen) == 0 {
		return nil, "", errors.New(list + ": no models listed")
	}
	slices.SortStableFunc(chat, func(a, b catalog.Model) int { return cmp.Compare(b.Released, a.Released) })
	out := append(chat, catalog.Model{ID: CloudflareJev, Name: "Jev", Decides: true})
	return append(out, decide...), strings.TrimRight(p.Chat, "/"), nil
}

// cloudflarePage asks one page of the list, and says how many models a
// full page has.
func (p *Provider) cloudflarePage(ctx context.Context, u string) ([]cloudflareRow, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if err := p.Sign(ctx, req, Chat, nil); err != nil {
		return nil, 0, err
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, 0, errorf("%s: %v", u, err)
	}
	var out struct {
		Success *bool           `json:"success"`
		Result  []cloudflareRow `json:"result"`
		Info    struct {
			PerPage int `json:"per_page"`
		} `json:"result_info"`
	}
	bad := json.Unmarshal(b, &out)
	if res.StatusCode != http.StatusOK || out.Success != nil && !*out.Success {
		return nil, 0, &catalog.ListError{URL: u, StatusText: res.Status, Status: res.StatusCode, Msg: APIError(b, "")}
	}
	if bad != nil {
		return nil, 0, errorf("%s: %v", u, bad)
	}
	size := cloudflarePerPage
	if n := out.Info.PerPage; n > 0 {
		size = n // it gives fewer a page than asked
	}
	return out.Result, size, nil
}

// cloudflareModel is a listed model as magpie serves it, by the task
// Cloudflare names on it: "Text Generation" is a chat model, and the
// embedding tasks' are served on /v1/embeddings, and a "Text-to-Image" one
// draws when magpie knows its request (CloudflareDraws). A task whose
// models magpie has no request for isn't offered. Cloudflare's own
// decision models (Clef) are listed under Text Generation too, and answer
// no conversation, as its Clairic (it takes fields out of a text) doesn't:
// they are told by their names.
// https://developers.cloudflare.com/workers-ai/concepts/decision-models/
func cloudflareModel(r cloudflareRow) (catalog.Model, bool) {
	m := catalog.Model{ID: r.Name}
	switch {
	case r.Task.Name == "Text Embeddings" || r.Task.Name == "Multimodal Embeddings":
		// each takes OpenAI's embeddings request, the multimodal one too
		m.Serves = catalog.ServesEmbedding
	case r.Task.Name == "Text-to-Image":
		takes := CloudflareDraws(r.Name)
		if takes == "" {
			return m, false
		}
		m.Draws, m.OutputModalities, m.Images = true, []string{"image"}, takes == CloudflareFlux2
	case r.Task.Name != "Text Generation" || strings.HasPrefix(r.Name, "@cf/cloudflare/clairic"):
		return m, false
	case CloudflareClef(r.Name):
		m.Decides, m.Name = true, cloudflareClefName(r.Name)
	}
	if len(r.CreatedAt) >= len(time.DateOnly) {
		if _, err := time.Parse(time.DateOnly, r.CreatedAt[:len(time.DateOnly)]); err == nil {
			m.Released = r.CreatedAt[:len(time.DateOnly)]
		}
	}
	for _, v := range r.Properties {
		// a value is a string ("true", "131072") or, for a few, JSON
		var s string
		if json.Unmarshal(v.Value, &s) != nil {
			s = string(v.Value)
		}
		switch v.ID {
		case "context_window":
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				m.Context = n
			}
		case "vision":
			if s == "true" {
				yes := true
				m.ImageInput, m.Images = &yes, true
			}
		case "reasoning":
			m.Reasoning = s == "true"
		case "reasoning_effort":
			var e struct {
				Levels    []string `json:"supported_efforts"`
				Default   string   `json:"default_effort"`
				Mandatory bool     `json:"mandatory"`
			}
			if json.Unmarshal(v.Value, &e) != nil {
				continue
			}
			for _, l := range catalog.EffortRank { // weakest first, as every list is
				if slices.Contains(e.Levels, l) {
					m.Efforts = append(m.Efforts, l)
				}
			}
			if slices.Contains(m.Efforts, e.Default) {
				m.DefaultEffort = e.Default
			}
			m.AlwaysThinks = e.Mandatory
		case "price":
			m.Price = cloudflarePrice(v.Value)
		}
	}
	return m, true
}

// cloudflarePrice is a listed model's price in USD per million tokens, nil
// for one priced another way (by the image, by the minute) or not at all.
func cloudflarePrice(raw json.RawMessage) *catalog.Price {
	var parts []struct {
		Unit     string  `json:"unit"`
		Price    float64 `json:"price"`
		Currency string  `json:"currency"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var pr catalog.Price
	priced := false
	for _, x := range parts {
		if x.Currency != "USD" || x.Price < 0 {
			continue
		}
		switch x.Unit {
		case "per M input tokens":
			pr.Input, priced = x.Price, true
		case "per M output tokens":
			pr.Output = x.Price
		case "per M cached input tokens":
			pr.CacheRead = x.Price
		}
	}
	if !priced {
		return nil
	}
	if pr.CacheRead == 0 {
		pr.CacheRead = pr.Input // no price for a cached token is no discount
	}
	if !pr.Within(catalog.PriceMost) {
		return nil
	}
	return &pr
}

// cloudflareListPrice is what Workers AI's own list says own costs.
func (p *Provider) cloudflareListPrice(own string) (catalog.Price, bool) {
	if !p.IsCloudflareAI() {
		return catalog.Price{}, false
	}
	for _, m := range p.liveByOwnID(own) {
		if m.Price != nil {
			return *m.Price, true
		}
	}
	// an embedding model, kept apart from the chat ones
	for _, m := range catalog.LiveServing(p.ID, "") {
		if m.ID == own && m.Price != nil {
			return *m.Price, true
		}
	}
	return catalog.Price{}, false
}

// cloudflareShort are the models whose page says max_tokens is 256 (2000
// for SEA-LION) when a request names none; the newer ones' says no such
// thing. https://developers.cloudflare.com/workers-ai/models/
var cloudflareShort = map[string]bool{
	"@cf/openai/gpt-oss-120b":                      true,
	"@cf/openai/gpt-oss-20b":                       true,
	"@cf/ibm-granite/granite-4.0-h-micro":          true,
	"@cf/meta/llama-3.2-11b-vision-instruct":       true,
	"@cf/meta/llama-3.3-70b-instruct-fp8-fast":     true,
	"@cf/meta/llama-4-scout-17b-16e-instruct":      true,
	"@cf/meta/llama-guard-3-8b":                    true,
	"@cf/mistral/mistral-7b-instruct-v0.2-lora":    true,
	"@cf/mistralai/mistral-small-3.1-24b-instruct": true,
	"@cf/qwen/qwen2.5-coder-32b-instruct":          true,
	"@cf/aisingapore/gemma-sea-lion-v4-27b-it":     true,
}

// CloudflareShort reports whether p is Workers AI and cuts a reply of
// model that names no limit after a few hundred tokens.
func (p *Provider) CloudflareShort(model string) bool {
	return p.IsCloudflareAI() && cloudflareShort[model]
}

// How an image model of Workers AI is asked, each on its own page of
// Cloudflare's docs; every one is asked at /ai/run/<model>, since Workers
// AI has no images API.
const (
	// CloudflareFlux1 takes a JSON prompt and steps, and no size.
	// https://developers.cloudflare.com/workers-ai/models/flux-1-schnell/
	CloudflareFlux1 = "flux-1"
	// CloudflareFlux2 takes a multipart form, for a prompt alone too, and up
	// to four images to draw from.
	// https://developers.cloudflare.com/workers-ai/models/flux-2-dev/
	CloudflareFlux2 = "flux-2"
	// CloudflareLeonardo takes a JSON prompt, a width and a height.
	// https://developers.cloudflare.com/workers-ai/models/lucid-origin/
	// https://developers.cloudflare.com/workers-ai/models/phoenix-1.0/
	CloudflareLeonardo = "leonardo"
)

// CloudflareDraws is how Workers AI's image model own, by its own id, is
// asked; "" for one whose request magpie doesn't know, which isn't offered.
func CloudflareDraws(own string) string {
	switch {
	case own == "@cf/black-forest-labs/flux-1-schnell":
		return CloudflareFlux1
	case cloudflareNamed(own, "@cf/black-forest-labs/flux-2-"):
		return CloudflareFlux2
	case own == "@cf/leonardo/lucid-origin", own == "@cf/leonardo/phoenix-1.0":
		return CloudflareLeonardo
	}
	return ""
}

// cloudflareNamed reports whether model is prefix and a name after it, for a
// model of a family magpie knows, newer than it. The model is part of the
// address it is run at (…/ai/run/<model>: DrawsOnCloudflare,
// DecideModelURL), and a caller types it: past the prefix it is letters,
// digits, - . and _ alone. A / there would go on to another part of
// Cloudflare's API (flux-2-x/../../…) with the provider's token, past the
// models a gateway key is held to.
func cloudflareNamed(model, prefix string) bool {
	rest, ok := strings.CutPrefix(model, prefix)
	return ok && rest != "" && !strings.ContainsFunc(rest, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	})
}

// DrawsOnCloudflare is how p, Workers AI, is asked to draw with model, and
// the address that is asked at (its account put in by Sign); "" for any
// other provider or model.
func (p Provider) DrawsOnCloudflare(model string) (takes, url string) {
	if !p.IsCloudflareAI() {
		return "", ""
	}
	own := UpstreamName(p, model)
	if takes = CloudflareDraws(own); takes == "" {
		return "", ""
	}
	return takes, strings.TrimSuffix(strings.TrimRight(p.Base(Chat), "/"), "/v1") + "/run/" + own
}

// formBoundary parts the forms magpie writes itself for a test.
const formBoundary = "magpie-form-boundary"

// tinyCloudflare is the smallest drawing asked of a model that takes takes.
func tinyCloudflare(takes string) string {
	switch takes {
	case CloudflareFlux1:
		return `{"prompt":"a dot","steps":1}`
	case CloudflareFlux2:
		var b strings.Builder
		for _, f := range [][2]string{{"prompt", "a dot"}, {"width", "256"}, {"height", "256"}} {
			fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=%q\r\n\r\n%s\r\n", formBoundary, f[0], f[1])
		}
		return b.String() + "--" + formBoundary + "--\r\n"
	}
	return `{"prompt":"a dot","width":512,"height":512,"num_steps":1}`
}
