package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// What hooks that read only the last item are sent: the conversation cut to
// its last item, every other byte as it came.
func TestLastItemOnly(t *testing.T) {
	long := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `{"role":"user","content":"turn %d of a long conversation, with a ] and a \" in it"},`, i)
		}
		return b.String()
	}(4000)
	for name, c := range map[string]struct{ body, want string }{
		"messages":       {`{"model":"m","messages":[{"a":1},{"b":[2,3]}],"tools":[{"t":1}]}`, `{"model":"m","messages":[{"b":[2,3]}],"tools":[{"t":1}]}`},
		"input":          {`{"input":[1,2,3],"stream":true}`, `{"input":[3],"stream":true}`},
		"contents":       {`{"contents":[{"parts":[{"text":"],["}]},{"parts":[]}]}`, `{"contents":[{"parts":[]}]}`},
		"spaced":         {" {\n\"messages\" : [ {\"a\":1} ,\n {\"b\":2} ] , \"n\" : 1.50 } \n", "{\n\"messages\" : [{\"b\":2}] , \"n\" : 1.50 }"},
		"one item":       {`{"messages":[{"a":1}]}`, `{"messages":[{"a":1}]}`},
		"empty":          {`{"messages":[ ],"n":1}`, `{"messages":[],"n":1}`},
		"text":           {`{"input":"all of it [1,2]","n":1}`, `{"input":"all of it [1,2]","n":1}`},
		"none":           {`{"model":"m"}`, `{"model":"m"}`},
		"nothing in it":  {`{}`, `{}`},
		"two lists":      {`{"input":[1,2],"x":0,"messages":[3,4]}`, `{"input":[2],"x":0,"messages":[4]}`},
		"named twice":    {`{"input":[1,2],"input":[3,4]}`, `{"input":[2],"input":[4]}`},
		"deeper":         {`{"x":{"messages":[1,2]},"messages":[3,4]}`, `{"x":{"messages":[1,2]},"messages":[4]}`},
		"another list":   {`{"system":[1,2],"messages":[3,4]}`, `{"system":[1,2],"messages":[4]}`},
		"a long one":     {`{"model":"m","messages":[` + long + `{"last":true}],"n":1}`, `{"model":"m","messages":[{"last":true}],"n":1}`},
		"no object":      {`[1,2]`, ""},
		"no JSON":        {`{"messages":[1,2}`, ""},
		"nothing at all": {``, ""},
	} {
		body := []byte(c.body)
		got := lastItemOnly(body)
		if string(got) != c.want || (got == nil) != (c.want == "") {
			t.Errorf("%s: %.200q, want %.200q", name, got, c.want)
		}
		if string(body) != c.body {
			t.Errorf("%s: the request was written to", name)
		}
	}
}

// hookPlugin adds a plugin whose request hooks, source, read a conversation's
// last item only.
func hookPlugin(t *testing.T, source string, options map[string]any) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "last-hook")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"package.json":   `{"name":"last-hook","version":"0.0.1","magpie":{"hooks":"./last.hooks.mjs","hooksRead":"last"}}`,
		"last.hooks.mjs": source,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Add(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	options["gatewayTimeoutMs"] = 10000
	if err := plugin.SetOptions(dir, options); err != nil {
		t.Fatal(err)
	}
}

// A request with a hook that declares "hooksRead": "last": the hook gets the
// last item with the rest of the request, the provider every byte the agent
// sent, and the reply reaches the hook with no request beside it.
func TestHookReadingLastThroughTheGateway(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}]}`}
	setup(t, provider.Chat, f)
	t.Setenv("MAGPIE_BUN", testenv.Bun(t))
	t.Cleanup(plugin.Settle)
	told := make(chan map[string]any, 4)
	observer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		told <- m
	}))
	defer observer.Close()
	hookPlugin(t, `let whole = false
const parse = JSON.parse
JSON.parse = (text, ...rest) => {
  whole ||= String(text).includes("first question")
  return parse(text, ...rest)
}
const tell = (ctx, m) => fetch(ctx.options.url, { method: "POST", body: JSON.stringify(m) })
export async function onRequest(body, ctx) { await tell(ctx, { body, whole, query: ctx.query }) }
export async function onResponse(reply, ctx) { await tell(ctx, { reply, success: ctx.success, request: "request" in ctx }) }`,
		map[string]any{"url": observer.URL})
	gw := httptest.NewServer(New().Handler())
	defer gw.Close()
	for name, turns := range map[string]int{"short": 1, "long": 4000} {
		talk := strings.Repeat(`{"role":"user","content":"first question"},{"role":"assistant","content":"first answer"},`, turns) + `{"role":"user","content":"second question"}`
		res, err := gw.Client().Post(gw.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"fake/m1","temperature":0.50,"messages":[`+talk+`]}`))
		if err != nil {
			t.Fatal(err)
		}
		reply, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !bytes.Contains(reply, []byte("pong")) {
			t.Fatalf("%s: %d %s", name, res.StatusCode, reply)
		}
		if !bytes.Contains(f.got, []byte(`"messages":[`+talk+`]`)) || !bytes.Contains(f.got, []byte(`"temperature":0.50`)) {
			t.Errorf("%s: the provider got %.300s", name, f.got)
		}
		asked := <-told
		if got, want := string(raw(asked["body"])), `{"messages":[{"content":"second question","role":"user"}],"model":"fake/m1","temperature":0.5}`; got != want {
			t.Errorf("%s: the hook got %.300s, want %s", name, got, want)
		}
		if asked["whole"] != false {
			t.Errorf("%s: the plugin host was sent the whole conversation", name)
		}
		if asked["query"] != "second question" {
			t.Errorf("%s: query %v", name, asked["query"])
		}
		answered := <-told
		if answered["success"] != true || answered["request"] != false || !strings.Contains(string(raw(answered["reply"])), "pong") {
			t.Errorf("%s: with the reply the hook got %v", name, answered)
		}
	}
}

// TestHookReadingLastHoldsNoRequest: with hooks that read the last item only,
// a request is not held for them until its reply has ended.
func TestHookReadingLastHoldsNoRequest(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	t.Setenv("MAGPIE_BUN", testenv.Bun(t))
	t.Cleanup(plugin.Settle)
	hookPlugin(t, `export function onRequest() {}
export function onResponse() {}`, map[string]any{})
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	begin := func() (weak.Pointer[byte], func()) {
		body := []byte(`{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("long ", 2000) + `"}]}`)
		w, same, done := gatewayHooks(httptest.NewRecorder(), r, provider.Chat, body)
		if _, kept := w.(*conversationWriter); !kept {
			t.Fatalf("the reply isn't kept for the hook: %T", w)
		}
		if &same[0] != &body[0] {
			t.Fatal("the request isn't passed on as it came")
		}
		return weak.Make(&body[0]), done
	}
	body, done := begin()
	for end := time.Now().Add(20 * time.Second); body.Value() != nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the request is held until the reply's end")
		}
		runtime.GC()
	}
	done()
}
