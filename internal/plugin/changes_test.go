package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// changesServer serves the dist branch's changes.json as body says it
// (a status other than 200 when code is), and counts the reads.
func changesServer(t *testing.T, code *atomic.Int32, body *atomic.Value) (string, *atomic.Int32) {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/changes.json" {
			http.NotFound(w, r)
			return
		}
		reads.Add(1)
		if c := code.Load(); c != 0 && c != 200 {
			w.WriteHeader(int(c))
			return
		}
		w.Write([]byte(body.Load().(string)))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &reads
}

// atChanges points the reads at base, with no mirror, and forgets what
// was read, before the test and after it.
func atChanges(t *testing.T, base string) {
	t.Helper()
	t.Cleanup(ChangesAtForTest(base))
}

func changesCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// What scripts/changes.mjs writes, as it wrote agy-cli's.
const agyChanges = `{"@magpie-community/opencode-agy-cli-auth":[` +
	`{"version":"0.1.176","date":"2026-11-30","text":"a resumed session's folder is no longer removed by the host it left, and a folder gone from under a live agy is made again"},` +
	`{"version":"0.1.175","date":"2026-11-30","text":"an unaliased model this account lacks fails fast when another signed-in account lists it (#1613)"},` +
	`{"version":"0.1.174","date":"2026-11-29","text":"a first message sent as a plain string is a full AgentSummary (#1701)"}],` +
	`"@magpie-community/agent-agy":[{"version":"0.1.9","date":"2026-11-28","text":"### Fixed\n\n- the 4x model is named so"}]}`

func TestChangesSayEachNamedPackage(t *testing.T) {
	var code atomic.Int32
	var body atomic.Value
	body.Store(agyChanges)
	u, _ := changesServer(t, &code, &body)
	atChanges(t, u)
	got := Changes(changesCtx(t), []string{"@magpie-community/opencode-agy-cli-auth", "@magpie-community/not-there"})
	if len(got) != 1 {
		t.Fatalf("got %v, want agy-cli's alone: a package not asked for or not in the file isn't answered", got)
	}
	l := got["@magpie-community/opencode-agy-cli-auth"]
	if len(l) != 3 || l[0].Version != "0.1.176" || l[2].Version != "0.1.174" || l[1].Date != "2026-11-30" || !strings.Contains(l[1].Text, "(#1613)") {
		t.Fatalf("agy-cli's entries: %+v", l)
	}
}

// An entry the page can't show is left out and the rest kept: no version,
// no text, a version twice; a bad date is said as none; a list is put
// newest first and cut to changesEach, a long text to changeTextMost.
func TestChangesKeepWhatCanBeShown(t *testing.T) {
	var many []Change
	for i := range 60 {
		many = append(many, Change{Version: fmt.Sprintf("0.1.%d", i), Date: "2026-11-01", Text: "change " + fmt.Sprint(i)})
	}
	long := strings.Repeat("长", changeTextMost+50)
	file := map[string]any{
		"@magpie-community/opencode-x-auth": []any{
			map[string]any{"version": "0.2.0", "date": "yesterday", "text": "newest"},
			map[string]any{"version": "", "text": "no version"},
			map[string]any{"version": "0.1.9", "text": "  "},
			map[string]any{"version": "latest", "text": "not a version"},
			map[string]any{"version": "0.2.0", "text": "again"},
			map[string]any{"version": "v0.1.10", "date": "2026-11-02", "text": long},
		},
		"@magpie-community/many":   many,
		"@magpie-community/broken": "not a list",
		"../not-a-package":         []any{map[string]any{"version": "1.0.0", "text": "x"}},
	}
	b, _ := json.Marshal(file)
	var code atomic.Int32
	var body atomic.Value
	body.Store(string(b))
	u, _ := changesServer(t, &code, &body)
	atChanges(t, u)
	got := Changes(changesCtx(t), []string{"@magpie-community/opencode-x-auth", "@magpie-community/many", "@magpie-community/broken", "../not-a-package"})
	x := got["@magpie-community/opencode-x-auth"]
	if len(x) != 2 || x[0].Version != "0.2.0" || x[0].Text != "newest" || x[0].Date != "" || x[1].Version != "0.1.10" || x[1].Date != "2026-11-02" {
		t.Fatalf("x's entries: %+v", x)
	}
	if r := []rune(x[1].Text); len(r) != changeTextMost || r[len(r)-1] != '…' {
		t.Fatalf("a long text is %d runes, ending %q; want it cut to %d", len(r), string(r[len(r)-1]), changeTextMost)
	}
	m := got["@magpie-community/many"]
	if len(m) != changesEach || m[0].Version != "0.1.59" || m[changesEach-1].Version != "0.1.10" {
		t.Fatalf("many's entries: %d, from %s to %s", len(m), m[0].Version, m[len(m)-1].Version)
	}
	if _, ok := got["@magpie-community/broken"]; ok {
		t.Fatal("a list that doesn't parse is answered")
	}
	if _, ok := got["../not-a-package"]; ok {
		t.Fatal("a name that isn't a package's is answered")
	}
}

// A read that fails, or a file that isn't what the workflow writes, means
// no notes: an empty answer, never an error (plugins#1736).
func TestChangesUnreadShowNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		code int32
		body string
	}{
		{"500", 500, ""},
		{"404", 404, ""},
		{"a portal's page", 200, "<!doctype html><html><body>Sign in to the Wi-Fi</body></html>"},
		{"cut short", 200, agyChanges[:len(agyChanges)/2]},
		{"null", 200, "null"},
		{"a list", 200, `[{"version":"0.1.0","text":"x"}]`},
		{"empty", 200, "{}"},
		{"wrong types", 200, `{"@magpie-community/a":[{"version":1,"text":["x"]}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			var code atomic.Int32
			var body atomic.Value
			code.Store(c.code)
			body.Store(c.body)
			u, reads := changesServer(t, &code, &body)
			atChanges(t, u)
			got := Changes(changesCtx(t), []string{"@magpie-community/opencode-agy-cli-auth", "@magpie-community/a"})
			if got == nil || len(got) != 0 {
				t.Fatalf("got %v, want an empty answer", got)
			}
			if reads.Load() != 1 {
				t.Fatalf("%d reads, want 1", reads.Load())
			}
			// and it isn't asked again at once, each time the page draws
			Changes(changesCtx(t), []string{"@magpie-community/a"})
			if reads.Load() != 1 {
				t.Fatalf("asked again right after a failed read: %d reads", reads.Load())
			}
		})
	}
	t.Run("nothing listens", func(t *testing.T) {
		atChanges(t, "http://127.0.0.1:1")
		if got := Changes(changesCtx(t), []string{"@magpie-community/a"}); got == nil || len(got) != 0 {
			t.Fatalf("got %v, want an empty answer", got)
		}
	})
}

// A read that fails after one that worked keeps what was read (a failed
// read is not "no changes").
func TestChangesKeptOverAFailedRead(t *testing.T) {
	var code atomic.Int32
	var body atomic.Value
	body.Store(agyChanges)
	u, reads := changesServer(t, &code, &body)
	atChanges(t, u)
	name := "@magpie-community/opencode-agy-cli-auth"
	if l := Changes(changesCtx(t), []string{name})[name]; len(l) != 3 {
		t.Fatalf("first read: %+v", l)
	}
	for _, bad := range []func(){
		func() { body.Store("<html>not the file</html>") },
		func() { code.Store(502) },
	} {
		bad()
		changesMu.Lock()
		changesAt = time.Now().Add(-distKeep - time.Minute) // read long ago
		changesMu.Unlock()
		before := reads.Load()
		if l := Changes(changesCtx(t), []string{name})[name]; len(l) != 3 || l[0].Version != "0.1.176" {
			t.Fatalf("after a failed read: %+v, want the last one kept", l)
		}
		if reads.Load() != before+1 {
			t.Fatalf("a stale copy wasn't read again: %d reads, want %d", reads.Load(), before+1)
		}
		code.Store(0)
		body.Store(agyChanges)
		changesMu.Lock()
		changesAt = time.Now().Add(-distKeep - time.Minute)
		changesMu.Unlock()
	}
}

// Where GitHub doesn't answer, the 「国内镜像」 switch's copy does.
func TestChangesFromTheMirror(t *testing.T) {
	var code atomic.Int32
	var body atomic.Value
	body.Store(agyChanges)
	mirror, _ := changesServer(t, &code, &body)
	atChanges(t, "http://127.0.0.1:1")
	distMirror = func(u string) string { return mirror + strings.TrimPrefix(u, distBase) }
	name := "@magpie-community/agent-agy"
	if l := Changes(changesCtx(t), []string{name})[name]; len(l) != 1 || l[0].Version != "0.1.9" {
		t.Fatalf("from the mirror: %+v", l)
	}
}
