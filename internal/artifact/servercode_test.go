package artifact

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// magpie leaves a page's server code out of what it shares, and usemagpie.ai
// out of what it serves: both mean the same files.
// This runs the site's code (site/servercode.js).
func TestServerCodeIsTheSites(t *testing.T) {
	b, err := os.ReadFile("../../site/servercode.js")
	if err != nil {
		t.Fatal(err)
	}
	site := strings.ReplaceAll(string(b), "export function", "function")
	names := []string{Page, "app.js", "run/go.js", "RUN/Go.js", "go.js", "lib/server.js", "x_endpoints.js"}
	for _, l := range serverNames {
		for _, n := range l {
			names = append(names, n, strings.ToUpper(n))
		}
	}
	slices.Sort(names)
	lefts := [][]string{nil, {"_endpoints.js", "_Server.js", "server.js"}, {"api/endpoints.js", "run/go.js", "server/endpoints.js"}}
	for _, raw := range []string{
		`{}`, `{"db":{}}`, `{"endpoints":{}}`, `{"server":{}}`, `{"endpoints":{},"server":{}}`,
		`{"endpoints":{"entry":"run/go.js"}}`, `{"server":{"entry":" ./run//x/../go.js "}}`, `{"server":{"entry":"run\\go.js"}}`,
		`{"endpoints":{"entry":"index.html"}}`, `{"endpoints":{"entry":""},"server":{"entry":"go.js"}}`, `{"endpoints":{"entry":"gone.js"}}`,
	} {
		var caps Capabilities
		if err := json.Unmarshal([]byte(raw), &caps); err != nil {
			t.Fatal(err)
		}
		ask, _ := json.Marshal(map[string]any{"caps": caps, "names": names, "lefts": lefts})
		got, _, err := runMoeJSAsync(t.Context(), fmt.Sprintf(`%s
const ask = %s;
__epResolve(JSON.stringify({
  code: ask.names.filter((n) => serverCode(ask.caps, n)),
  left: ask.lefts.map((l) => nameLeft(ask.caps, l || [])),
  names: SERVER_CODE,
}));`, site, ask), nil)
		if err != nil {
			t.Fatal(err)
		}
		var theirs, ours struct {
			Code  []string            `json:"code"`
			Left  []map[string]any    `json:"left"`
			Names map[string][]string `json:"names"`
		}
		if err := json.Unmarshal([]byte(fmt.Sprint(got)), &theirs); err != nil {
			t.Fatal(err, got)
		}
		ours.Code, ours.Names = []string{}, serverNames
		for _, n := range names {
			if serverCode(caps, n) {
				ours.Code = append(ours.Code, n)
			}
		}
		for _, l := range lefts {
			c := map[string]any{}
			json.Unmarshal([]byte(raw), &c)
			nameLeft(c, l)
			ours.Left = append(ours.Left, c)
		}
		if !reflect.DeepEqual(ours, theirs) {
			t.Errorf("%s\nhere: %v\nsite: %v", raw, ours, theirs)
		}
	}
}

// What runs for a page stays with its author: a shared copy goes up without
// it, and whoever imports the copy is told.
func TestSharedWithoutServerCode(t *testing.T) {
	sandbox(t)
	site := newFakeSite(t)
	const page = "<!doctype html><script src=\"app.js\"></script><p>one"
	names := func(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }
	for _, c := range []struct {
		name, caps string
		files      []string
		sent       []string
		entries    map[string]string // the file each capability names as sent
	}{
		{"usual", `{"endpoints":{"paths":{"/x":{"get":{}}}},"server":{}}`,
			[]string{"app.js", "_Endpoints.js", "api/endpoints.js", "server.js"}, []string{"app.js", Page},
			map[string]string{"endpoints": "_Endpoints.js", "server": "server.js"}},
		{"named", `{"endpoints":{"entry":"run/go.js","paths":{"/x":{"get":{}}}},"db":{}}`,
			[]string{"app.js", "run/go.js", "run/data.json", "server.js"}, []string{"app.js", Page, "run/data.json", "server.js"},
			map[string]string{"endpoints": "run/go.js"}},
		{"none", `{"server":{}}`,
			[]string{"app.js", "endpoints.js"}, []string{"app.js", "endpoints.js", Page},
			map[string]string{"server": ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			caps, err := ParseCapabilities([]byte(c.caps))
			if err != nil {
				t.Fatal(err)
			}
			files := map[string][]byte{}
			for _, n := range c.files {
				files[n] = []byte("const key = 'hidden'")
			}
			files["app.js"] = []byte("1")
			a, err := PublishPage(Publish{Title: "Plan", Page: []byte(page), Files: files, Capabilities: caps})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ShareLatest(t.Context(), a.ID); err != nil {
				t.Fatal(err)
			}
			_, sh := site.only(t)
			if got := names(sh.files); !slices.Equal(got, c.sent) {
				t.Errorf("sent %q, want %q", got, c.sent)
			}
			for capability, want := range c.entries {
				decl, _ := sh.caps[capability].(map[string]any)
				if got, _ := decl["entry"].(string); got != want {
					t.Errorf("%s is sent naming %q, want %q", capability, got, want)
				}
			}
			sent := map[string][]byte{}
			for n, b := range sh.files {
				sent[n] = []byte(b)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(bundleOf(sh.caps, sent))
			}))
			defer srv.Close()
			b, err := ImportShared(context.Background(), srv.URL+"/a/abcdefghijklmnop", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if stayed := CodeStayed(b.Latest()); stayed != (len(c.sent) <= len(c.files)) {
				t.Errorf("imported: its code stayed with its author: %v", stayed)
			}
			if CodeStayed(a.Latest()) {
				t.Error("the author's own is said to be without its code")
			}
			if err := Unshare(t.Context(), a.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}
