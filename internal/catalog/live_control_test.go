package catalog

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A list's names are printed by magpie models and shown to agents: what
// they'd do to a terminal, and lines of their own, are left out, and an id
// that holds such is no model's.
func TestLiveNamesHoldNoControls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[
			{"id":"a","display_name":"A\u001b]52;c;aGk=\u0007\n  b/free  Free"},
			{"id":"b\u001b[2J","display_name":"B"},
			{"id":"c\nd"},
			{"id":"e","display_name":"\u001b\u0007"},
			{"id":"f","display_name":"Plain  Ñame"}]}`)
	}))
	defer srv.Close()
	ms, err := FetchURL(context.Background(), srv.URL+"/v1/models", "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range ms {
		got[m.ID] = m.Name
	}
	want := map[string]string{"a": "A]52;c;aGk= b/free Free", "e": "e", "f": "Plain  Ñame"}
	if len(got) != len(want) {
		t.Fatalf("the list is %q", got)
	}
	for id, name := range want {
		if got[id] != name {
			t.Errorf("%s is named %q, want %q", id, got[id], name)
		}
	}
}
