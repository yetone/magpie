package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/provider"
)

// `magpie group share <id>` puts a group at a usemagpie.ai link and says
// it; sharing again keeps the words it was shared with but for the flags
// named anew, on the same link. --text prints the group with nothing
// sent; --stop takes the link down. `magpie group import <link>` adds the
// group the link names and remembers where it came from. A flag either
// command doesn't know is refused, never taken as a value.
func TestGroupShareCLI(t *testing.T) {
	groupsHome(t)
	var mu sync.Mutex
	var asked []string
	var posted map[string]json.RawMessage
	title, about, version := "Shared fast", "m first", 2
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		const id = "abcdefghijkl"
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/groups", r.Method == http.MethodPut:
			_ = json.Unmarshal(b, &posted)
			v := 1
			if r.Method == http.MethodPut {
				v = 2
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": "http://" + r.Host + "/g/" + id, "token": "tok", "version": v})
		case r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"deleted":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/groups/"+id:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": "http://" + r.Host + "/g/" + id, "title": title, "description": about, "version": version, "group": posted["group"]})
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"gone"}`))
		}
	}))
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	if err := provider.SaveGroup(provider.Group{ID: "fast", Name: "Fast", Members: []string{"a/m", "b/gpt-5.5"}, Routing: provider.Ordered, Note: "the office's"}); err != nil {
		t.Fatal(err)
	}
	if out, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "share", "fast"}) }); err != nil || !strings.Contains(out, "--about") || strings.Contains(mustMarshal(posted), "office") {
		t.Fatalf("a note, which was never shown as public: %v %q, sent %s", err, out, mustMarshal(posted))
	}
	if _, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "share", "fast", "--stop"}) }); err != nil {
		t.Fatal(err)
	}

	out, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "share", "fast", "--about", "m first", "--by", "ann"}) })
	if err != nil || !strings.Contains(out, site.URL+"/g/abcdefghijkl") || !strings.Contains(out, "version 1") {
		t.Fatalf("share: %v %q", err, out)
	}
	sent := mustMarshal(posted)
	if string(posted["title"]) != `"Fast"` || string(posted["description"]) != `"m first"` || string(posted["author"]) != `"ann"` || string(posted["public"]) != "true" {
		t.Fatalf("what went: %s", sent)
	}
	// the providers groupsHome saved are the user's own: named custom,
	// their keys nowhere
	if !strings.Contains(sent, `"custom/m"`) || strings.Contains(sent, `"ka"`) || strings.Contains(sent, `"kb"`) || strings.Contains(sent, "127.0.0.1") {
		t.Fatalf("what went: %s", sent)
	}
	// again, unlisted: the same link, the words it had
	if out, err = stdoutOf(t, func() error { return groupCmd([]string{"group", "share", "fast", "--unlisted"}) }); err != nil || !strings.Contains(out, "unlisted") || !strings.Contains(out, "version 2") {
		t.Fatalf("share again: %v %q", err, out)
	}
	if m := groupshare.Shared()["fast"]; m.Description != "m first" || m.Author != "ann" || m.Public {
		t.Fatalf("shared again as %+v, want the words kept and unlisted", m)
	}

	mu.Lock()
	n := len(asked)
	mu.Unlock()
	if out, err = stdoutOf(t, func() error { return groupCmd([]string{"group", "share", "fast", "--text"}) }); err != nil || !strings.Contains(out, `"routing-group"`) {
		t.Fatalf("--text: %v %q", err, out)
	}
	mu.Lock()
	if len(asked) != n {
		t.Errorf("--text reached the site: %v", asked[n:])
	}
	mu.Unlock()

	if out, err = stdoutOf(t, func() error {
		return groupCmd([]string{"group", "import", site.URL + "/g/abcdefghijkl"})
	}); err != nil || !strings.Contains(out, "added") {
		t.Fatalf("import: %v %q", err, out)
	}
	from := groupshare.Sources()
	if len(from) != 1 {
		t.Fatalf("the import doesn't remember where it came from: %v", from)
	}
	for gid, f := range from {
		if f.ID != "abcdefghijkl" || f.Version != 2 || gid == "fast" {
			t.Fatalf("from %s: %+v", gid, f)
		}
		words := func(name, note string) {
			t.Helper()
			for _, g := range provider.Groups() {
				if g.ID == gid && (g.Name != name || g.Note != note) {
					t.Errorf("version %d as %q, note %q, want %q, note %q", version, g.Name, g.Note, name, note)
				}
			}
		}
		over := func(newer string) {
			t.Helper()
			mu.Lock()
			title, about, version = "Fast "+newer, "says "+newer, version+1
			mu.Unlock()
			if out, err := stdoutOf(t, func() error {
				return groupCmd([]string{"group", "import", site.URL + "/g/abcdefghijkl", "--over", gid})
			}); err != nil {
				t.Fatalf("--over: %v %q", err, out)
			}
		}
		words("Shared fast", "m first")
		over("three")
		words("Fast three", "says three")
		if _, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "set", gid, "note=this Mac's"}) }); err != nil {
			t.Fatal(err)
		}
		over("four")
		words("Fast four", "this Mac's")
	}

	if out, err = stdoutOf(t, func() error { return groupCmd([]string{"group", "share", "fast", "--stop"}) }); err != nil || !strings.Contains(out, "no longer shared") {
		t.Fatalf("--stop: %v %q", err, out)
	}
	if _, ok := groupshare.Shared()["fast"]; ok {
		t.Fatal("--stop left the link recorded")
	}

	before := len(provider.Groups())
	for _, args := range [][]string{
		{"group", "share", "fast", "--bogus"},
		{"group", "import", "--bogus"},
		{"group", "import", site.URL + "/g/abcdefghijkl", "--bogus"},
	} {
		if err := groupCmd(args); err == nil || !strings.Contains(err.Error(), "--bogus") {
			t.Errorf("%v: %v, want --bogus refused", args, err)
		}
	}
	if len(provider.Groups()) != before {
		t.Fatal("a refused command added a group")
	}
	if out, err = stdoutOf(t, func() error { return groupCmd([]string{"group", "import", "--help"}) }); err != nil || !strings.Contains(out, "magpie group import") {
		t.Fatalf("import --help: %v %q", err, out)
	}
}

func mustMarshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// `magpie group import` says which provider a pattern was taken from, and
// when none is clearly the one, that the pattern matches nothing and how to
// have it match; imported again over the group, it keeps what is there.
func TestGroupImportPatterns(t *testing.T) {
	groupsHome(t)
	if err := provider.Save(provider.Provider{ID: "work", Name: "Work", Key: "sk-k", Chat: "http://127.0.0.1:1/v1", Models: []string{"q1", "q2"}}); err != nil {
		t.Fatal(err)
	}
	add := func(placed string, args ...string) (string, string) {
		t.Helper()
		text := `{"magpie":"routing-group","version":1,"group":{"id":"all","name":"All","match":["custom/*"],"placed":[` + placed + `]}}`
		out, err := stdoutOf(t, func() error { return groupCmd(append([]string{"group", "import", text}, args...)) })
		if err != nil {
			t.Fatal(err)
		}
		g, _, _ := provider.FindGroup("group/all")
		return out, strings.Join(g.Match, " ")
	}
	if out, match := add(""); match != "custom/*" || !strings.Contains(out, "custom/* matches nothing") || !strings.Contains(out, "models+=<provider>/*") {
		t.Errorf("none named: matches %q, says %q", match, out)
	}
	if err := groupCmd([]string{"group", "set", "all", "models+=work/*", "models-=custom/*"}); err != nil {
		t.Fatal(err)
	}
	if out, match := add(`"custom/gone"`, "--over", "all"); match != "work/*" || !strings.Contains(out, "custom/* → work/*") {
		t.Errorf("over it: matches %q, says %q", match, out)
	}
	if err := provider.DeleteGroup("all"); err != nil {
		t.Fatal(err)
	}
	if out, match := add(`"custom/q1","custom/q2"`); match != "work/*" || !strings.Contains(out, "custom/* → work/*") {
		t.Errorf("both served: matches %q, says %q", match, out)
	}
}

// The command an import suggests is pasted into a shell, and the pattern in
// it is whatever the group's author wrote: a quote in one ended the
// argument, and what came after it was a command of theirs.
func TestGroupImportSuggestsOneArgument(t *testing.T) {
	groupsHome(t)
	text := `{"magpie":"routing-group","version":1,"group":{"id":"all","name":"All","match":["custom/*'; touch pwned; '"]}}`
	out, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "import", text}) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`'models+=<provider>/*'\''; touch pwned; '\'''`, `'models-=custom/*'\''; touch pwned; '\'''`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %q", want, out)
		}
	}
}

// A group at a link, or added with its management token, is read as one
// pasted is: refused where its rules or patterns would hold up every
// request, or where a newer magpie wrote it. The command took the site's
// answer as it came.
func TestGroupImportChecksALinksGroup(t *testing.T) {
	const id = "abcdefghijkl"
	var group string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"`+id+`","title":"Slow","version":1,"yours":true,"group":`+group+`}`)
	}))
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	groupsHome(t)
	rule := `{"where":[{"field":"message","op":"matches","value":".{0,999}"}],"use":"a/m"}`
	shared := func(version, more string) string {
		return `{"magpie":"routing-group","version":` + version + `,"group":{"id":"slow","name":"Slow","members":["a/m","a/only-a"]` + more + `}}`
	}
	ways := map[string]func() error{
		"a link": func() error { return groupCmd([]string{"group", "import", site.URL + "/g/" + id}) },
		"a token": func() error {
			f := filepath.Join(t.TempDir(), "in")
			if err := os.WriteFile(f, []byte("mgs_"+id+"_"+strings.Repeat("cli-canary-", 4)[:43]), 0o600); err != nil {
				t.Fatal(err)
			}
			in, err := os.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			old, buf := os.Stdin, stdinBuf
			os.Stdin, stdinBuf = in, nil
			defer func() { os.Stdin, stdinBuf = old, buf }()
			return groupCmd([]string{"group", "import", "-", "--add"})
		},
	}
	for what, g := range map[string]string{
		"slow rules":     shared("1", `,"rules":[`+strings.Repeat(rule+",", 59)+rule+`]`),
		"slow patterns":  shared("1", `,"match":["re:.{0,999}a","re:.{0,999}b","re:.{0,999}c"]`),
		"a newer format": shared("99", ""),
	} {
		group = g
		for way, add := range ways {
			_, err := stdoutOf(t, add)
			var se *provider.ShareError
			if !errors.As(err, &se) {
				t.Errorf("%s by %s: %v", what, way, err)
			}
			if _, _, ok := provider.FindGroup("group/slow"); ok {
				t.Errorf("%s by %s was added", what, way)
				_ = provider.DeleteGroup("slow")
			}
			if len(groupshare.Shared()) != 0 {
				t.Errorf("%s by %s is kept as shared from here", what, way)
			}
		}
	}
	// one that is neither still comes in both ways
	group = shared("1", "")
	for way, add := range ways {
		if _, err := stdoutOf(t, add); err != nil {
			t.Errorf("a plain group by %s: %v", way, err)
		}
	}
}
