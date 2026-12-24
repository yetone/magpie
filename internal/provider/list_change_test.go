package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// `magpie sync` refreshes every list and says each one's count; a list
// that changed says how, as Fetch models does (chen on Discord): nothing
// on a first fetch, then what the vendor added and dropped since the list
// before.
func TestRefreshListsSaysHowEachListChanged(t *testing.T) {
	prefillHome(t)
	var mu sync.Mutex
	ids := []string{"a1", "a2"}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		var b []string
		for _, id := range ids {
			b = append(b, `{"id":"`+id+`"}`)
		}
		mu.Unlock()
		_, _ = rw.Write([]byte(`{"data":[` + strings.Join(b, ",") + `]}`))
	}))
	t.Cleanup(srv.Close)
	if err := Save(Provider{ID: "here", Name: "Here", Chat: srv.URL + "/v1", Key: "sk-here"}); err != nil {
		t.Fatal(err)
	}
	refresh := func(list ...string) Listed {
		t.Helper()
		mu.Lock()
		ids = list
		mu.Unlock()
		got := RefreshLists(context.Background())
		if len(got) != 1 || got[0].ID != "here" || got[0].Err != nil {
			t.Fatalf("RefreshLists = %+v", got)
		}
		return got[0]
	}
	if l := refresh("a1", "a2"); l.Change != nil {
		t.Fatalf("first fetch: change %+v, want none", l.Change)
	}
	if l := refresh("a1", "a2"); l.Change == nil || len(l.Change.Added)+len(l.Change.Removed) != 0 {
		t.Fatalf("same list: change %+v, want an empty one", l.Change)
	}
	l := refresh("a2", "a3", "a4")
	if l.Models != 3 || l.Change == nil || !slices.Equal(l.Change.Added, []string{"a3", "a4"}) || !slices.Equal(l.Change.Removed, []string{"a1"}) {
		t.Fatalf("changed list: %d models, change %+v; want 3, added [a3 a4], removed [a1]", l.Models, l.Change)
	}
}
