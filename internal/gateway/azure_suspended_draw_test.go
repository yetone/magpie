package gateway

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// canlee886 on X, again: the Azure providers serve GPT Image models, and a
// drawing never paused a suspended key. A drawing rested no key for
// anything and noted no answer, so an Azure resource that only draws had
// no answer on record and its 401 read as a bad key; every drawing asked
// it first, and the user turned the providers off by hand. A key a drawing
// answered, refused 401 once Azure disables its subscription, now rests
// suspended: the group's drawings go to the next member, Azure not asked,
// its deployments list is asked in the background, and it draws again as
// soon as Azure answers.
func TestAzureDrawingKeyRestsSuspendedTillItAnswers(t *testing.T) {
	fresh(t)
	var down atomic.Bool
	var lists, azDraws, bkDraws atomic.Int32
	img := `{"created":1,"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(pngBytes) + `"}]}`
	az := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.Header.Get("api-key") != "az-key" {
			t.Errorf("%s asked with api-key %q", r.URL.Path, r.Header.Get("api-key"))
		}
		draws := strings.HasSuffix(r.URL.Path, "/images/generations")
		if draws {
			azDraws.Add(1)
		} else {
			lists.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case down.Load():
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, azureDenied)
		case draws:
			io.WriteString(w, img)
		default:
			io.WriteString(w, `{"data":[{"id":"gpt-image-1","object":"model"}]}`)
		}
	}))
	t.Cleanup(az.Close)
	bk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/images/generations") {
			w.WriteHeader(404)
			return
		}
		bkDraws.Add(1)
		io.WriteString(w, img)
	}))
	t.Cleanup(bk.Close)
	for _, p := range []provider.Provider{
		{ID: "az", Name: "Azure", Preset: provider.AzurePreset, Key: "az-key", Chat: az.URL + "/openai/v1", Models: []string{"gpt-image-1"}},
		{ID: "bk", Name: "Backup", Key: "bk-key", Chat: bk.URL + "/v1", Models: []string{"gpt-image-1"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "Canvas", Members: []string{"az/gpt-image-1", "bk/gpt-image-1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	steps, was := restProbeSteps, listForProbe
	restProbeSteps = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond}
	listForProbe = func(ctx context.Context, p provider.Provider) error { _, err := p.List(ctx); return err }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.keepProbingRests(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done; restProbeSteps, listForProbe = steps, was })
	untilState(t, "the loop to start", func() bool {
		restProbes.Lock()
		defer restProbes.Unlock()
		return restProbes.asking[s]
	})
	draw := func() {
		t.Helper()
		if code, raw := postJSON(t, s, "/v1/images/generations", `{"model":"group/canvas","prompt":"a magpie","n":1}`); code != 200 {
			t.Fatalf("draw: %d %s", code, raw)
		}
	}

	draw()
	if azDraws.Load() != 1 || bkDraws.Load() != 0 {
		t.Fatalf("a working Azure key: az %d, bk %d", azDraws.Load(), bkDraws.Load())
	}
	down.Store(true) // the credit spent: Azure disables the subscription
	draw()           // drawn by the backup
	rs := restsUnder("az")
	if len(rs) != 1 {
		t.Fatalf("rests %+v, want the key's one: a drawing that answered is no answer on record", rs)
	}
	if r := rs[0]; r.Why != failSuspended || r.By != "suspended" || !r.Probed || r.Status != http.StatusUnauthorized {
		t.Fatalf("a key a drawing answered, refused 401, rests %+v: not suspended and asked in the background", r)
	}
	untilState(t, "the probe to ask while disabled", func() bool { return lists.Load() >= 2 })
	draw()
	if azDraws.Load() != 2 || bkDraws.Load() != 2 || len(restsUnder("az")) != 1 {
		t.Fatalf("while Azure refused its list: az asked %d times, bk %d, rests %+v", azDraws.Load(), bkDraws.Load(), restsUnder("az"))
	}
	down.Store(false) // the credit renewed: Azure enables it again
	untilState(t, "the rest to be lifted", func() bool { return len(restsUnder("az")) == 0 })
	draw()
	if azDraws.Load() != 3 || bkDraws.Load() != 2 {
		t.Fatalf("back, Azure drew %d times and the backup %d, want 3 and 2", azDraws.Load(), bkDraws.Load())
	}
}

// A drawing a key answers ends its suspended rest, and only that: a rest
// a chat gave it for its rate stays, as the drawing says nothing of its
// text.
func TestDrawingLiftsOnlyASuspendedRest(t *testing.T) {
	fresh(t)
	was := lastServedFor
	t.Cleanup(func() { lastServedFor = was })
	s := probing(t, func(context.Context, provider.Provider) error { return context.DeadlineExceeded })
	c := probeKey(t, "sus-draw")
	c.p = provider.Provider{ID: "sus-draw", Preset: provider.AzurePreset, Key: "k", Chat: "https://r.openai.azure.com/openai/v1"}
	lastServedFor = func() map[string]time.Time { return map[string]time.Time{provider.ServedID(c.p): time.Now()} }

	s.restSuspendedSide(&c, http.StatusUnauthorized, azureDenied)
	if r, ok := restOf(c.restKey()); !ok || r.Why != failSuspended || !r.Probed {
		t.Fatalf("a drawing's 401 rests %+v %v, want suspended", r, ok)
	}
	servedSideKey(&c)
	if r, ok := restOf(c.restKey()); ok {
		t.Fatalf("drawn on, the key still rests %+v", r)
	}
	// the probe lets go of it on its next turn, its rest gone
	untilState(t, "the probe to let go of the key drawn on", func() bool { return !probeQueued(c.restKey()) })

	r := s.restAfter(&c, http.StatusTooManyRequests, http.Header{"Retry-After": {"600"}}, []byte(`{"error":{"message":"Rate limit exceeded"}}`))
	if r.Why == failSuspended || r.Until.Before(time.Now()) {
		t.Fatalf("a 429 rests %+v", r)
	}
	servedSideKey(&c)
	if got, ok := restOf(c.restKey()); !ok || got.Why != r.Why {
		t.Fatalf("a drawing lifted a rate rest: %+v %v", got, ok)
	}
	clearRest(c.restKey())

	// a drawing's other refusals on the key rest it as they did: nothing
	for _, st := range []int{http.StatusForbidden, http.StatusBadRequest, http.StatusInternalServerError} {
		s.restSuspendedSide(&c, st, azureDenied)
		if r, ok := restOf(c.restKey()); ok {
			t.Fatalf("a drawing's %d rests %+v", st, r)
		}
	}
	// nor one sent to a key the user turned off
	off := c
	off.off = true
	s.restSuspendedSide(&off, http.StatusUnauthorized, azureDenied)
	if r, ok := restOf(c.restKey()); ok {
		t.Fatalf("a key turned off rests %+v", r)
	}
}
