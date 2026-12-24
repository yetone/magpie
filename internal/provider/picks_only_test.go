package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// changingRelay is a relay of the user's own whose model list changes from
// one read to the next: list says what it lists now, and refetch reads it
// as the gateway does by itself (KeepListsFresh).
func changingRelay(t *testing.T, first ...string) (list func(ids ...string), refetch func()) {
	t.Helper()
	oneHome(t)
	now := make(chan []string, 1)
	now <- first
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		ids := <-now
		now <- ids
		data := []map[string]string{}
		for _, id := range ids {
			data = append(data, map[string]string{"id": id, "object": "model"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}))
	t.Cleanup(srv.Close)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	refetch = func() {
		t.Helper()
		p, err := Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := p.Refetch(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	refetch()
	return func(ids ...string) {
		t.Helper()
		<-now
		now <- ids
		refetch()
	}, refetch
}

// pickRelay saves the relay's picks as its editor's Save does.
func pickRelay(t *testing.T, ids ...string) {
	t.Helper()
	p, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = ids
	if err := SavePicks(*p); err != nil {
		t.Fatal(err)
	}
}

func relayServes(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := servedIDs(t, "relay"); !slices.Equal(got, want) {
		t.Fatalf("%s: serves %v, want %v", when, got, want)
	}
}

// 33333 on Discord: a relay lists glm-6.3 alone for a while and then a lot
// of others, and the others were served though glm-6.3 was the one model
// picked. What the user left out was judged by the list as it is now: with
// none of the models left unpicked in it, the picks read as every model
// listed, and everything the relay listed since came beside them.
func TestOnlyPickStaysAloneWhenListChanges(t *testing.T) {
	list, _ := changingRelay(t, "glm-6.3", "glm-5.1", "kimi-k3")
	pickRelay(t, "glm-6.3")
	relayServes(t, "picked", "glm-6.3")
	list("glm-6.3", "qwen-4", "deepseek-v5")
	relayServes(t, "the ones left out gone, others listed", "glm-6.3")
	list("glm-6.3", "glm-5.1", "qwen-4")
	relayServes(t, "one left out back", "glm-6.3")
}

// The same with the pick made while glm-6.3 was all the relay listed: its
// editor has no Select all for a list of one, so the tick says "this one",
// not "every model".
func TestOnlyPickOfAListOfOneStaysAlone(t *testing.T) {
	list, _ := changingRelay(t, "glm-6.3")
	pickRelay(t, "glm-6.3")
	list("glm-6.3", "qwen-4", "deepseek-v5")
	relayServes(t, "others listed since", "glm-6.3")
}

// Every model picked of a longer list still takes those listed since.
func TestEveryRelayModelPickedTakesNewOnes(t *testing.T) {
	list, _ := changingRelay(t, "glm-6.3", "glm-5.1")
	pickRelay(t, "glm-6.3", "glm-5.1")
	list("glm-6.3", "glm-5.1", "qwen-4")
	relayServes(t, "every one picked", "qwen-4", "glm-6.3", "glm-5.1")
}

// The editor saved for something else, a rename, while the list is short:
// the models the user had left out aren't forgotten, and stay out when the
// relay lists them again.
func TestSaveOnAShortListKeepsWhatWasLeftOut(t *testing.T) {
	list, _ := changingRelay(t, "glm-6.3", "glm-5.1", "kimi-k3", "qwen-4")
	pickRelay(t, "glm-6.3", "qwen-4")
	list("glm-6.3", "qwen-4")
	pickRelay(t, "glm-6.3", "qwen-4")
	list("glm-6.3", "glm-5.1", "kimi-k3", "qwen-4")
	relayServes(t, "the whole list back", "glm-6.3", "qwen-4")
	p, _ := Find("relay")
	if got := p.Picks(); !slices.Equal(got, []string{"glm-6.3", "qwen-4"}) {
		t.Fatalf("the editor's picks: %v", got)
	}
}

// The one pick gone from the relay's list: nothing is served in its place
// for as long as a relay may take to list it again, not the whole list
// after an hour; the pick is said to be away, asked for often, and served
// again once listed. One gone for a week is taken as gone for good
// (TestPicksGoneForGoodServeTheList has a plugin's, waited an hour).
func TestOnlyPickAwayServesNothingElse(t *testing.T) {
	list, refetch := changingRelay(t, "glm-6.3", "glm-5.1")
	pickRelay(t, "glm-6.3")
	list("glm-5.1", "qwen-4")
	relayServes(t, "just gone")
	p, _ := Find("relay")
	if got := p.PicksAway(); !slices.Equal(got, []string{"glm-6.3"}) {
		t.Fatalf("away: %v", got)
	}
	if got := p.RefreshInterval(); got != 30*time.Minute {
		t.Fatalf("asked every %v while its only pick is away", got)
	}
	away := func(since time.Duration) {
		t.Helper()
		f, err := read()
		if err != nil {
			t.Fatal(err)
		}
		for i := range f.Providers {
			f.Providers[i].DelistedAt = time.Now().Add(-since)
		}
		if err := store(f); err != nil {
			t.Fatal(err)
		}
	}
	away(5 * time.Hour)
	relayServes(t, "gone for five hours")
	refetch()
	relayServes(t, "and listed without it once more")
	// a rename, saved by an editor that shows no picks
	p, _ = Find("relay")
	p.Name, p.Delisted, p.DelistedAt = "Renamed", nil, time.Time{}
	if err := SavePicks(*p); err != nil {
		t.Fatal(err)
	}
	relayServes(t, "renamed while away")
	list("glm-5.1", "glm-6.3", "qwen-4")
	relayServes(t, "listed again", "glm-6.3")
	if p, _ = Find("relay"); len(p.PicksAway()) != 0 || p.RefreshInterval() != 6*time.Hour {
		t.Fatalf("back: away %v, asked every %v", p.PicksAway(), p.RefreshInterval())
	}
	list("glm-5.1", "qwen-4")
	away(8 * 24 * time.Hour)
	relayServes(t, "gone for over a week", "glm-5.1", "qwen-4")
	if p, _ = Find("relay"); len(p.PicksAway()) != 0 {
		t.Fatalf("still said to be away: %v", p.PicksAway())
	}
}

// Asked for in so many words, the vendor's list, Best in family or another
// pick is served at once, the pick away or not.
func TestVendorsListWhilePickAway(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(p *Provider)
		want []string
	}{
		{"the vendor's list", func(p *Provider) { p.DropAway() }, []string{"glm-5.1", "qwen-4"}},
		{"best in family", func(p *Provider) { p.BestInFamily = true }, []string{"glm-5.1", "qwen-4"}},
		{"another pick", func(p *Provider) { p.Models = []string{"qwen-4"} }, []string{"qwen-4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list, _ := changingRelay(t, "glm-6.3", "glm-5.1")
			pickRelay(t, "glm-6.3")
			list("glm-5.1", "qwen-4")
			relayServes(t, "away")
			p, err := Find("relay")
			if err != nil {
				t.Fatal(err)
			}
			tc.do(p)
			if err := SavePicks(*p); err != nil {
				t.Fatal(err)
			}
			relayServes(t, tc.name, tc.want...)
		})
	}
}
