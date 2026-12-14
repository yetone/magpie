package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gwmw"
)

// Integers beyond Number.MAX_SAFE_INTEGER (±9007199254740991) survive JS
// middleware hooks unmodified across onRequest, onProvider, onResponse,
// onEvent, chained hooks, and array shifts (ZeroX2017 on X).
func TestMiddlewarePreservesUnsafeIntegers(t *testing.T) {
	use(t,
		file(t, `export default {
			onRequest(body) {
				body.messages.unshift({ role: "user", content: "prepended" });
				body.touched = true;
				return body;
			},
			onProvider(body) {
				body.provider_tag = "ok";
				return body;
			},
			onResponse(body) {
				body.mw_resp = true;
				return body;
			},
			onEvent(ev) {
				ev.mw_ev = true;
				return ev;
			}
		}`),
		file(t, `export default {
			onRequest(body) {
				body.second_mw = true;
				return body;
			}
		}`),
	)

	r := Begin(info())
	defer r.End()

	reqBody := []byte(`{
		"model":"m1",
		"messages":[
			{"role":"assistant","content":[
				{"type":"tool_use","id":"toolu_1","name":"db_get","input":{
					"order_id":9007199254740993,
					"neg_id":-9007199254740993,
					"u64_max":18446744073709551615,
					"huge":1000000000000000000001,
					"pair":[9007199254740992,9007199254740993],
					"safe":9007199254740991
				}}
			]}
		]
	}`)

	out, rej := r.Request(reqBody)
	if rej != nil {
		t.Fatalf("unexpected reject: %+v", rej)
	}
	if !json.Valid(out) {
		t.Fatalf("onRequest output is invalid JSON: %s", out)
	}
	for _, want := range []string{
		`"order_id":9007199254740993`,
		`"neg_id":-9007199254740993`,
		`"u64_max":18446744073709551615`,
		`"huge":1000000000000000000001`,
		`"pair":[9007199254740992,9007199254740993]`,
		`"safe":9007199254740991`,
		`"touched":true`,
		`"second_mw":true`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("onRequest lost %s:\n%s", want, out)
		}
	}

	provOut := r.Tried(out, gwmw.To{ID: "ollama-cloud", Name: "Ollama Cloud", Model: "deepseek-v4.1-flash"})
	if !strings.Contains(string(provOut), `"order_id":9007199254740993`) || !strings.Contains(string(provOut), `"provider_tag":"ok"`) {
		t.Fatalf("onProvider lost unsafe integer: %s", provOut)
	}

	// Whole JSON response (onResponse)
	rec := httptest.NewRecorder()
	w, done := r.Wrap(rec)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_2","name":"db_get","input":{"id":9007199254740993,"big":1000000000000000000001}}]}`))
	done()
	if got := rec.Body.String(); !strings.Contains(got, `"id":9007199254740993`) || !strings.Contains(got, `"big":1000000000000000000001`) || !strings.Contains(got, `"mw_resp":true`) {
		t.Fatalf("onResponse lost unsafe integer: %s", got)
	}

	// Streamed SSE event (onEvent)
	rec2 := httptest.NewRecorder()
	w2, done2 := r.Wrap(rec2)
	w2.Header().Set("Content-Type", "text/event-stream")
	w2.WriteHeader(http.StatusOK)
	w2.Write([]byte("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"content_block\":{\"type\":\"tool_use\",\"input\":{\"id\":9007199254740993}}}\n\n"))
	done2()
	if got := rec2.Body.String(); !strings.Contains(got, `"id":9007199254740993`) || !strings.Contains(got, `"mw_ev":true`) {
		t.Fatalf("onEvent lost unsafe integer: %s", got)
	}
}

// Intentional edits by a middleware (changing a field to a different number,
// a string, or null) are never overwritten by the restoration pass.
func TestMiddlewareUnsafeIntRespectsEdits(t *testing.T) {
	use(t, file(t, `export default {
		onRequest(body) {
			body.changed_small = 42;
			body.changed_str = "9007199254740993";
			body.changed_other_big = 9007199254740994;
			return body;
		}
	}`))

	r := Begin(info())
	defer r.End()

	in := []byte(`{"kept":9007199254740993,"changed_small":9007199254740993,"changed_str":9007199254740993,"changed_other_big":9007199254740993}`)
	out, _ := r.Request(in)
	for _, want := range []string{
		`"kept":9007199254740993`,
		`"changed_small":42`,
		`"changed_str":"9007199254740993"`,
		`"changed_other_big":9007199254740994`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("want %s in %s", want, out)
		}
	}
}

// Normal JSON without 16+ digit runs takes the zero-allocation fast path.
func TestHasLongDigitsFastPath(t *testing.T) {
	normal := []byte(`{"model":"claude-sonnet-4","max_tokens":8192,"messages":[{"role":"user","content":"hello 123456789012345"}]}`)
	if hasLongDigits(normal) {
		t.Fatal("15 digits tripped fast path")
	}
	if scanUnsafeInts(normal) != nil {
		t.Fatal("normal payload returned unsafe ints")
	}
	// 16 digits inside a string triggers hasLongDigits, but scanUnsafeInts
	// sees no unsafe numeric literal and returns nil.
	inStr := []byte(`{"id":"9007199254740993","n":123}`)
	if scanUnsafeInts(inStr) != nil {
		t.Fatal("string digits should not produce unsafe int entries")
	}
}
