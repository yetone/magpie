package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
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

// Numbers kept through a hook take room by the body's length, however long
// the path to them is: 144 KB of them under one long key took 731 MB.
func TestUnsafeIntsUnderALongPathTakeNoRoom(t *testing.T) {
	const n = 2000
	numbers := strings.TrimSuffix(strings.Repeat("9007199254740993,", n), ",")
	members := strings.TrimSuffix(strings.Repeat(`{"id":9007199254740993},`, n), ",")
	for name, body := range map[string]string{
		"in an array under a long key": `{"` + strings.Repeat("k", 40_000) + `":[` + numbers + `]}`,
		"members under a long key":     `{"` + strings.Repeat("k", 40_000) + `":[` + members + `]}`,
		"deep in others":               strings.Repeat(`{"key":[`, 200) + numbers + strings.Repeat(`]}`, 200),
	} {
		// as JavaScript writes them back
		out := strings.ReplaceAll(body, "9007199254740993", "9007199254740992")
		var src []jsonNum
		var back []byte
		for what, do := range map[string]func(){
			"read":     func() { src = scanUnsafeInts([]byte(body)) },
			"put back": func() { back = restoreUnsafeInts([]byte(out), scanUnsafeInts([]byte(body))) },
		} {
			var a, z runtime.MemStats
			runtime.ReadMemStats(&a)
			do()
			runtime.ReadMemStats(&z)
			if got := z.TotalAlloc - a.TotalAlloc; got > 60*uint64(len(body)) {
				t.Errorf("%s: %d KB %s took %d KB", name, len(body)>>10, what, got>>10)
			}
		}
		if len(src) != n || string(back) != body {
			t.Errorf("%s: %d numbers read, put back right: %v", name, len(src), string(back) == body)
		}
	}
}

// Two values are at one path only when each step to them is the same: a
// member named as a place in an array is written, or as two members one
// below the other, is another path.
func TestUnsafeIntPathsAreTold(t *testing.T) {
	const big = "9007199254740993"
	bodies := []string{
		`{"a":{"b":` + big + `}}`,
		`{"ab":` + big + `}`,
		`{"a":[` + big + `]}`,
		`{"a":{"0":` + big + `}}`,
		`{"a":{"":` + big + `}}`,
		`{"a":` + big + `}`,
		`{"":{"a":` + big + `}}`,
		`{"a[0]":` + big + `}`,
		`{"a":{"[0]":` + big + `}}`,
		`{"ak1:b":` + big + `}`,
		`[` + big + `]`,
		`[[` + big + `]]`,
		big,
	}
	seen := map[uint64]string{}
	for _, b := range bodies {
		nums := scanUnsafeInts([]byte(b))
		if len(nums) != 1 {
			t.Fatalf("%s: %d numbers", b, len(nums))
		}
		if was, ok := seen[nums[0].exact]; ok {
			t.Errorf("%s and %s are one path", was, b)
		}
		seen[nums[0].exact] = b
	}
	// two places of an array are two exact paths and one wild one
	n := scanUnsafeInts([]byte(`{"a":[{"id":` + big + `},{"id":` + big + `}],"b":[{"id":` + big + `}]}`))
	if len(n) != 3 || n[0].exact == n[1].exact || n[0].wild != n[1].wild || n[0].wild == n[2].wild {
		t.Errorf("places in arrays: %+v", n)
	}
}
