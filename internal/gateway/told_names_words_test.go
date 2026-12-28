package gateway

import (
	"compress/gzip"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// namesOf are hidden names not read from the user's providers.
func namesOf(pin string, hide []hiddenName, keep ...string) *hiddenNames {
	h := &hiddenNames{pin: pin}
	h.once.Do(func() {})
	for _, n := range hide {
		h.hide(n.name, strings.Join(n.of, ""), strings.Contains(n.name, "…"))
	}
	for _, n := range keep {
		h.keep(n)
	}
	return h
}

func hiddenAt(of string, names ...string) (out []hiddenName) {
	for _, n := range names {
		out = append(out, hiddenName{name: n, of: []string{of}})
	}
	return out
}

func TestHiddenNamesInRefusals(t *testing.T) {
	h := namesOf("work", append(hiddenAt("Codex", "amy@example.com", "bob@example.com", "13800138000", "work"),
		hiddenAt("Keyed", "sk-a…9xyz", "gpt-5", "工作号", "a&b", "shared")...), "jim-bob@example.com", "shared")
	for _, c := range [][2]string{
		{"Codex (amy@example.com) is at 99%", "Codex (e-mail not shown) is at 99%"},
		{"account AMY@example.com: signed out", "account (e-mail not shown): signed out"},
		{"用amy@example.com登录", "用(e-mail not shown)登录"},
		{"mailto:amy@example.com, bob@example.com.", "mailto:(e-mail not shown), (e-mail not shown)."},
		{"GET https://x.example/?u=amy%40example.com&n=1", "GET https://x.example/?u=(e-mail not shown)&n=1"},
		// part of another's
		{"xamy@example.com amy@example.community", "xamy@example.com amy@example.community"},
		// one it may be told holds one it may not
		{"Codex (jim-bob@example.com) and bob@example.com", "Codex (jim-bob@example.com) and (e-mail not shown)"},
		{"13800138000 is resting; 138001380001 isn't", "(name not shown) is resting; 138001380001 isn't"},
		{"key sk-a…9xyz refused", "key (key not shown) refused"},
		// a name that is a word goes where an account is named, no further
		{"Keyed (gpt-5) has no gpt-5 for you: gpt-5", "Keyed (name not shown) has no gpt-5 for you: gpt-5"},
		{"Keyed gpt-5, Keyed 工作号. Of those", "Keyed (name not shown), Keyed (name not shown). Of those"},
		{"sign in to 工作号 again", "sign in to (name not shown) again"},
		{"turn gpt-5 on again: x", "turn (name not shown) on again: x"},
		{"switch gpt-5 on again: x", "switch (name not shown) on again: x"},
		{"click the model count on gpt-5's row", "click the model count on (name not shown)'s row"},
		{"gpt-5 is no longer signed in to magpie", "(name not shown) is no longer signed in to magpie"},
		{"was sealed by gpt-5, and only that account", "was sealed by (name not shown), and only that account"},
		{"Add gpt-5 to the key", "Add (name not shown) to the key"},
		{"Codex gpt-5, the model", "Codex gpt-5, the model"},
		// of two accounts of one name the caller may be told one
		{"Keyed (shared) is resting", "Keyed (shared) is resting"},
		// what the caller pinned is quoted back as it wrote it
		{`no account "work" here; Codex (work) is on`, `no account "work" here; Codex (name not shown) is on`},
		{"nothing of anyone's", "nothing of anyone's"},
	} {
		if got := h.text(c[0]); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
	for _, c := range [][2]string{
		{`{"error":{"message":"a\namy@example.com\nb","n":1.50}}`, `{"error":{"message":"a\n(e-mail not shown)\nb","n":1.50}}`},
		{`{"e":"\u003camy@example.com\u003e Keyed (a\u0026b)"}`, `{"e":"<(e-mail not shown)> Keyed (name not shown)"}`},
		{`{"e":"\u0061my@example.com"}`, `{"e":"(e-mail not shown)"}`},
		{`{"e": "none",  "x":[1,2 ] }`, `{"e": "none",  "x":[1,2 ] }`},
		{"event: error\ndata: {\"m\":\"a\\namy@example.com\"}\n\n", "event: error\ndata: {\"m\":\"a\\n(e-mail not shown)\"}\n\n"},
		{"Codex (work) is off\n", "Codex (name not shown) is off\n"},
	} {
		got := string(h.body([]byte(c[0])))
		var a, b any
		if json.Unmarshal([]byte(got), &a) == nil && json.Unmarshal([]byte(c[1]), &b) == nil {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			if string(x) == string(y) {
				continue
			}
		}
		if got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
	var none *hiddenNames
	if got := none.text("Codex (amy@example.com)"); got != "Codex (amy@example.com)" {
		t.Errorf("with nothing to hide: %s", got)
	}
}

// A refusal as long as is held, full of names and near-names, is read in
// one pass a name.
func TestHiddenNamesInALongRefusal(t *testing.T) {
	var hide []hiddenName
	for _, c := range "abcdefghijklmnopqrstuvwxyz" {
		hide = append(hide, hiddenAt("Codex", string(c)+"my@example.com", string(c)+"-key")...)
	}
	h := namesOf("", hide)
	for _, words := range []string{"amy@example.com ", "a-key ", "xamy@example.com", `amy@example.com\"`} {
		b := []byte(`{"e":"` + strings.Repeat(words, refusalMost/len(words)) + `"}`)
		start := time.Now()
		h.body(b)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%d bytes of %q took %v", len(b), words, took)
		}
	}
}

// heldTo serves h as the gateway does a key held to an account of its own,
// with one e-mail account and one named key it isn't told.
func heldTo(t *testing.T, h http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "keyed", Name: "Keyed", Chat: "http://127.0.0.1:9/v1", Models: []string{"m"},
		Key: "k-bob", KeyName: "bob@example.com", Keys: []provider.KeyAccount{{Key: "k-amy", Name: "amy-private"}, {Key: "k-own", Name: "own-key"}}}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.RemoteAddr = "192.168.1.9:5000"
	r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: "k1", Accounts: []string{"keyed/" + provider.KeyID("k-own")}}))
	w := httptest.NewRecorder()
	routingUntold(h).ServeHTTP(w, r)
	return w
}

const (
	threeNames = "Keyed (bob@example.com), Keyed (amy-private), Keyed (own-key)"
	threeTold  = "Keyed (e-mail not shown), Keyed (name not shown), Keyed (own-key)"
)

func TestHeldKeysRefusalHasNoNames(t *testing.T) {
	check := func(name string, w *httptest.ResponseRecorder, code int, body string) {
		t.Helper()
		if w.Code != code || w.Body.String() != body {
			t.Errorf("%s: %d %.300q, want %d %.300q", name, w.Code, w.Body, code, body)
		}
		if n := w.Header().Get("Content-Length"); n != "" && w.Result().ContentLength != int64(w.Body.Len()) {
			t.Errorf("%s: Content-Length %s of %d bytes", name, n, w.Body.Len())
		}
	}
	check("in pieces, with its length said", heldTo(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "61")
		w.WriteHeader(429)
		w.WriteHeader(200)
		for _, c := range []byte(threeNames) {
			if n, err := w.Write([]byte{c}); n != 1 || err != nil {
				t.Errorf("wrote %d, %v", n, err)
			}
			_ = http.NewResponseController(w).Flush()
		}
	}), 429, threeTold)
	check("no body", heldTo(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }), 404, "")
	check("an answer", heldTo(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, threeNames)
	}), 200, threeNames)
	long := strings.Repeat("x", refusalMost)
	check("a long one", heldTo(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "5")
		w.WriteHeader(500)
		io.WriteString(w, threeNames+"\n")
		io.WriteString(w, long)
		_ = http.NewResponseController(w).Flush()
		io.WriteString(w, threeNames)
	}), 500, threeTold+"\n"+long+threeTold)
	zipped := heldTo(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(400)
		z := gzip.NewWriter(w)
		io.WriteString(z, "a vendor's own")
		z.Close()
	})
	if z, err := gzip.NewReader(zipped.Body); err != nil {
		t.Errorf("packed: %v", err)
	} else if b, _ := io.ReadAll(z); zipped.Code != 400 || string(b) != "a vendor's own" {
		t.Errorf("packed: %d %q", zipped.Code, b)
	}
}

// Said in a stream already under way, through the writers around it, and
// in a tool's answer, which go out with a 200.
func TestHeldKeysRefusalInA200HasNoNames(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		w := heldTo(t, func(w http.ResponseWriter, r *http.Request) {
			hold := &holdWriter{w: &captureResponseWriter{ResponseWriter: w}}
			streamError(&tierTry{w: hold}, proto, "m", 429, threeNames)
			streamError(w, proto, "m", 429, threeNames)
		})
		if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "own-key") || strings.Contains(body, "bob@") || strings.Contains(body, "amy-private") {
			t.Errorf("%s: %d %s", proto, w.Code, body)
		}
	}
	for name, call := range map[string]func(*http.Request, mcpMessage) (any, map[string]any){
		"a result": func(*http.Request, mcpMessage) (any, map[string]any) {
			return map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": threeNames}}}, nil
		},
		"an error": func(*http.Request, mcpMessage) (any, map[string]any) {
			return nil, map[string]any{"code": -32000, "message": threeNames}
		},
	} {
		for _, accept := range []string{"application/json", "application/json, text/event-stream"} {
			w := heldTo(t, func(w http.ResponseWriter, r *http.Request) {
				r.Header.Set("Accept", accept)
				r.Header.Set("Content-Type", "application/json")
				r.Body = io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{}}}`))
				answerMCP(w, r, "magpie", 1<<20, call)
			})
			if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, threeTold) || strings.Contains(body, "bob@") {
				t.Errorf("%s, %s: %d %s", name, accept, w.Code, body)
			}
		}
	}
}

// An account signed out, or a key taken off its provider, is on no list to
// be found by: its name is said by the id the conversation kept.
func TestHeldKeysRefusalHasNoGoneName(t *testing.T) {
	w := heldTo(t, func(w http.ResponseWriter, r *http.Request) {
		hideName(r.Context(), "codex@gone@example.com/gpt-5.6")
		hideName(r.Context(), "codex@wang/gpt-5.6")
		hideName(r.Context(), "keyed#"+provider.KeyID("k-own"))
		writeError(w, provider.Responses, 400, "Codex (gone@example.com); wang is no longer signed in to magpie; "+threeNames)
	})
	if body := w.Body.String(); w.Code != 400 || !strings.Contains(body, "Codex (e-mail not shown); (name not shown) is no longer signed in to magpie; "+threeTold) {
		t.Errorf("%d %s", w.Code, body)
	}
	hideName(httptest.NewRequest("GET", "/", nil).Context(), "codex@gone@example.com")
}

// A reply's writer is found through the writers around it (namesUntold),
// so each of them says what is beneath it. One that is a whole reply of
// its own, read by magpie and not sent as it is, is named here.
func TestReplyWritersSayWhatIsBeneath(t *testing.T) {
	apart := []string{"ownAnswer", "sseTap", "recorder", "gathered", "replyRecorder", "listAnswer", "socketTurnWriter",
		"conversationWriter", // its captureResponseWriter says
	}
	writes, says := map[string]string{}, map[string]bool{}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if s := string(src); !strings.Contains(s, ") WriteHeader(") && !strings.Contains(s, ") Unwrap() http") && !strings.Contains(s, ") under() http") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f.Name(), src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			on := fn.Recv.List[0].Type
			if star, ok := on.(*ast.StarExpr); ok {
				on = star.X
			}
			id, ok := on.(*ast.Ident)
			if !ok {
				continue
			}
			switch fn.Name.Name {
			case "WriteHeader":
				writes[id.Name] = f.Name()
			case "Unwrap", "under":
				says[id.Name] = true
			}
		}
	}
	if len(writes) < 15 {
		t.Fatalf("found only %d writers", len(writes))
	}
	for name, at := range writes {
		if !says[name] && !slices.Contains(apart, name) {
			t.Errorf("%s (%s) has neither Unwrap nor under: a refusal streamed through it names the user's accounts to a held key", name, at)
		}
	}
	for _, name := range apart {
		if writes[name] == "" {
			t.Errorf("%s writes no reply any more: take it off the list", name)
		}
	}
	var _ interface{ under() http.ResponseWriter } = &conversationWriter{}
}
