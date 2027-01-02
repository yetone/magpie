package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	syncatomic "sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// fakeAlma is Alma's API as its spec has it: providers and settings in
// memory, and every write counted.
type fakeAlma struct {
	mu        sync.Mutex
	providers []map[string]any
	settings  map[string]any
	writes    []string
	keys      []string // the API keys sent
	n         int
	health    map[string]any // /api/health's answer, when not only a status
}

func (f *fakeAlma) provider(id string) map[string]any {
	for _, p := range f.providers {
		if p["id"] == id {
			return p
		}
	}
	return nil
}

func (f *fakeAlma) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != "GET" {
		f.writes = append(f.writes, r.Method+" "+r.URL.Path)
	}
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // api, providers, id, models
	switch {
	case r.URL.Path == "/api/health":
		if f.health != nil {
			reply(200, f.health)
			break
		}
		reply(200, map[string]any{"status": "ok"})
	case r.URL.Path == "/api/settings" && r.Method == "GET":
		reply(200, f.settings)
	case r.URL.Path == "/api/settings" && r.Method == "PUT":
		// as Alma (deepMerge in its server.ts): a key left out keeps its
		// value, so a setting is cleared by a value, never by leaving it
		// out
		f.settings = almaDeepMerge(f.settings, body)
		reply(200, f.settings)
	case r.URL.Path == "/api/models":
		var out []map[string]any
		for _, p := range f.providers {
			ms, _ := p["models"].([]any)
			for _, m := range ms {
				if o, ok := m.(map[string]any); ok {
					m = o["id"]
				}
				out = append(out, map[string]any{"id": p["id"].(string) + ":" + m.(string), "name": m, "provider": p["name"], "providerId": p["id"]})
			}
		}
		reply(200, out)
	case r.URL.Path == "/api/providers" && r.Method == "GET":
		reply(200, f.providers)
	case r.URL.Path == "/api/providers" && r.Method == "POST":
		// as Alma: the id given (its presets'), else one made up; an id
		// taken fails the insert
		if id, _ := body["id"].(string); id != "" && f.provider(id) != nil {
			reply(500, map[string]any{"error": "Failed to create provider: UNIQUE constraint failed: providers.id"})
			return
		}
		f.n++
		f.keys = append(f.keys, fmt.Sprint(body["apiKey"]))
		if id, _ := body["id"].(string); id == "" {
			body["id"] = fmt.Sprintf("p%d", f.n)
		}
		body["models"], body["availableModels"] = []any{}, []any{}
		f.providers = append(f.providers, body)
		reply(201, body)
	case len(parts) == 3 && r.Method == "PUT":
		p := f.provider(parts[2])
		if k, ok := body["apiKey"]; ok {
			f.keys = append(f.keys, fmt.Sprint(k))
		}
		// as Alma: another baseURL empties its availableModels, not its models
		if u, ok := body["baseURL"]; ok && u != p["baseURL"] {
			p["availableModels"] = []any{}
		}
		for k, v := range body {
			p[k] = v
		}
		reply(200, p)
	case len(parts) == 3 && r.Method == "DELETE":
		for i, p := range f.providers {
			if p["id"] == parts[2] {
				f.providers = append(f.providers[:i], f.providers[i+1:]...)
				break
			}
		}
		w.WriteHeader(204)
	case len(parts) == 4 && parts[3] == "models" && r.Method == "PUT":
		p := f.provider(parts[2])
		// as Alma: models kept as given, availableModels without what
		// capabilities were sent; a model's capabilityOverrides those sent,
		// none if null, and the ones it had if none were
		p["models"] = body["models"]
		if av, ok := body["availableModels"].([]any); ok {
			had := map[any]map[string]any{}
			old, _ := p["availableModels"].([]any)
			for _, m := range old {
				if o, ok := m.(map[string]any); ok {
					had[o["id"]] = o
				}
			}
			for _, m := range av {
				o := m.(map[string]any)
				delete(o, "capabilities")
				if c, sent := o["capabilityOverrides"]; !sent {
					if prev, ok := had[o["id"]]["capabilityOverrides"]; ok {
						o["capabilityOverrides"] = prev
					}
				} else if c == nil {
					delete(o, "capabilityOverrides")
				}
			}
			p["availableModels"] = av
		}
		reply(200, p)
	default:
		http.NotFound(w, r)
	}
}

// almaDeepMerge is Alma's settings merge: an object in both is merged,
// anything else in source takes target's place.
func almaDeepMerge(target, source map[string]any) map[string]any {
	out := maps.Clone(target)
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range source {
		sv, sok := v.(map[string]any)
		tv, tok := out[k].(map[string]any)
		if sok && tok && sv != nil && tv != nil {
			out[k] = almaDeepMerge(tv, sv)
			continue
		}
		out[k] = v
	}
	return out
}

// startAlma serves a fake Alma, with a provider of the user's and settings
// magpie doesn't know, and points magpie at it.
func startAlma(t *testing.T) *fakeAlma {
	t.Helper()
	f := &fakeAlma{
		providers: []map[string]any{{"id": "own", "name": "My OpenAI", "type": "openai", "baseURL": "https://api.openai.com/v1",
			"enabled": true, "apiKey": "encrypted", "models": []any{"gpt-4o"},
			"availableModels": []any{map[string]any{"id": "gpt-4o", "name": "GPT-4o", "capabilities": map[string]any{"vision": true}}}}},
		settings: map[string]any{
			"general": map[string]any{"theme": "dark", "language": "en"},
			"chat":    map[string]any{"defaultModel": "own:gpt-4o", "temperature": 0.7, "modelUsageHistory": map[string]any{"own:gpt-4o": 1.0}},
			"memory":  map[string]any{"enabled": true},
		},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := almaAPI
	almaAPI = srv.URL
	t.Cleanup(func() { almaAPI = old })
	return f
}

// repoint is something else changing a provider's baseURL in Alma: how
// many it changed.
func (f *fakeAlma) repoint(from, to string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.providers {
		if u, _ := p["baseURL"].(string); strings.Contains(u, from) {
			p["baseURL"] = strings.ReplaceAll(u, from, to)
			n++
		}
	}
	return n
}

func (f *fakeAlma) takeWrites() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.writes
	f.writes = nil
	return w
}

func TestAlma(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !a.Detected() {
		t.Fatal("not detected")
	}
	fl := a.Field("model")
	if got := fl.Get(); got != "own:gpt-4o" {
		t.Fatalf("get: %q", got)
	}
	// nothing of magpie's in Alma: Sync adds nothing
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if w := f.takeWrites(); len(w) != 0 {
		t.Fatalf("sync without magpie's provider wrote %v", w)
	}

	var ref string
	for _, o := range fl.Options(a.Values()) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if ref == "" {
		t.Fatal("no magpie model offered")
	}
	if err := a.Apply("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	var mine []map[string]any
	for _, p := range f.providers {
		if p["name"] == "magpie" {
			mine = append(mine, p)
		}
	}
	if len(mine) != 1 {
		t.Fatalf("magpie providers: %v", f.providers)
	}
	p := mine[0]
	ms, _ := p["models"].([]any)
	if p["type"] != "openai" || p["baseURL"] != gatewayV1() || len(f.keys) != 1 || f.keys[0] != "magpie-alma" || p["enabled"] != true || len(ms) == 0 {
		t.Fatalf("magpie provider: %v", p)
	}
	av, _ := p["availableModels"].([]any)
	if ms[0] != ref || len(av) != len(ms) || av[0].(map[string]any)["id"] != ref || av[0].(map[string]any)["name"] == "" {
		t.Fatalf("models: %v %v", ms, av)
	}
	chat := f.settings["chat"].(map[string]any)
	if chat["defaultModel"] != p["id"].(string)+":"+ref || chat["temperature"] != 0.7 || chat["modelUsageHistory"] == nil ||
		f.settings["general"].(map[string]any)["theme"] != "dark" || f.settings["memory"] == nil {
		t.Fatalf("settings: %v", f.settings)
	}
	if got := fl.Get(); got != "magpie/"+ref {
		t.Fatalf("get: %q", got)
	}
	// magpie draws with nothing: Alma's image generation is left be
	if f.settings["imageGen"] != nil {
		t.Fatalf("image generation set with nothing to draw: %v", f.settings["imageGen"])
	}
	// the user's own provider is as it was
	if own := f.provider("own"); own["baseURL"] != "https://api.openai.com/v1" || len(own["models"].([]any)) != 1 || own["name"] != "My OpenAI" {
		t.Fatalf("own provider: %v", own)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift: %+v", d)
	}
	f.takeWrites()

	// nothing changed: nothing written
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	if w := f.takeWrites(); len(w) != 0 {
		t.Fatalf("wrote %v", w)
	}

	// a model gone from the catalog: Sync puts the list right
	p["models"] = []any{"old"}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if w := f.takeWrites(); len(w) != 1 || w[0] != "PUT /api/providers/"+p["id"].(string)+"/models" {
		t.Fatalf("sync wrote %v", w)
	}
	if ms := p["models"].([]any); len(ms) == 0 || ms[0] != ref {
		t.Fatalf("synced models: %v", ms)
	}

	// Alma's own model again: magpie's provider stays
	if err := a.Apply("model", "own:gpt-4o"); err != nil {
		t.Fatal(err)
	}
	if chat := f.settings["chat"].(map[string]any); chat["defaultModel"] != "own:gpt-4o" || f.provider(p["id"].(string)) == nil {
		t.Fatalf("settings: %v providers: %v", f.settings, f.providers)
	}
	// the gateway moved: choosing magpie's model points it back
	p["baseURL"] = "http://127.0.0.1:9/v1"
	if err := a.Apply("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	if len(f.providers) != 2 || p["baseURL"] != gatewayV1() {
		t.Fatalf("providers: %v", f.providers)
	}

	// back to Alma's default: magpie's provider comes out, the user's stays
	if err := a.Apply("model", ""); err != nil {
		t.Fatal(err)
	}
	if len(f.providers) != 1 || f.providers[0]["id"] != "own" || f.settings["chat"].(map[string]any)["defaultModel"] != "" {
		t.Fatalf("providers: %v settings: %v", f.providers, f.settings)
	}
}

// A provider whose models Alma lists as the models themselves, not their
// ids, is read as their ids: one such provider left every one of Alma's
// unread, Alma shown as not set with "json: cannot unmarshal object into
// Go struct field almaProvider.models of type string".
func TestAlmaModelObjects(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.providers = append(f.providers, map[string]any{"id": "relay", "name": "Relay Test", "type": "custom", "baseURL": "https://relay.example/v1",
		"enabled": true, "models": []any{map[string]any{"id": "gpt-5.5", "name": "gpt-5.5", "enabled": true, "isManual": true,
			"capabilityOverrides": map[string]any{"reasoning": true, "reasoningLevels": []any{"medium", "xhigh"}}}}})
	fl := a.Field("model")
	var ref string
	for _, o := range fl.Options(a.Values()) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if ref == "" {
		t.Fatal("no magpie model offered")
	}
	if err := a.Apply("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	if got := fl.Get(); got != "magpie/"+ref {
		t.Fatalf("get: %q", got)
	}
	// magpie's own listed as objects too, the same ones: nothing to write
	var mine map[string]any
	for _, p := range f.providers {
		if p["name"] == "magpie" {
			mine = p
		}
	}
	var objs []any
	for _, id := range mine["models"].([]any) {
		objs = append(objs, map[string]any{"id": id, "enabled": true})
	}
	mine["models"] = objs
	f.takeWrites()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if w := f.takeWrites(); len(w) != 0 {
		t.Fatalf("sync wrote %v", w)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift: %+v", d)
	}
	if r := f.provider("relay"); r["models"].([]any)[0].(map[string]any)["id"] != "gpt-5.5" {
		t.Fatalf("relay provider: %v", r)
	}
}

// slowAlma is startAlma with every answer late: one to a look is never
// given, any other comes after three times what a look waits. hold(false)
// answers at once again, and quit is Alma closed: nothing listens at its
// address any more.
func slowAlma(t *testing.T) (f *fakeAlma, hold func(bool), quit func()) {
	t.Helper()
	syncHome(t)
	f = startAlma(t)
	look, keep := almaClient, almaReadFor
	// past at every look: each one asks
	almaClient, almaReadFor = &http.Client{Timeout: 200 * time.Millisecond, Transport: look.Transport}, 0
	var slow syncatomic.Bool
	slow.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(600 * time.Millisecond):
			}
		}
		f.ServeHTTP(w, r)
	}))
	old := almaAPI
	almaAPI = srv.URL
	t.Cleanup(func() {
		srv.Close()
		almaAPI, almaClient, almaReadFor = old, look, keep
	})
	return f, slow.Store, srv.Close
}

// Alma lists its providers once its plugins have fetched their models, so
// the answer can take seconds (#6091). magpie gave every request 1.5s and
// said Alma isn't running: a pick works, and is recorded, however much
// longer than a look waits Alma takes over each request.
func TestAlmaSlow(t *testing.T) {
	f, _, _ := slowAlma(t)
	if _, err := almaProvidersSeen(); !errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, errAlmaDown) || strings.Contains(err.Error(), almaAPI) {
		t.Errorf("a look at the slow list: %v, want it slow, not down", err)
	}
	// what the pick reads back is a look's to keep
	almaReadFor = time.Minute
	a := alma()
	const ref = "magpie/relay/glm-4.6"
	if err := a.Apply("model", ref); err != nil {
		t.Fatal(err)
	}
	if got := appliedOf(a.ID).Fields["model"]; got != ref || !a.Wired() {
		t.Fatalf("after the pick: recorded %q, want %q and wired", got, ref)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := almaDefault(f.settings); got != "magpie:relay/glm-4.6" || f.provider("magpie") == nil {
		t.Errorf("Alma's default %q, writes %v", got, f.writes)
	}
}

// Another model picked asks such an Alma for its list once, not again after
// Alma's settings are written: before Alma 0.4.3279 a list could take ten
// seconds where models.dev is out of reach.
func TestAlmaSlowPick(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	var lists syncatomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/api/providers" {
			lists.Add(1)
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	old, keep := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, time.Minute
	t.Cleanup(func() { almaAPI, almaReadFor = old, keep })
	a := alma()
	for _, ref := range []string{"magpie/relay/glm-4.6", "magpie/relay/glm-4.5"} {
		lists.Store(0)
		if err := a.Apply("model", ref); err != nil {
			t.Fatal(err)
		}
		if got := a.Field("model").Get(); got != ref || appliedOf(a.ID).Fields["model"] != ref {
			t.Errorf("picked %s: reads %q, recorded %q", ref, got, appliedOf(a.ID).Fields["model"])
		}
	}
	if n := lists.Load(); n != 1 {
		t.Errorf("another model picked asked for the providers %d times, want once", n)
	}
}

// A look Alma doesn't answer in time gives what it answered last: the
// Agents page doesn't show Alma off magpie while it is busy.
func TestAlmaSlowLook(t *testing.T) {
	_, hold, quit := slowAlma(t)
	hold(false)
	a := alma()
	const ref = "magpie/relay/glm-4.6"
	if err := a.Apply("model", ref); err != nil {
		t.Fatal(err)
	}
	if ps, err := almaProvidersSeen(); err != nil || len(ps) == 0 {
		t.Fatalf("a quick look: %v %v", ps, err)
	}
	hold(true)
	if ps, err := almaProvidersSeen(); err != nil || almaMagpie(ps) == nil {
		t.Errorf("a look at a busy Alma: %v %v, want magpie's provider as it was", ps, err)
	}
	if !a.Wired() || a.Field("model").Get() != ref {
		t.Errorf("Alma reads %q, wired %v, while it is busy", a.Field("model").Get(), a.Wired())
	}
	// gone, it is not busy: what it said last doesn't stand for it
	quit()
	if _, err := almaProvidersSeen(); !errors.Is(err, errAlmaDown) {
		t.Errorf("a look at no Alma: %v, want it down", err)
	}
}

// Windows tries a port nobody listens on for about two seconds, longer than
// a look waits: running out of time there is no Alma, not a slow one.
func TestAlmaNobodyListens(t *testing.T) {
	startAlma(t)
	look := almaClient
	almaClient = &http.Client{Timeout: 100 * time.Millisecond, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}}
	t.Cleanup(func() { almaClient = look })
	if _, err := almaProvidersSeen(); !errors.Is(err, errAlmaDown) {
		t.Errorf("a look at a port nobody listens on: %v, want Alma down", err)
	}
}

// A request Alma takes and doesn't answer says so, by its name and without
// the address, whichever it is; a list that stalls after its headers is
// not an empty one to add a provider to.
func TestAlmaTimeout(t *testing.T) {
	for _, stall := range []string{"GET /api/providers", "GET /api/settings", "PUT /api/settings", "POST /api/providers"} {
		t.Run(stall, func(t *testing.T) {
			syncHome(t)
			f := startAlma(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method+" "+r.URL.Path == stall {
					w.(http.Flusher).Flush()
					io.Copy(io.Discard, r.Body)
					<-r.Context().Done()
					return
				}
				f.ServeHTTP(w, r)
			}))
			old, change := almaAPI, almaChangeClient
			almaAPI, almaChangeClient = srv.URL, &http.Client{Timeout: time.Second, Transport: change.Transport}
			t.Cleanup(func() {
				srv.Close()
				almaAPI, almaChangeClient = old, change
			})
			err := alma().Field("model").Set("magpie/relay/glm-4.6")
			if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errAlmaDown) ||
				!strings.Contains(err.Error(), stall) || strings.Contains(err.Error(), srv.URL) {
				t.Errorf("%s stalled: %v, want it named as slow", stall, err)
			}
			if writes := f.takeWrites(); stall == "GET /api/providers" && len(writes) != 0 {
				t.Errorf("wrote after a timed out list: %v", writes)
			}
		})
	}
}

// A list cut short even after a complete [] is neither safe to write
// from nor an answer the next look can keep.
func TestAlmaShortProviders(t *testing.T) {
	syncHome(t)
	f := &fakeAlma{providers: []map[string]any{{"id": "own"}}}
	var first syncatomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/api/providers" && !first.Swap(true) {
			w.Header().Set("Content-Length", "32")
			w.Write([]byte("[]"))
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	old, keep := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, time.Minute
	t.Cleanup(func() { almaAPI, almaReadFor = old, keep })
	err := alma().Field("model").Set("magpie/relay/glm-4.6")
	if writes := f.takeWrites(); err == nil || len(writes) > 0 {
		t.Errorf("short list: %v, wrote %v", err, writes)
	}
	if ps, err := almaProvidersSeen(); err != nil || len(ps) != 1 || ps[0].ID != "own" {
		t.Errorf("look after a short list: %v %v", ps, err)
	}
}

// Alma not running is no error for Sync, and no drift: it only can't be set.
func TestAlmaDown(t *testing.T) {
	syncHome(t)
	startAlma(t)
	a := alma()
	os.MkdirAll(a.Dir, 0o755)
	var ref string
	for _, o := range a.Field("model").Options(nil) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if err := a.Apply("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	srv := almaAPI
	almaAPI = "http://127.0.0.1:1"
	defer func() { almaAPI = srv }()
	if err := a.Sync(); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := a.Field("model").Get(); got != "magpie/"+ref {
		t.Fatalf("get while down: %q", got)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift while down: %+v", d)
	}
	if err := a.Field("model").Set("magpie/" + ref); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Fatalf("set while down: %v", err)
	}
	if len(a.Field("model").Options(nil)) == 0 {
		t.Fatal("magpie's models not offered while Alma is down")
	}
}

// Under test no Alma is reached unless a fake one is set up.
func TestAlmaNoneUnderTest(t *testing.T) {
	if almaAPI != "" {
		t.Fatalf("almaAPI under test: %q", almaAPI)
	}
}

// A look at what Alma is on reuses what Alma said a moment ago; a change
// sent to Alma, and what a change reads first, always ask it again.
func TestAlmaLook(t *testing.T) {
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			gets++
		}
		rw.Write([]byte(`{"chat":{"defaultModel":"own:gpt-4o"}}`))
	}))
	t.Cleanup(srv.Close)
	oldAPI, oldFor := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, time.Minute
	t.Cleanup(func() { almaAPI, almaReadFor = oldAPI, oldFor })

	for range 3 {
		if _, err := almaSettingsSeen(); err != nil {
			t.Fatal(err)
		}
	}
	if gets != 1 {
		t.Fatalf("three looks asked Alma %d times", gets)
	}
	if _, err := almaSettings(); err != nil || gets != 2 {
		t.Fatalf("a read before a change must ask Alma: %d, %v", gets, err)
	}
	if err := almaDo("PUT", "/api/settings", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	almaSettingsSeen()
	if gets != 3 {
		t.Fatalf("a look after a change must ask Alma again: %d", gets)
	}
}

// alma-server, Alma without a desktop, keeps its data in
// ~/.local/share/alma on Linux (its README; $XDG_DATA_HOME/alma, or
// ALMA_DATA_DIR) and answers on Alma's port: magpie finds it there, and its
// magpie provider gets Alma's key on the next Sync, so its requests read as
// Alma's rather than the AI SDK's (Lutra.x on Discord). A Mac's Alma is
// looked for where it was.
func TestAlmaServerKeyed(t *testing.T) {
	home := syncHome(t)
	t.Setenv("ALMA_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	old := almaOS
	t.Cleanup(func() { almaOS = old })
	almaOS = "linux"
	data := filepath.Join(home, ".local", "share", "alma")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	f := startAlma(t)
	f.providers = append(f.providers, map[string]any{"id": "mg", "name": "magpie", "type": "openai", "baseURL": gatewayV1(),
		"enabled": true, "apiKey": "magpie", "models": []any{}, "availableModels": []any{}})
	a := alma()
	if a.Dir != data {
		t.Fatalf("Alma's folder: %q, want alma-server's %q", a.Dir, data)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if p := f.provider("mg"); p["apiKey"] != "magpie-alma" {
		t.Fatalf("alma-server's magpie provider after Sync: %v", p)
	}

	// $XDG_DATA_HOME and ALMA_DATA_DIR, as alma-server reads them
	xdg := filepath.Join(home, "xdg")
	os.MkdirAll(filepath.Join(xdg, "alma"), 0o755)
	t.Setenv("XDG_DATA_HOME", xdg)
	if d := almaDir("linux"); d != filepath.Join(xdg, "alma") {
		t.Fatalf("with XDG_DATA_HOME: %q", d)
	}
	own := filepath.Join(home, "alma-data")
	os.MkdirAll(own, 0o755)
	t.Setenv("ALMA_DATA_DIR", own)
	if d := almaDir("linux"); d != own {
		t.Fatalf("with ALMA_DATA_DIR: %q", d)
	}
	// the desktop's folder first, and only it on a Mac or Windows
	cfg, _ := os.UserConfigDir()
	desk := filepath.Join(cfg, "alma")
	os.MkdirAll(desk, 0o755)
	if d := almaDir("linux"); d != desk {
		t.Fatalf("with the desktop's folder too: %q", d)
	}
	os.RemoveAll(desk)
	for _, goos := range []string{"darwin", "windows"} {
		if d := almaDir(goos); d != desk {
			t.Fatalf("%s: %q, want only the desktop's %q", goos, d, desk)
		}
	}
}

// Alma's requests say nothing of Alma (they go out as the AI SDK's), so its
// provider carries a key of Alma's: one wired before there was one gets it
// on the next Sync, with nothing else sent, and only once.
// Wiring Alma makes the model magpie draws with Alma's image generation
// model, listed on magpie's provider as one that makes images, when Alma
// has none picked (Sorghum on Discord); one the user picked is theirs.
func TestAlmaImageGen(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "img", Name: "Img", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	const drawn = "img/gpt-image-1"
	if d := gateway.Drawer(); d != drawn {
		t.Fatalf("magpie draws with %q", d)
	}
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	image := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return almaImage(f.settings)
	}
	setImage := func(v string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.settings["imageGen"] = map[string]any{"model": v, "aspectRatio": "16:9"}
	}
	// Alma's defaults: Auto
	setImage("")
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	for _, q := range f.providers {
		if q["name"] == "magpie" {
			p = q
		}
	}
	pid := p["id"].(string)
	if got := image(); got != pid+":"+drawn {
		t.Fatalf("image generation: %q, want %q", got, pid+":"+drawn)
	}
	if ig := f.settings["imageGen"].(map[string]any); ig["aspectRatio"] != "16:9" ||
		f.settings["chat"].(map[string]any)["defaultModel"] != pid+":relay/glm-4.6" || f.settings["memory"] == nil {
		t.Fatalf("settings: %v", f.settings)
	}
	listed := false
	for _, m := range p["availableModels"].([]any) {
		if o := m.(map[string]any); o["id"] == drawn {
			c, _ := o["capabilityOverrides"].(map[string]any)
			listed = c["imageOutput"] == true
		}
	}
	if ms := p["models"].([]any); !listed || ms[len(ms)-1] != drawn {
		t.Fatalf("magpie's models: %v %v", p["models"], p["availableModels"])
	}

	// the user's own pick, theirs or magpie's, stays: choosing a model
	// again or Sync leaves it
	for _, v := range []string{"own:gpt-image-1", pid + ":relay/glm-4.6"} {
		setImage(v)
		if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if got := image(); got != v {
			t.Fatalf("the user's %q became %q", v, got)
		}
	}
	// Auto, gone back to after magpie set it: Sync leaves it
	setImage("")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := image(); got != "" {
		t.Fatalf("Sync filled Auto with %q", got)
	}
	// a drawer magpie gave it before and offers no longer: Sync puts the
	// one it draws with now
	setImage(pid + ":old/gpt-image-0")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := image(); got != pid+":"+drawn {
		t.Fatalf("stale drawer: %q", got)
	}
	// back to Alma's own: its image generation goes back to Auto
	if err := a.Apply("model", ""); err != nil {
		t.Fatal(err)
	}
	if got := image(); got != "" || len(f.providers) != 1 {
		t.Fatalf("image generation %q, providers %v", got, f.providers)
	}
}

func TestAlmaKey(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.providers = append(f.providers, map[string]any{"id": "mg", "name": "magpie", "type": "openai", "baseURL": gatewayV1(),
		"enabled": true, "apiKey": "magpie", "models": []any{}, "availableModels": []any{}})
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if p := f.provider("mg"); p["apiKey"] != "magpie-alma" || p["baseURL"] != gatewayV1() {
		t.Fatalf("provider after Sync: %v", p)
	}
	if len(f.keys) != 1 || f.keys[0] != "magpie-alma" {
		t.Fatalf("keys sent: %v", f.keys)
	}
	f.takeWrites()
	f.keys = nil
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if len(f.keys) != 0 {
		t.Fatalf("key sent again: %v", f.keys)
	}
	// a key Alma keeps some other way is left be
	f.provider("mg")["apiKey"] = "encrypted"
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if len(f.keys) != 0 {
		t.Fatalf("encrypted key replaced: %v", f.keys)
	}
}

// aooo_han on X: Alma connected, then uninstalled, couldn't be turned off
// in magpie: it said to open Alma first. Uninstalled, turning it off
// forgets magpie's own record; installed and closed it still says to open
// it. Alma installed again with its data has magpie's provider taken out
// once it answers.
func TestAlmaOffUninstalled(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	a := alma()
	os.MkdirAll(a.Dir, 0o755)
	var ref string
	for _, o := range a.Field("model").Options(nil) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if err := a.Apply("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() {
		t.Fatal("not connected")
	}
	srv := almaAPI
	almaAPI = "http://127.0.0.1:1"
	defer func() { almaAPI = srv }()
	was := almaInstalled
	defer func() { almaInstalled = was }()

	// installed, only closed: it is opened to take magpie out
	almaInstalled = func() bool { return true }
	if err := a.Disconnect(); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Fatalf("installed: %v", err)
	}

	almaInstalled = func() bool { return false }
	if err := a.Disconnect(); err != nil {
		t.Fatalf("uninstalled: %v", err)
	}
	if a.Wired() {
		t.Fatal("still connected after turning it off")
	}
	if got := a.Field("model").Get(); got != "" {
		t.Fatalf("model after turning it off: %q", got)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift: %+v", d)
	}

	// installed again, its data kept: magpie comes out at the next sync
	almaAPI = srv
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	for _, p := range f.providers {
		if p["name"] == magpieID {
			t.Errorf("magpie's provider left in Alma: %v", p)
		}
	}
	def := f.settings["chat"].(map[string]any)["defaultModel"]
	f.mu.Unlock()
	if def != "" {
		t.Fatalf("default model left on magpie: %v", def)
	}
	if stashShared()[almaTakeOut] != "" {
		t.Fatal("take-out still pending")
	}
	if a.Wired() {
		t.Fatal("connected after Alma came back")
	}
	// and a sync after that leaves Alma alone
	f.mu.Lock()
	n := len(f.writes)
	f.mu.Unlock()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes) != n {
		t.Fatalf("second sync wrote: %v", f.writes[n:])
	}
}

// Alma is installed where its packages put it: Alma.app on a Mac.
func TestAlmaInstalledApp(t *testing.T) {
	apps := t.TempDir()
	wasF, wasS, wasOS := appFolders, spotlightApps, linuxAppOS
	appFolders = func() []string { return []string{apps} }
	spotlightApps = func(string) []string { return nil }
	linuxAppOS = "darwin"
	t.Cleanup(func() { appFolders, spotlightApps, linuxAppOS = wasF, wasS, wasOS })
	if almaApp.installed() {
		t.Fatal("installed with no Alma.app")
	}
	plist := filepath.Join(apps, "Alma.app", "Contents", "Info.plist")
	os.MkdirAll(filepath.Dir(plist), 0o755)
	os.WriteFile(plist, []byte(`<plist><dict><key>CFBundleIdentifier</key><string>com.yetone.alma</string>`+
		`<key>CFBundleShortVersionString</key><string>0.4.554</string></dict></plist>`), 0o644)
	if !almaApp.installed() {
		t.Fatal("Alma.app not found")
	}
}

// An app dragged to the Trash, as a Mac app is uninstalled, is still in
// Spotlight: it doesn't count as installed (aooo_han on X).
func TestInTrash(t *testing.T) {
	for p, want := range map[string]bool{
		"/Users/a/.Trash/Alma.app":         true,
		"/Volumes/X/.Trashes/501/Alma.app": true,
		"/Applications/Alma.app":           false,
		"/Users/a/Applications/Alma.app":   false,
		"/Users/a/Trash notes/Alma.app":    false,
	} {
		if got := inTrash(p); got != want {
			t.Errorf("inTrash(%q) = %v, want %v", p, got, want)
		}
	}
}

// almaPreset is Alma's own Magpie provider as its Providers page or quick
// setup makes it (provPredefBody in Alma's desktop-native), at this
// gateway, with the one model its quick setup turned on.
func almaPreset(enabled bool, ref string) map[string]any {
	return map[string]any{"id": "magpie", "name": "Magpie", "type": "custom", "apiFormat": "openai-chat", "icon": "magpie",
		"apiKey": "magpie-alma", "baseURL": gatewayV1(), "enabled": enabled, "models": []any{ref},
		"availableModels": []any{map[string]any{"id": ref, "name": ref}}}
}

// Alma's own Magpie and magpie's Alma agent are one setup (realLemonawa on
// X): magpie switched on with the preset set up in Alma first uses it, and
// adds no second; set up in Alma first, the agent reads as on; switched off,
// the preset stays as the user had it; and magpie's own provider takes the
// preset's id, so Alma doesn't offer the preset again beside it.
func TestAlmaOneMagpie(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fl := a.Field("model")
	var ref string
	for _, o := range fl.Options(a.Values()) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if ref == "" {
		t.Fatal("no magpie model offered")
	}

	t.Run("set up in Alma first", func(t *testing.T) {
		f.mu.Lock()
		f.providers = append(f.providers, almaPreset(true, ref))
		f.settings["chat"].(map[string]any)["defaultModel"] = "magpie:" + ref
		f.mu.Unlock()
		if !a.Wired() || fl.Get() != "magpie/"+ref || a.Check() != "" {
			t.Fatalf("Alma on its Magpie reads as off: wired %v, model %q, check %q", a.Wired(), fl.Get(), a.Check())
		}
		if err := a.Apply("model", "magpie/"+ref); err != nil {
			t.Fatal(err)
		}
		if len(f.providers) != 2 || f.provider("magpie") == nil {
			t.Fatalf("a second magpie in Alma: %v", f.providers)
		}
		f.takeWrites()
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if w := f.takeWrites(); slices.Contains(w, "DELETE /api/providers/magpie") {
			t.Fatalf("the user's own Magpie was removed: %v", w)
		}
		p := f.provider("magpie")
		if p == nil || p["name"] != "Magpie" || p["enabled"] != true {
			t.Fatalf("preset after off: %v", p)
		}
		if d := f.settings["chat"].(map[string]any)["defaultModel"]; d == "magpie:"+ref {
			t.Fatalf("still on magpie after off: %v", d)
		}
		// switched off: magpie keeps out of the user's provider
		p["models"] = []any{"few"}
		f.takeWrites()
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if w := f.takeWrites(); len(w) != 0 {
			t.Fatalf("sync after off wrote %v", w)
		}
	})

	t.Run("turned off in Alma", func(t *testing.T) {
		f.mu.Lock()
		f.provider("magpie")["enabled"] = false
		f.mu.Unlock()
		if err := a.Apply("model", "magpie/"+ref); err != nil {
			t.Fatal(err)
		}
		if p := f.provider("magpie"); p["enabled"] != true || len(f.providers) != 2 {
			t.Fatalf("providers: %v", f.providers)
		}
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if p := f.provider("magpie"); p == nil || p["enabled"] != false {
			t.Fatalf("the user's Magpie, off before, after magpie is off: %v", p)
		}
	})

	t.Run("none in Alma", func(t *testing.T) {
		f.mu.Lock()
		f.providers = f.providers[:1]
		f.mu.Unlock()
		if err := a.Apply("model", "magpie/"+ref); err != nil {
			t.Fatal(err)
		}
		p := f.provider("magpie")
		if len(f.providers) != 2 || p == nil || p["name"] != "magpie" || p["baseURL"] != gatewayV1() {
			t.Fatalf("magpie's provider not under the preset's id: %v", f.providers)
		}
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if len(f.providers) != 1 || f.providers[0]["id"] != "own" {
			t.Fatalf("magpie's own provider stays after off: %v", f.providers)
		}
	})

	t.Run("preset id taken elsewhere", func(t *testing.T) {
		other := almaPreset(true, ref)
		other["baseURL"] = "http://192.168.1.9:3425/v1"
		f.mu.Lock()
		f.providers = append(f.providers[:1], other)
		f.mu.Unlock()
		if err := a.Apply("model", "magpie/"+ref); err != nil {
			t.Fatal(err)
		}
		if len(f.providers) != 3 || other["baseURL"] != "http://192.168.1.9:3425/v1" {
			t.Fatalf("providers: %v", f.providers)
		}
	})
}

// A provider the user named magpie in Alma, at a magpie on a server, is
// theirs (Alex on Discord): this magpie neither takes it for its own nor
// tells drift when Alma's model is on it.
func TestAlmaMagpieOnAServer(t *testing.T) {
	syncHome(t)
	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	vps := map[string]any{"id": "vps", "name": magpieID, "type": "openai", "apiKey": "sk-vps",
		"baseURL": "https://magpie.example.com/v1", "enabled": true, "models": []any{"m"}}
	f.mu.Lock()
	f.providers = append(f.providers, vps)
	f.settings["chat"].(map[string]any)["defaultModel"] = "vps:m"
	f.mu.Unlock()
	if p := almaMagpie([]almaProvider{{ID: "vps", Name: magpieID, Type: "openai", BaseURL: "https://magpie.example.com/v1"}}); p != nil {
		t.Fatalf("a magpie on a server taken for this one: %+v", p)
	}
	if c := a.Check(); c != "" {
		t.Fatalf("Alma on the user's server magpie told as drift: %q", c)
	}
	if a.Wired() {
		t.Fatal("Alma on the user's server magpie reads as on this magpie")
	}
	// this magpie's own, named magpie at the gateway, is still found
	if p := almaMagpie([]almaProvider{{ID: "x", Name: magpieID, Type: "openai", BaseURL: gatewayV1()}}); p == nil {
		t.Fatal("magpie's own provider not found")
	}
	if p := almaMagpie([]almaProvider{{ID: "x", Name: magpieID, Type: "openai", BaseURL: "http://127.0.0.1:1/v1"}}); p == nil {
		t.Fatal("magpie's own provider at an old local port not found, to be pointed back")
	}
}

// 南京最清纯 on Discord: Alma's embedding model picker (Settings ›
// Memory) offered OpenAI's three names on magpie's provider, which magpie
// doesn't serve, and none of the Qwen (China) embedding models magpie
// does. Wired, magpie's provider lists each embedding model /v1/embeddings
// serves among its availableModels, said to embed, and none in its chat
// models; one unticked in its editor is left out; an embedding override
// the user set in Alma stays theirs; and switched off, an embedding model
// of magpie's picked in Alma goes back to Alma's own.
func TestAlmaEmbeddingModels(t *testing.T) {
	syncHome(t)
	// DashScope's compatible-mode /models with the reporter's ids
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"qwen3.7-max","object":"model"},`+
			`{"id":"text-embedding-v4","object":"model"},`+
			`{"id":"qwen3.7-text-embedding-flash","object":"model"}]}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "qw", Name: "Qwen (China)", Key: "k", Chat: up.URL + "/v1", Models: []string{"qwen3.7-max"},
		HiddenAPIModels: []string{"qwen3.7-text-embedding-flash"}}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("qw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	const embed, unticked = "qw/text-embedding-v4", "qw/qwen3.7-text-embedding-flash"

	f := startAlma(t)
	a := alma()
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("model", "magpie/qw/qwen3.7-max"); err != nil {
		t.Fatal(err)
	}
	mine := func() map[string]any {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, q := range f.providers {
			if q["name"] == "magpie" {
				return q
			}
		}
		t.Fatalf("no magpie in Alma: %v", f.providers)
		return nil
	}
	listed := func(id string) map[string]any {
		for _, m := range mine()["availableModels"].([]any) {
			if o := m.(map[string]any); o["id"] == id {
				return o
			}
		}
		return nil
	}
	p0 := mine()
	pid := p0["id"].(string)
	o := listed(embed)
	if c, _ := o["capabilityOverrides"].(map[string]any); o == nil || c["embedding"] != true || o["name"] == "" {
		t.Fatalf("%s on magpie's provider: %v (availableModels %v)", embed, o, p0["availableModels"])
	}
	if slices.Contains(p0["models"].([]any), any(embed)) {
		t.Fatalf("an embedding model among Alma's chat models: %v", p0["models"])
	}
	if o := listed(unticked); o != nil {
		t.Fatalf("an unticked embedding model listed: %v", o)
	}

	// the user said in Alma it doesn't embed: theirs, kept by a Sync
	o = listed(embed)
	f.mu.Lock()
	o["capabilityOverrides"] = map[string]any{"embedding": false}
	p0["models"] = []any{"few"} // so the Sync writes the list again
	f.mu.Unlock()
	f.takeWrites()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if w := f.takeWrites(); !slices.Contains(w, "PUT /api/providers/"+pid+"/models") {
		t.Fatalf("sync wrote %v", w)
	}
	if c, _ := listed(embed)["capabilityOverrides"].(map[string]any); c["embedding"] != false {
		t.Fatalf("the user's own embedding override written over: %v", listed(embed))
	}

	// picked for Alma's memory, then magpie switched off: back to Alma's
	// own, the rest of memory's settings as they were
	f.mu.Lock()
	f.settings["memory"].(map[string]any)["embeddingModel"] = pid + ":" + embed
	f.mu.Unlock()
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	mem := f.settings["memory"].(map[string]any)
	if mem["embeddingModel"] != "" || mem["enabled"] != true {
		t.Fatalf("memory after off: %v", mem)
	}

	// one of the user's own providers stays picked
	if err := a.Apply("model", "magpie/qw/qwen3.7-max"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	mem["embeddingModel"] = "own:text-embedding-3-small"
	f.settings["memory"] = mem
	f.mu.Unlock()
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v := f.settings["memory"].(map[string]any)["embeddingModel"]; v != "own:text-embedding-3-small" {
		t.Fatalf("the user's own embedding model after off: %v", v)
	}
}
