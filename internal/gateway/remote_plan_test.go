package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// The Routing page of a magpie whose group has another magpie in it draws
// that magpie's own group under its leaf (enocxzlw on X: "I'd like the
// diagram to show the routing behind the remote magpie too"). "office" is
// the other computer, reached over HTTP with a key of the gateway it
// shares: its group R has a provider of one key, one of two keys named
// for whose they are, and a group in it of its own routing. It is told
// as members and counts, never whose: no key's name, no key.
func TestRemoteMagpiePlanThere(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	for _, p := range []provider.Provider{
		{ID: "ra", Name: "RA", Key: "k-secret-a", Models: []string{"m"}, Chat: "http://127.0.0.1:9/v1"},
		{ID: "rk", Name: "RK", Routing: provider.Ordered, Key: "k-secret-b", KeyName: "bob@example.com", Keys: []provider.KeyAccount{{Name: "carol@example.com", Key: "k-secret-c"}}, Models: []string{"m"}, Chat: "http://127.0.0.1:9/v1"},
		{ID: "rs", Name: "RS", Key: "k-secret-d", Models: []string{"n"}, Chat: "http://127.0.0.1:9/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "S", Members: []string{"rs/n"}, Routing: provider.Rotate}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"ra/m", "rk/m", "group/s"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "office here", "held", "read only")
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

	raw, err := provider.RemotePlan(context.Background(), *office, "", "group/r", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"bob@example.com", "carol@example.com", "k-secret-", secrets[0]} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the plan told another machine %q: %s", secret, raw)
		}
	}
	var plan RemotePlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Name != "R" || plan.Routing != string(provider.Ordered) || len(plan.Subs) != 1 || plan.Subs[0].ID != "s" || plan.Subs[0].Routing != string(provider.Rotate) {
		t.Fatalf("the group there: %+v", plan)
	}
	want := []RemotePlanMember{
		{Provider: "ra", Name: "RA", Model: "m", Kind: "provider", N: 1, Ready: 1},
		{Provider: "rk", Name: "RK", Model: "m", Kind: "key", N: 2, Ready: 2},
		{Provider: "rs", Name: "RS", Model: "n", Kind: "provider", Via: []string{"s"}, N: 1, Ready: 1},
	}
	if len(plan.Members) != len(want) {
		t.Fatalf("members there: %+v", plan.Members)
	}
	for i, m := range plan.Members {
		w := want[i]
		if m.Provider != w.Provider || m.Name != w.Name || m.Model != w.Model || m.Kind != w.Kind || m.N != w.N || m.Ready != w.Ready || strings.Join(m.Via, ">") != strings.Join(w.Via, ">") {
			t.Errorf("member %d there: %+v, want %+v", i, m, w)
		}
	}
	// a model the group answers for is the group, as a request for it is
	if raw, err := provider.RemotePlan(context.Background(), *office, "", "r", false); err != nil || !strings.Contains(string(raw), `"name":"R"`) {
		t.Errorf("the group by its own model: %v %s", err, raw)
	}

	// another machine with a key: none is refused; a provider's model, a
	// group not there and one bound to other keys are no group at all; a
	// key held to models, or read-only, is told nothing of the accounts
	get := func(key, model string) (int, string) {
		t.Helper()
		r := httptest.NewRequest("GET", provider.RemotePlanPath+"?model="+model, nil)
		r.RemoteAddr = "192.168.1.9:5000"
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, _ := get("", "group/r"); code != http.StatusUnauthorized {
		t.Error("no key got", code)
	}
	if code, body := get(secrets[1], "group/r"); code != 200 {
		t.Fatalf("a key not held: %d %s", code, body)
	}
	for _, model := range []string{"ra/m", "group/nope", ""} {
		if code, body := get(secrets[1], model); code != http.StatusNotFound && code != http.StatusBadRequest {
			t.Errorf("%q: %d %s", model, code, body)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "Bound", Members: []string{"ra/m"}, Keys: []string{keys[0].ID}}); err != nil {
		t.Fatal(err)
	}
	if code, body := get(secrets[0], "group/bound"); code != 200 {
		t.Errorf("the key a group is bound to: %d %s", code, body)
	}
	if code, body := get(secrets[1], "group/bound"); code != http.StatusNotFound {
		t.Errorf("a group bound to another key: %d %s", code, body)
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"group/r"}}); err != nil {
		t.Fatal(err)
	}
	if code, body := get(secrets[1], "group/r"); code != http.StatusForbidden || !strings.Contains(body, provider.KeyHeldCode) {
		t.Errorf("a held key: %d %s", code, body)
	}
	if _, err := access.Update("access-key", access.Change{Key: keys[2].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if code, body := get(secrets[2], "group/r"); code != http.StatusForbidden {
		t.Errorf("a read-only key: %d %s", code, body)
	}
}

// A plan read is kept: the Routing page asks on every redraw, and the
// remote magpie is asked once a while, or again when asked fresh; a
// failed read is unknown, kept as one, and never an empty group.
func TestRemoteMagpiePlanKept(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	asked := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != provider.RemotePlanPath || r.Header.Get("Authorization") != "Bearer k-office" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("model") {
		case "group/r":
			w.Write([]byte(`{"id":"r","name":"R","routing":"ordered","members":[{"provider":"a","name":"A","model":"m","kind":"provider","n":1,"ready":1}]}`))
		case "group/old":
			// a magpie before plans answers its own page
			w.Write([]byte(`<!doctype html><title>magpie</title>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "k-office", Chat: strings.TrimPrefix(up.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	read := func(model string, fresh bool) error {
		t.Helper()
		raw, err := provider.RemotePlan(context.Background(), *office, "", model, fresh)
		if err == nil && !strings.Contains(string(raw), `"members"`) {
			t.Errorf("%s: a plan without members: %s", model, raw)
		}
		return err
	}
	for range 5 {
		if err := read("group/r", false); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Errorf("five reads asked the remote %d times, want once", asked)
	}
	// asked fresh just after: the read kept is new enough
	read("group/r", true)
	if asked != 1 {
		t.Errorf("a fresh read just after asked again: %d", asked)
	}
	for _, model := range []string{"group/old", "group/gone"} {
		for range 3 {
			if err := read(model, false); err == nil {
				t.Errorf("%s: a plan read where the remote has none", model)
			}
		}
	}
	if asked != 3 {
		t.Errorf("failed reads asked %d times in all, want once each", asked-1)
	}
}
