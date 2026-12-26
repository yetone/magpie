package catalog

// models.dev's api.json (v1) leaves out the models it marks v2_only, and
// every embedding model is one: OpenRouter's qwen/qwen3-embedding-8b and
// its 39 others aren't in v1 at all, Vercel's 28 are there with no price.
// It leaves out every decision model too: OpenCode's Jev 1.14, Gemini
// Decision 1 and GPT-6 Luna Decision, at Zen and at Go, are in neither
// v1 nor v1's ?type=all, so a System One call on them was counted
// unpriced and the user asked to set a price models.dev lists (Norethcy
// on X). Its experimental v2 catalog lists both kinds, each with what its
// host charges a million tokens, so an embedding call there was counted
// unpriced (Winnie7572 on X, #7321: 415 of 420). Sync keeps v2's
// embedding and decision models beside the provider catalog, and the load
// adds each one v1 lacks, or lists without a price, to v1's provider, or
// to a provider of its own v1 doesn't list (TypeSafe): v1's word stands
// wherever it gives one.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

// v2Kinds are the kinds of model read from models.dev's v2 catalog, as
// its type names them: those v1 leaves out, which magpie prices by the
// token.
var v2Kinds = []string{"embedding", "decision"}

// V2Path is where Sync keeps models.dev's v2 embedding and decision
// models, beside its provider catalog.
func V2Path() string {
	return filepath.Join(filepath.Dir(CachePath()), "v2.json")
}

// embeddingsPath is where magpie before decision models kept v2's
// embedding models alone. It is read until V2Path is kept, so those stay
// priced until the first Sync, and removed once it is.
func embeddingsPath() string {
	return filepath.Join(filepath.Dir(CachePath()), "embeddings.json")
}

// v2Source is the v2 file the load reads: V2Path, else the embeddings
// kept before it.
func v2Source() string {
	if _, err := os.Stat(V2Path()); err != nil {
		if _, err := os.Stat(embeddingsPath()); err == nil {
			return embeddingsPath()
		}
	}
	return V2Path()
}

// v2Tried is set once this process asked models.dev for its v2 models,
// answered or not (labsTried).
var v2Tried atomic.Bool

// v2URL is v2's embedding and decision models, and its media models
// (media.go), beside the provider
// catalog modelsDevURL names, or "" when it names none (a test's own
// server root). models.dev takes the kinds as one list.
func v2URL() string {
	if base, ok := strings.CutSuffix(modelsDevURL, "/api.json"); ok {
		return base + "/experimental/v2.0/api.json?type=" + strings.Join(append(slices.Clone(v2Kinds), v2MediaKinds...), ",")
	}
	return ""
}

// v2Provider and v2Model are what magpie reads of a v2 provider and its
// models: v2 names a model's kind (type), words its inputs as media types,
// and prices each part as {"price": USD a million tokens}, or a unit's
// ("character") when it says one.
type v2Provider struct {
	Name   string             `json:"name"`
	Models map[string]v2Model `json:"models"`
}

type v2Model struct {
	ID          string       `json:"id"`
	Canonical   string       `json:"canonical_id"`
	Type        string       `json:"type"`
	Name        string       `json:"name"`
	Family      string       `json:"family"`
	ReleaseDate string       `json:"release_date"`
	Modalities  v2Modalities `json:"modalities"`
	Limit       struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Cost *v2Cost `json:"cost"`
}

type v2Modalities struct {
	Input []string `json:"input"`
}

// v2Cost is a model's price by modality (text, image, audio, video), each
// part priced as it goes in and as it comes out; text's is the one read
// as a price by the token, the rest a media model's (media.go).
type v2Cost struct {
	Text *v2IO
	all  map[string]v2IO
}

type v2IO struct {
	Input  *v2Part `json:"input"`
	Output *v2Part `json:"output"`
}

func (c *v2Cost) UnmarshalJSON(b []byte) error {
	var by map[string]json.RawMessage
	if json.Unmarshal(b, &by) != nil {
		return nil
	}
	for k, raw := range by {
		var io v2IO
		// multipliers (batch, a service tier) are a list: passed over
		if json.Unmarshal(raw, &io) != nil || io.Input == nil && io.Output == nil {
			continue
		}
		if c.all == nil {
			c.all = map[string]v2IO{}
		}
		c.all[k] = io
	}
	if t, ok := c.all["text"]; ok {
		c.Text = &t
	}
	return nil
}

// v2Part is one part's price: its price a million tokens, what reading
// and writing the cache costs, and the prices that hold over a context
// size. An override on anything else (a region, a batch, images in the
// request) is left out: the price without it is the one magpie can tell.
type v2Part struct {
	Price     *float64     `json:"price"`
	Unit      string       `json:"unit"`
	Cache     *v2Cache     `json:"cache"`
	Overrides []v2Override `json:"overrides"`
}

type v2Cache struct {
	Read  *float64 `json:"read"`
	Write v2Write  `json:"write"`
}

type v2Override struct {
	When  map[string]json.RawMessage `json:"when"`
	Price *float64                   `json:"price"`
	Cache *v2Cache                   `json:"cache"`
}

// v2Write is a cache write's price, which v2 gives as one number or by
// how long the write is kept ({"30m": 0.125, "12h": 0.25}): the shortest
// keep's, as v1 gives the same model's (opencode-go gpt-6-luna's
// cache_write 0.125). A keep of a length v2 words otherwise is passed
// over.
type v2Write struct{ price *float64 }

func (w *v2Write) UnmarshalJSON(b []byte) error {
	var n float64
	if json.Unmarshal(b, &n) == nil {
		w.price = &n
		return nil
	}
	var by map[string]float64
	if json.Unmarshal(b, &by) != nil {
		return nil
	}
	var shortest time.Duration
	for k, v := range by {
		d, err := time.ParseDuration(k)
		if err != nil || d <= 0 {
			continue
		}
		if w.price == nil || d < shortest {
			v := v
			w.price, shortest = &v, d
		}
	}
	return nil
}

// above is the context size an override holds over, as a Tier's Above
// (a request over it), when context is all it is about.
func (o v2Override) above() (int, bool) {
	raw, ok := o.When["context"]
	if !ok || len(o.When) != 1 {
		return 0, false
	}
	var c struct {
		Gt  *float64 `json:"gt"`
		Gte *float64 `json:"gte"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return 0, false
	}
	switch {
	case c.Gt != nil && *c.Gt > 0 && *c.Gt == math.Trunc(*c.Gt):
		return int(*c.Gt), true
	case c.Gte != nil && *c.Gte > 1 && *c.Gte == math.Trunc(*c.Gte):
		return int(*c.Gte) - 1, true
	}
	return 0, false
}

// price is the model's text price a million tokens: its input's, its
// cache's, and its output's or none, with the tiers its context
// overrides give. A model priced by another unit (Vertex's per
// character), or with no input price, has none here. A free one is
// priced at nothing, which is known, not unknown.
func (m v2Model) price() (*Price, bool) {
	if m.Cost == nil || m.Cost.Text == nil {
		return nil, false
	}
	in, out := m.Cost.Text.Input, m.Cost.Text.Output
	if in == nil || in.Price == nil || in.Unit != "" || *in.Price < 0 {
		return nil, false
	}
	p := &Price{Input: *in.Price}
	if in.Cache != nil {
		if in.Cache.Read != nil && *in.Cache.Read >= 0 {
			p.CacheRead = *in.Cache.Read
		}
		if w := in.Cache.Write.price; w != nil && *w >= 0 {
			p.CacheWrite = *w
		}
	}
	if out != nil {
		if out.Unit != "" || out.Price == nil || *out.Price < 0 {
			return nil, false
		}
		p.Output = *out.Price
	}
	tiers := map[int]*Tier{}
	tier := func(above int) *Tier {
		if t, ok := tiers[above]; ok {
			return t
		}
		t := &Tier{Above: above, Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite: p.CacheWrite}
		tiers[above] = t
		return t
	}
	for _, o := range in.Overrides {
		above, ok := o.above()
		if !ok || o.Price == nil || *o.Price < 0 {
			continue
		}
		t := tier(above)
		t.Input = *o.Price
		if o.Cache != nil {
			if o.Cache.Read != nil && *o.Cache.Read >= 0 {
				t.CacheRead = *o.Cache.Read
			}
			if w := o.Cache.Write.price; w != nil && *w >= 0 {
				t.CacheWrite = *w
			}
		}
	}
	if out != nil {
		for _, o := range out.Overrides {
			if above, ok := o.above(); ok && o.Price != nil && *o.Price >= 0 {
				tier(above).Output = *o.Price
			}
		}
	}
	for _, t := range tiers {
		p.Tiers = append(p.Tiers, *t)
	}
	// lowest first, as Price.UnmarshalJSON keeps them
	slices.SortFunc(p.Tiers, func(a, b Tier) int { return a.Above - b.Above })
	return p, true
}

// readV2 is the v2 models Sync kept, by provider, or none when it has
// none or can't be read: v1 answers alone, as before.
func readV2(d *catalogReader) map[string]v2Provider {
	if m := readPieces(V2Path(), d.v2, nil); len(m) > 0 {
		return m
	}
	if m := readPieces(lastgood.Bak(V2Path()), d.v2, nil); len(m) > 0 {
		return m
	}
	return readPieces(embeddingsPath(), d.v2, nil)
}

// addV2 gives each provider of the v1 catalog all the v2 embedding and
// decision models it lacks, and a price to one it lists without any. One
// added outputs its kind ("embedding", "decision") whatever v2 says (it
// words some "text"), so it is never taken for a chat model (textModel).
// A provider v1 doesn't list at all is added with those models, its name
// and nothing else: TypeSafe, Jev's maker, is in v2 alone, and its own
// price is the one a host with no price of its own (the TypeSafe Jev
// preset, Vercel's /typesafe) and the price sheet take (MakerPriced).
func addV2(all map[string]mdProvider, v2 map[string]v2Provider, held *shared) {
	for pid, p := range v2 {
		have, ok := all[pid]
		if !ok {
			kinds := false
			for _, x := range p.Models {
				kinds = kinds || slices.Contains(v2Kinds, x.Type)
			}
			if !kinds {
				continue
			}
			have = mdProvider{ID: pid, Name: p.Name}
		}
		if have.Models == nil {
			have.Models = held.models.setOf(nil)
			all[pid] = have
		}
		var ms []readModel
		for id, x := range p.Models {
			if !slices.Contains(v2Kinds, x.Type) {
				continue
			}
			pr, priced := x.price()
			if was, ok := have.Models.get(id); ok {
				if was.Cost == nil && priced {
					was.Cost = pr
					ms = append(ms, readModel{id, was})
				}
				continue
			}
			if x.ID == "" {
				x.ID = id
			}
			m := mdModel{ID: x.ID, Name: x.Name, ReleaseDate: x.ReleaseDate, Family: x.Family, Canonical: x.Canonical}
			m.Modalities.Input, m.Modalities.Output = held.list(Kinds(x.Modalities.Input)), held.list([]string{x.Type})
			m.Limit.Context, m.Limit.Output = x.Limit.Context, x.Limit.Output
			if priced {
				m.Cost = pr
			}
			ms = append(ms, readModel{id, m})
		}
		if len(ms) == 0 {
			continue
		}
		// of two rows of one id, the set keeps the later
		were := make([]readModel, 0, have.Models.len()+len(ms))
		for id, m := range have.Models.all() {
			were = append(were, readModel{id, m})
		}
		have.Models = held.models.setOf(append(were, ms...))
		all[pid] = have
	}
}

// syncV2 fetches v2's embedding and decision models into V2Path, written
// whole through a rename, and removes the embeddings kept before it. A
// failed fetch, or an answer that isn't a catalog, keeps the one kept
// before.
func syncV2(ctx context.Context) (bool, error) {
	u := v2URL()
	if u == "" {
		return false, nil
	}
	v2Tried.Store(true)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "magpie")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("models.dev v2: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return false, err
	}
	var probe map[string]v2Provider
	if err := json.Unmarshal(b, &probe); err != nil || len(probe) == 0 {
		return false, fmt.Errorf("models.dev v2: unexpected payload")
	}
	changed, err := keepFetched(V2Path(), b)
	if err != nil {
		return false, err
	}
	if os.Remove(embeddingsPath()) == nil {
		// the load read the old file until now: what it reads is another
		changed = true
	}
	return changed, nil
}

// v2Missing is labsMissing for the v2 models: a catalog kept before
// magpie read them, or kept with v2's embedding models alone, or without
// its media models (media.go), has them fetched at once, not a day later.
func v2Missing() bool {
	if v2Tried.Load() || v2URL() == "" || Source() != CachePath() {
		return false
	}
	st, err := os.Stat(V2Path())
	return err != nil || !v2HasMedia(st)
}
