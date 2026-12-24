package gui

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

func syncHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
}

// listVendor is a provider whose fake vendor lists "<id>-old", and
// "<id>-new" too from launch on.
type listVendor struct {
	id     string
	asked  atomic.Int32
	launch atomic.Bool
	down   atomic.Bool // answers 500
	stuck  atomic.Bool // takes the request and says nothing
}

func addListVendor(t *testing.T, id, name string) *listVendor {
	t.Helper()
	v := &listVendor{id: id}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.asked.Add(1)
		switch {
		case v.stuck.Load():
			<-r.Context().Done()
		case v.down.Load():
			http.Error(w, "down", http.StatusInternalServerError)
		case v.launch.Load():
			fmt.Fprintf(w, `{"data":[{"id":"%s-old"},{"id":"%s-new"}]}`, id, id)
		default:
			fmt.Fprintf(w, `{"data":[{"id":"%s-old"}]}`, id)
		}
	}))
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: id, Name: name, Chat: srv.URL + "/v1", Key: "sk-" + id}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	v.asked.Store(0)
	return v
}

// lists are the ids the provider's list has now.
func (v *listVendor) lists() []string {
	ms, _, _ := catalog.Live(v.id)
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	slices.Sort(out)
	return out
}

// pressRefresh is the press of the round refresh button on Providers.
func pressRefresh(t *testing.T) (code int, body string, unread []string) {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/sync", strings.NewReader("{}")))
	var s struct {
		Unread []string `json:"unread"`
	}
	json.Unmarshal(rec.Body.Bytes(), &s)
	return rec.Code, rec.Body.String(), s.Unread
}

// The refresh button with no models.dev (linxiazhixi, #7026: it updated
// none of the providers, while each one's own Fetch models did): every
// provider's list is read all the same, and the answer says models.dev's
// part alone wasn't.
func TestRefreshButtonWithoutModelsDev(t *testing.T) {
	// takes the connection and says nothing, till the test is over
	quiet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(quiet.Close)
	noDNS := func(t *testing.T) string {
		was := http.DefaultClient.Transport
		http.DefaultClient.Transport = noSuchHost("models.dev")
		t.Cleanup(func() { http.DefaultClient.Transport = was })
		return "https://models.dev/api.json"
	}
	for _, c := range []struct {
		name string
		url  func(t *testing.T) string
	}{
		{"refused", func(t *testing.T) string { return "http://" + testenv.DeadAddr(t) + "/api.json" }},
		{"no such host", noDNS},
		{"says nothing", func(*testing.T) string { return quiet.URL + "/api.json" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			syncHome(t)
			vs := []*listVendor{addListVendor(t, "one", "One"), addListVendor(t, "two", "Two"), addListVendor(t, "three", "Three")}
			for _, v := range vs {
				v.launch.Store(true)
			}
			t.Cleanup(catalog.KeepFreshForTest(c.url(t)))
			t.Cleanup(provider.RefreshTimesForTest(4*time.Second, 200*time.Millisecond, 3*time.Second))
			code, body, unread := pressRefresh(t)
			for _, v := range vs {
				if got, want := v.lists(), []string{v.id + "-new", v.id + "-old"}; !slices.Equal(got, want) {
					t.Errorf("%s lists %v after the refresh, want %v (asked %d times)", v.id, got, want, v.asked.Load())
				}
			}
			if code != 200 || !slices.Equal(unread, []string{"models.dev"}) {
				t.Errorf("answered %d, not read %v, want 200 and models.dev alone: %.200s", code, unread, body)
			}
		})
	}
}

// noSuchHost answers a request to host as a resolver that doesn't know
// it, and sends every other as usual.
type noSuchHost string

func (h noSuchHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() == string(h) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: string(h), IsNotFound: true}}
	}
	return http.DefaultTransport.RoundTrip(r)
}

// catalogServer is a models.dev that answers.
func catalogServer(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"openai":{"id":"openai","name":"OpenAI","models":{"gpt-6":{"id":"gpt-6","name":"GPT-6"}}}}`)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(catalog.KeepFreshForTest(srv.URL + "/api.json"))
}

// Providers that never answer don't take the turn of the ones after them,
// and the answer names each list that wasn't read; it keeps the one it
// had. Every list read, it names none.
func TestRefreshButtonNamesTheListsNotRead(t *testing.T) {
	syncHome(t)
	catalogServer(t)
	var stuck []*listVendor
	for _, n := range []string{"A", "B", "C", "D"} {
		stuck = append(stuck, addListVendor(t, "a-"+strings.ToLower(n), "Stuck "+n))
	}
	down, last := addListVendor(t, "down", "Down"), addListVendor(t, "last", "Last")
	for _, v := range append([]*listVendor{down, last}, stuck...) {
		v.launch.Store(true)
	}
	restore := provider.RefreshTimesForTest(30*time.Second, 10*time.Second, 500*time.Millisecond)
	t.Cleanup(func() { restore() })
	down.down.Store(true)
	for _, v := range stuck {
		v.stuck.Store(true)
	}
	code, body, unread := pressRefresh(t)
	if got := last.lists(); !slices.Equal(got, []string{"last-new", "last-old"}) {
		t.Errorf("the last provider lists %v (asked %d times), want its new model too", got, last.asked.Load())
	}
	if want := []string{"Stuck A", "Stuck B", "Stuck C", "Stuck D", "Down"}; code != 200 || !slices.Equal(unread, want) {
		t.Errorf("answered %d, not read %v, want 200 and %v: %.200s", code, unread, want, body)
	}
	for _, v := range append([]*listVendor{down}, stuck...) {
		if got := v.lists(); !slices.Equal(got, []string{v.id + "-old"}) {
			t.Errorf("%s, not read, lists %v, want the list it had", v.id, got)
		}
	}
	restore()
	restore = provider.RefreshTimesForTest(30*time.Second, 10*time.Second, 10*time.Second)
	down.down.Store(false)
	for _, v := range stuck {
		v.stuck.Store(false)
	}
	if code, body, unread := pressRefresh(t); code != 200 || len(unread) > 0 || strings.Contains(body, `"unread"`) {
		t.Errorf("every list read: answered %d, not read %v", code, unread)
	}
	if got := down.lists(); !slices.Equal(got, []string{"down-new", "down-old"}) {
		t.Errorf("Down, back, lists %v", got)
	}
}

// Nothing read at all, as with no network: the button fails with why, as
// it did.
func TestRefreshButtonWithNothingRead(t *testing.T) {
	syncHome(t)
	v := addListVendor(t, "one", "One")
	v.down.Store(true)
	t.Cleanup(catalog.KeepFreshForTest("http://" + testenv.DeadAddr(t) + "/api.json"))
	if code, body, _ := pressRefresh(t); code == 200 || !strings.Contains(body, "/api.json") {
		t.Errorf("answered %d %.300s, want an error that says models.dev's", code, body)
	}
	if got := v.lists(); !slices.Equal(got, []string{"one-old"}) {
		t.Errorf("one lists %v, want the list it had", got)
	}
}

// A provider of several keys is read when each of them is (#9997): with
// some refused, the refresh button names it with how many weren't, apart
// from the providers not read at all, and so does its editor's Fetch
// models.
func TestRefreshButtonCountsTheKeysNotRead(t *testing.T) {
	syncHome(t)
	catalogServer(t)
	var refuse atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse.Load() && r.Header.Get("Authorization") != "Bearer sk-b" {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		io.WriteString(w, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
	}))
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: "nv", Name: "NVIDIA", Chat: srv.URL + "/v1", Key: "sk-a", Keys: []provider.KeyAccount{{Key: "sk-b"}, {Key: "sk-c"}}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	down := addListVendor(t, "down", "Down")
	down.down.Store(true)
	type answer struct {
		Partly []struct {
			Name         string
			Unread, Keys int
		}
		Count, Unread, Keys int
	}
	press := func() (a answer, unread []string) {
		t.Helper()
		code, body, unread := pressRefresh(t)
		json.Unmarshal([]byte(body), &a)
		if code != 200 {
			t.Fatalf("answered %d %.300s", code, body)
		}
		return a, unread
	}
	fetch := func() (a answer) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/provider/models", strings.NewReader(`{"id":"nv"}`)))
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || rec.Code != 200 {
			t.Fatalf("answered %d %.300s: %v", rec.Code, rec.Body, err)
		}
		return a
	}
	if a, unread := press(); len(a.Partly) != 0 || !slices.Equal(unread, []string{"Down"}) {
		t.Errorf("every key read: told %+v, not read %v", a.Partly, unread)
	}
	if a := fetch(); a.Count != 2 || a.Unread != 0 {
		t.Errorf("every key read: Fetch models told %+v", a)
	}
	refuse.Store(true)
	if a, unread := press(); len(a.Partly) != 1 || a.Partly[0].Name != "NVIDIA" || a.Partly[0].Unread != 2 || a.Partly[0].Keys != 3 || !slices.Equal(unread, []string{"Down"}) {
		t.Errorf("two of three keys refused: told %+v, not read %v", a.Partly, unread)
	}
	if a := fetch(); a.Count != 2 || a.Unread != 2 || a.Keys != 3 {
		t.Errorf("two of three keys refused: Fetch models told %+v", a)
	}
}
