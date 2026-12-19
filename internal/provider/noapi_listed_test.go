package provider

import (
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// NoAPIListed, given the ListedAPIs the Providers page has read already,
// says what NoAPIFor says for every model: one listed on an API the
// provider has a URL for, one listed on none, one the list says nothing
// of, and one the user set to be asked on an API, the provider's or not.
func TestNoAPIListedIsNoAPIFor(t *testing.T) {
	oneHome(t)
	two := Provider{ID: "relay", Name: "Relay", Key: "sk-x", Chat: "http://127.0.0.1:1/v1", Responses: "http://127.0.0.1:1/v1"}
	one := Provider{ID: "chatonly", Name: "Chat only", Key: "sk-x", Chat: "http://127.0.0.1:1/v1"}
	var ms []catalog.Model
	for i, apis := range [][]string{{"chat"}, {"anthropic"}, nil, {"responses"}, {"anthropic", "chat"}} {
		ms = append(ms, catalog.Model{ID: fmt.Sprintf("m%d", i), APIs: apis})
	}
	for _, p := range []Provider{two, one} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, p.Chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	two.modelAPIs = map[string]Protocol{"m1": Responses, "m3": Chat}
	one.modelAPIs = map[string]Protocol{"m0": Anthropic}
	none := 0
	for _, p := range []Provider{two, one} {
		f := p.NoAPIListed()
		for _, m := range ms {
			want := p.NoAPIFor(m.ID)
			if got := f(m.ID, p.ListedAPIs(m.ID)); got != want {
				t.Errorf("%s %s: NoAPIListed %v, NoAPIFor %v", p.ID, m.ID, got, want)
			}
			if want {
				none++
			}
		}
	}
	// the cases are not all one answer
	if none == 0 || none == 2*len(ms) {
		t.Fatalf("%d of %d models have no API: the cases don't tell", none, 2*len(ms))
	}
}
