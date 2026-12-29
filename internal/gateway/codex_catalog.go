package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// CodexCatalogPath is Codex's model list in its own shape, for a Codex that
// names magpie its model_provider (base_url <gateway>/v1) on another
// computer, with a gateway key (#1281): its model_catalog_url. /v1/models
// stays OpenAI's list for every other client, and is this one for Codex
// asking it at its provider's base_url (codexAsksList); CodexPath's list
// is the ChatGPT backend's, for a Codex signed in to ChatGPT here.
const CodexCatalogPath = "/v1/codex/models"

// codexCatalogMost is the most of a catalog Codex reads from a
// model_catalog_url (MAX_MODEL_CATALOG_BYTES in codex-rs's models
// endpoint): past it the whole list fails to load and Codex's picker has
// none of magpie's models. Codex 0.166 reads it whole (models_endpoint.rs
// passes no response_body_limit_bytes), see codexReadsWholeCatalog.
const codexCatalogMost = 1 << 20

// codexReadsWholeCatalog says whether the Codex asking, by the
// ?client_version= it sends with a model_catalog_url, reads the catalog
// whatever its size: 0.166 and later. Every entry carries the instructions
// official Codex sends its model (~21 KB for GPT-6's and for a model Codex
// doesn't know), so 1 MiB holds about 48 of them; a Codex that doesn't say
// its version is held to it.
func codexReadsWholeCatalog(v string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(v, "%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > 0 || minor >= 166
}

// codexCatalog answers CodexCatalogPath: the models magpie shows Codex, as
// the model_catalog_json magpie writes for a Codex here describes them,
// kept to the models a gateway key may use (keyAllowed, as /v1/models is).
// For a Codex before 0.166 (by its ?client_version=, codexReadsWholeCatalog)
// entries that would take the answer past codexCatalogMost are left out,
// the last first, and the answer says how many in X-Magpie-Left-Out.
func (s *Server) codexCatalog(w http.ResponseWriter, r *http.Request) {
	// the catalog, the groups and the windows read the providers over and
	// over: held, they are built once (#746)
	defer provider.Hold()()
	shown, _ := provider.CatalogFor("codex")
	ms := provider.CodexCatalog(keyListed(r, "codex", shown, provider.ModelOff("codex")))
	head, tail := []byte(`{"models":[`), []byte("]}\n")
	var b bytes.Buffer
	b.Write(head)
	n, out := 0, 0
	most := codexCatalogMost
	if codexReadsWholeCatalog(r.URL.Query().Get("client_version")) && !codexCapsBaseList(r) {
		most = math.MaxInt
	}
	// the Codex app reads the first 100 alone (codexcat.AppList): a ChatGPT
	// account's own models and the ones this key's Codex used are among
	// them, and kept when the end is cut
	// audio only to a Codex that knows the word (codexcat.TakesAudio):
	// one before it fails its whole config on it
	entries := codexcat.EntriesAudio(ms, 0, codexcat.TakesAudio(r.URL.Query().Get("client_version")))
	codexcat.FitOwn(entries, usage.CodexUsedBy(access.Caller(r.Context()).KeyID), codexcat.OwnIn(ms))
	codexcat.Within(entries, access.Caller(r.Context()).Efforts)
	for _, e := range entries {
		var one bytes.Buffer
		enc := json.NewEncoder(&one)
		enc.SetEscapeHTML(false)
		if enc.Encode(e) != nil {
			continue
		}
		raw := bytes.TrimRight(one.Bytes(), "\n")
		if b.Len()+1+len(raw)+len(tail) > most {
			out++
			continue
		}
		if n > 0 {
			b.WriteByte(',')
		}
		b.Write(raw)
		n++
	}
	b.Write(tail)
	if out > 0 {
		log.Printf("%s: %d of Codex's %d models left out, past the %d bytes Codex reads of a catalog; pick fewer for Codex on the Agents page, or hold the key to fewer", r.URL.Path, out, n+out, codexCatalogMost)
		w.Header().Set("X-Magpie-Left-Out", strconv.Itoa(out))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(b.Bytes())
}

// codexAsksList is Codex asking for its model list at its custom
// provider's base_url, /models or /v1/models: a Codex that names magpie a
// model_provider with no model_catalog_url (Codex Desktop's "custom model
// provider", which writes only name, base_url and wire_api) asks there
// with ?client_version= (codex-api's ModelsClient) and decodes its own
// ModelsResponse, {"models":[…]}. OpenAI's list failed every refresh,
// "failed to decode models response: Data at line 1 column 1542" (Dx25 on
// Discord, Codex 0.179). Told by both: Codex's other asks of a /models,
// LM Studio's and Ollama's, send no client_version and read OpenAI's list,
// as every other client does.
func codexAsksList(r *http.Request) bool {
	return r.URL.Query().Has("client_version") && fromCodex(r.Header)
}

// codexCapsBaseList says Codex holds the list it asked for at its
// provider's base_url (not a model_catalog_url) to codexCatalogMost: it
// does for a base_url on https (models_endpoint.rs's
// supports_gateway_catalog: a provider catalog with no model_catalog_url
// is read up to 1 MiB), and reads one on http whole. A request magpie got
// on plain http from this computer's own name is Codex's http base; any
// other may have come through https (Tailscale Serve, a tunnel), and is
// kept to what Codex reads.
func codexCapsBaseList(r *http.Request) bool {
	if r.URL.Path == CodexCatalogPath {
		return false
	}
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") || !loopbackHost(r.Host)
}

// codexTiersFor is codexTiers of shown, agent's list: kept while the
// catalog is (provider.Kept) where shown is that list as kept, which a
// call with no gateway key narrowing it is. Each /v1/models built Codex's
// whole catalog again, every model's labels, windows and compaction, and
// read Codex's models cache, for the few tiers in it: 17.5 MB of what
// sixteen polls allocated.
func codexTiersFor(agent string, shown []provider.Entry) map[string][]any {
	if !sameIDs(shown, provider.ShownFor(agent)) {
		return codexTiers(shown)
	}
	return provider.Kept("codex-tiers\x00"+agent, func() map[string][]any {
		return codexTiers(provider.ShownFor(agent))
	})
}

// TiersFor are the ids of the service tiers GET /v1/models lists on each of
// agent's models that has any ("priority" is Fast), by the model's id: for
// an agent whose config magpie writes them into (Alma's, #11898).
func TiersFor(agent string) map[string][]string {
	out := map[string][]string{}
	for id, ts := range codexTiersFor(agent, provider.ShownFor(agent)) {
		out[id] = codexcat.TierIDs(ts)
	}
	return out
}

// codexTiersBuilt counts the times codexTiers ran, for a test.
var codexTiersBuilt atomic.Int64

// sameIDs says a and b list the same ids in the same order.
func sameIDs(a, b []provider.Entry) bool {
	return slices.EqualFunc(a, b, func(x, y provider.Entry) bool { return x.ID == y.ID })
}

// codexTiers are the service tiers Codex here is offered on each of shown,
// by id: Fast on a ChatGPT account's GPT model, the tiers of Codex's own
// entry on a relay's. Another magpie that has this one as its provider
// offers its Codex the same, and sends the tier asked on (#1234).
func codexTiers(shown []provider.Entry) map[string][]any {
	codexTiersBuilt.Add(1)
	out := map[string][]any{}
	for id, ts := range codexcat.ServiceTiers(provider.CodexCatalog(shown)) {
		for _, t := range ts {
			out[id] = append(out[id], t)
		}
	}
	return out
}
