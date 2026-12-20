package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// The Routing page of a magpie that asked another (a Remote magpie) shows
// what that magpie did with the request (enocxzlw on X): the member that
// answered there, and its own route, read from it by the id its reply
// named, with the key the request went with. Here one gateway is both
// computers', as in TestRemoteMagpieOffersItsTiers: "office" is it, reached
// over HTTP with a shared gateway key, and its routing group R falls over
// from a rate-limited member to the next.
func TestRemoteMagpieRouteThere(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "Bearer k-limited" {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		io.WriteString(w, `{"id":"ok","model":"m","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	for _, p := range []provider.Provider{
		{ID: "ra", Name: "RA", Key: "k-limited", Models: []string{"m"}, Chat: up.URL + "/v1"},
		{ID: "rc", Name: "RC", Key: "k-ok", Models: []string{"m"}, Chat: up.URL + "/v1"},
		{ID: "rk", Name: "RK", Routing: provider.Ordered, Key: "k-limited", KeyName: "bob@example.com", Keys: []provider.KeyAccount{{Name: "carol@example.com", Key: "k-ok"}}, Models: []string{"m"}, Chat: up.URL + "/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"ra/m", "rc/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "office here", "someone else")
	s := New()
	h := lanGuard(s.Handler())
	remote := httptest.NewServer(h)
	t.Cleanup(remote.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: secrets[0], Chat: strings.TrimPrefix(remote.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	// the agent asks this magpie for one of office's models: the route
	// here, and the one there its try names
	asked := func(model string) (here, there *Route) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+TokenFor("opencode"))
		req.RemoteAddr = "127.0.0.1:5000"
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", model, rec.Code, rec.Body)
		}
		if got := rec.Header().Get(routeHeader); got != "" {
			t.Errorf("the agent was told the route %q: only another magpie is", got)
		}
		routes := s.Trace(context.Background(), 0, 0).Routes
		for i := range routes {
			if r := routes[i]; r.Provider == "office" && len(r.Tries) > 0 && (here == nil || r.ID > here.ID) {
				here = &routes[i]
			}
		}
		if here == nil {
			t.Fatal("no route here in the trace")
		}
		tr := here.Tries[len(here.Tries)-1]
		if tr.Remote == nil || tr.Remote.Key != provider.KeyID(secrets[0]) {
			t.Fatalf("%s: the try's remote: %+v; want the key %s", model, tr.Remote, provider.KeyID(secrets[0]))
		}
		for i := range routes {
			if routes[i].ID == tr.Remote.Route {
				there = &routes[i]
			}
		}
		if there == nil {
			t.Fatalf("%s: the try names route %d, not in the trace", model, tr.Remote.Route)
		}
		return here, there
	}
	// the Routing page reads that route from office, with the try's key
	ask := func(here *Route) map[string]any {
		t.Helper()
		x := here.Tries[len(here.Tries)-1].Remote
		raw, err := provider.AskRemoteRoute(context.Background(), *office, x.Key, x.Route, here.Time)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	triesOf := func(got map[string]any) (first, second map[string]any) {
		t.Helper()
		tries, _ := got["tries"].([]any)
		if len(tries) != 2 {
			t.Fatalf("tries there: %v", got["tries"])
		}
		return tries[0].(map[string]any), tries[1].(map[string]any)
	}

	// office's group R falls over from its rate-limited member to the next
	here, there := asked("office/group/r")
	if x := here.Tries[len(here.Tries)-1].Remote; x.Model != "rc/m" {
		t.Errorf("the member there: %q, want rc/m", x.Model)
	}
	got := ask(here)
	if got["group_name"] != "R" || got["routing"] != string(provider.Ordered) || got["model"] != "rc/m" {
		t.Fatalf("the route there: %v", got)
	}
	first, second := triesOf(got)
	if first["model"] != "ra/m" || first["status"] != float64(429) || first["fail"] != "rate" || first["name"] != "RA" {
		t.Errorf("first try there: %v", first)
	}
	if second["model"] != "rc/m" || second["status"] != float64(200) || second["name"] != "RC" || second["kind"] != "provider" || second["who"] != nil {
		t.Errorf("second try there: %v", second)
	}
	// and a provider of two keys there, from its first to its second:
	// each key named, as the key's own Usage page names it
	hereK, thereK := asked("office/rk/m")
	got = ask(hereK)
	if got["group_name"] != nil || got["routing"] != string(provider.Ordered) {
		t.Fatalf("the route there: %v", got)
	}
	first, second = triesOf(got)
	if first["who"] != "bob@example.com" || first["kind"] != "key" || first["status"] != float64(429) || second["who"] != "carol@example.com" || second["status"] != float64(200) {
		t.Errorf("tries there: %v, %v", first, second)
	}

	// another machine with a key: a key held to models is told only its
	// own requests' routes, and no account; one not held, any route
	get := func(key string, rid int64) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest("GET", "/v1/magpie/route?id="+strconv.FormatInt(rid, 10), nil)
		r.RemoteAddr = "192.168.1.9:5000"
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := get("", there.ID); code != http.StatusUnauthorized {
		t.Fatal("no key got", code)
	}
	if code, out := get(secrets[1], there.ID); code != 200 || out["route"] == nil {
		t.Fatalf("another key, not held: %d %v", code, out)
	}
	for _, k := range keys {
		if _, err := access.Update("models-key", access.Change{Key: k.ID, Models: []string{"ra/*", "rc/*", "rk/*"}}); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := get(secrets[1], thereK.ID); code != http.StatusNotFound {
		t.Fatalf("a held key was told another key's route: %d %v", code, out)
	}
	held := ask(hereK)
	for _, x := range held["tries"].([]any) {
		if w := x.(map[string]any)["who"]; w != nil {
			t.Errorf("a held key was told the account %v", w)
		}
	}
	if code, _ := get(secrets[0], 1<<62); code != http.StatusNotFound {
		t.Error("an unknown route got", code)
	}
	if code, _ := get(secrets[0], 0); code != http.StatusBadRequest {
		t.Error("no route id got", code)
	}
}

// A reply tells its route only to another magpie: an agent's request,
// shared or not, never hears this magpie's route ids (routingUntold).
func TestRouteHeaderOnlyToMagpie(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"ok","model":"m","choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ra", Name: "RA", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	for _, ua := range []string{"", "opencode/1.0", "magpie/0.1.1"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"ra/m","messages":[{"role":"user","content":"hi"}]}`))
		req.RemoteAddr = "127.0.0.1:5000"
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", ua, rec.Code, rec.Body)
		}
		got := rec.Header().Get(routeHeader)
		if id, err := strconv.ParseInt(got, 10, 64); strings.HasPrefix(ua, "magpie/") != (err == nil && id > 0) {
			t.Errorf("User-Agent %q was told the route %q", ua, got)
		}
	}
}

// A Remote magpie before route ids names the member it answered with
// alone: the try keeps it, with no route to read.
func TestRemoteMagpieRouteOlder(t *testing.T) {
	fresh(t)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"list","data":[{"id":"rb/m","object":"model"}]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set(modelHeader, "rb/m")
		io.WriteString(w, `{"id":"ok","model":"m","choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	t.Cleanup(old.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-office", Chat: strings.TrimPrefix(old.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := New()
	r := postFrom(t, s, "opencode", "/v1/chat/completions", `{"model":"office/rb/m","messages":[{"role":"user","content":"hi"}]}`)
	if len(r.Tries) == 0 {
		t.Fatal("no try")
	}
	if x := r.Tries[len(r.Tries)-1].Remote; x == nil || x.Model != "rb/m" || x.Route != 0 || x.Key != "" {
		t.Fatalf("the try's remote: %+v; want rb/m with no route", x)
	}
	if _, err := provider.AskRemoteRoute(context.Background(), *office, provider.KeyID("sk-office"), 7, time.Now()); err == nil {
		t.Error("an older magpie's route read as one")
	}
}
