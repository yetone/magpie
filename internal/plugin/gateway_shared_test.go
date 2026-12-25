package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// talkBody is a request of at least size bytes as an agent sends one: a
// conversation in compact JSON, with what's put in it at its middle.
func talkBody(size int, in string) []byte {
	const turn = `{"role":"user","content":"a <b> & é line of 对话"},`
	half := strings.Repeat(turn, size/len(turn)/2+1)
	return []byte(`{"model":"m","messages":[` + half + in + half + `{"role":"user","content":"last"}]}`)
}

// lineOf is the call's line as the host reads it.
func lineOf(t *testing.T, r writeReq) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := r.writeTo(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A long request is written into the host's line from where it is, and the
// line says what the copied one said.
func TestSharedBodyLineReadsTheSame(t *testing.T) {
	body := talkBody(1<<20, "")
	if !shareable(body) {
		t.Fatal("a compact request of 1 MB is copied")
	}
	for _, reply := range [][]byte{nil, []byte(`{"ok":true}`)} {
		for _, small := range []map[string]any{{}, {"operation": "begin", "context": map[string]any{"agent": "codex"}}} {
			shared, copied := newParams(0), newParams(len(body))
			if reply != nil {
				shared.raw("reply", reply)
				copied.raw("reply", reply)
			}
			shared.share("body", body)
			copied.raw("body", body)
			// a value after the shared one goes behind it
			shared.raw("after", []byte(`[1, 2]`))
			copied.raw("after", []byte(`[1, 2]`))
			if shared.raw("broken", []byte(`{"a":`)) {
				t.Fatal("raw took a broken value after a shared one")
			}
			for _, method := range []string{"gatewayRequest", strings.Repeat("m", lineHead)} {
				sp, err := shared.with(small)
				if err != nil {
					t.Fatal(err)
				}
				cp, _ := copied.with(small)
				sr, err := callLine(42, method, sp)
				if err != nil {
					t.Fatal(err)
				}
				cr, _ := callLine(42, method, cp)
				if &sr.rest[0][0] != &body[0] {
					t.Fatal("the request was copied into its line")
				}
				got, want := lineOf(t, sr), lineOf(t, cr)
				if !bytes.Equal(got, want) {
					t.Fatalf("a shared line of %d bytes ends %q, a copied one of %d ends %q",
						len(got), got[len(got)-80:], len(want), want[len(want)-80:])
				}
			}
		}
	}
}

// What goes in a line as it stands: a long value with nothing in it that a
// reader of lines takes for the end of one.
func TestShareable(t *testing.T) {
	for name, tc := range map[string]struct {
		v    []byte
		want bool
	}{
		"compact":             {talkBody(shareMin, ""), true},
		"spaces and tabs":     {bytes.ReplaceAll(talkBody(shareMin, ""), []byte(`","`), []byte("\" ,\t\"")), true},
		"short":               {[]byte(`{"model":"m"}`), false},
		"a line feed":         {append(talkBody(shareMin, ""), '\n'), false},
		"a carriage return":   {append([]byte{'\r'}, talkBody(shareMin, "")...), false},
		"a line separator":    {talkBody(shareMin, `{"role":"user","content":"`+"\u2028"+`"},`), false},
		"paragraph separator": {talkBody(shareMin, `{"role":"user","content":"`+"\u2029"+`"},`), false},
		"an escaped line end": {talkBody(shareMin, `{"role":"user","content":"\n\r\u2028"},`), true},
	} {
		if !json.Valid(tc.v) {
			t.Fatalf("%s: the test's own body is not JSON", name)
		}
		if got := shareable(tc.v); got != tc.want {
			t.Errorf("%s: shareable %v, want %v", name, got, tc.want)
		}
	}
}

// Lines in pieces and lines in one, from many calls at once, reach the child
// one after the other, each whole.
func TestSharedLinesAreNotMixed(t *testing.T) {
	in := newWireIn(true)
	h, _ := newWireHost(t, in)
	body := talkBody(shareMin, "")
	const calls = 40
	done := make(chan error, calls)
	for i := range calls {
		go func() {
			p := newParams(0)
			if i%2 == 0 {
				p.share("body", body)
			} else {
				p.raw("body", []byte(`"short"`))
			}
			lp, _ := p.with(map[string]any{"i": i})
			r, err := callLine(int64(i), "m", lp)
			if err != nil {
				done <- err
				return
			}
			r.done = done
			h.out <- r
		}()
	}
	for range calls {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	in.mu.Lock()
	all := bytes.Join(in.lines, nil)
	in.mu.Unlock()
	seen := map[int64]bool{}
	for line := range bytes.Lines(all) {
		var got struct {
			ID     int64 `json:"id"`
			Params struct {
				Body json.RawMessage `json:"body"`
				I    int64           `json:"i"`
			} `json:"params"`
		}
		if err := json.Unmarshal(line, &got); err != nil {
			t.Fatalf("a line isn't a call: %v (%d bytes)", err, len(line))
		}
		want := body
		if got.ID%2 != 0 {
			want = []byte(`"short"`)
		}
		if got.Params.I != got.ID || !bytes.Equal(got.Params.Body, want) {
			t.Fatalf("call %d carries another's params", got.ID)
		}
		seen[got.ID] = true
	}
	if len(seen) != calls {
		t.Fatalf("%d of %d calls reached the child", len(seen), calls)
	}
}

// pipeGone is a child's stdin that takes n writes.
type pipeGone struct{ n, tried int }

func (p *pipeGone) Write(b []byte) (int, error) {
	if p.tried++; p.tried > p.n {
		return 0, errors.New("the pipe is gone")
	}
	return len(b), nil
}

// A line whose child goes away at any piece of it is a failed write, and
// nothing more of it is tried.
func TestSharedLineWriteFails(t *testing.T) {
	r := writeReq{b: []byte("a"), rest: [2][]byte{[]byte("b"), []byte("c\n")}}
	for n := range 3 {
		w := &pipeGone{n: n}
		if err := r.writeTo(w); err == nil || w.tried != n+1 {
			t.Errorf("a pipe gone after %d writes: %v after %d", n, err, w.tried)
		}
	}
	w := &pipeGone{n: 3}
	if err := r.writeTo(w); err != nil || w.tried != 3 {
		t.Errorf("a whole line: %v after %d writes", err, w.tried)
	}
}

// Hooks see a long request as it came and as it was accepted, however its
// bytes reached them, and one that isn't JSON never does.
func TestHooksSeeALongRequest(t *testing.T) {
	sandbox(t)
	out := filepath.Join(t.TempDir(), "seen.jsonl")
	gatewayFixture(t, `import fs from "node:fs";
const say = o => fs.appendFileSync(`+strconv.Quote(out)+`, JSON.stringify(o) + "\n");
export function onRequest(body, ctx) {
  say({at: "begin", body, valid: "Valid" in ctx || "valid" in ctx});
  if (body.rewrite) { body.rewritten = true; return body }
}
export function onResponse(reply, ctx) { say({at: "finish", body: ctx.request, reply, ok: ctx.success}) }`)
	if _, err := Plugins(t.Context()); err != nil {
		t.Fatal(err)
	}
	type said struct {
		At    string `json:"at"`
		Body  any    `json:"body"`
		Reply any    `json:"reply"`
		Valid bool   `json:"valid"`
	}
	read := func(name string, n int) []said {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			b, _ := os.ReadFile(out)
			if bytes.Count(b, []byte("\n")) >= n {
				var all []said
				for line := range bytes.Lines(b) {
					var s said
					if err := json.Unmarshal(line, &s); err != nil {
						t.Fatal(err)
					}
					all = append(all, s)
				}
				return all
			}
			if time.Now().After(end) {
				t.Fatalf("%s: the hooks said %d things, want %d", name, bytes.Count(b, []byte("\n")), n)
			}
		}
	}
	long := talkBody(200<<10, "")
	n := 0
	var h *host
	for name, body := range map[string][]byte{
		"compact":    long,
		"spaced":     bytes.ReplaceAll(long, []byte(`},{`), []byte("} ,\t{")),
		"indented":   bytes.ReplaceAll(long, []byte(`},{`), []byte("},\r\n  {")),
		"separators": talkBody(200<<10, `{"role":"user","content":"`+"\u2028 and \u2029"+`"},`),
		"rewritten":  append([]byte(`{"rewrite":true,`), long[1:]...),
		"short":      []byte(`{"model":"m"}`),
	} {
		for _, valid := range []bool{true, false} {
			run := GatewayBegin(t.Context(), body, GatewayContext{Valid: valid})
			if run == nil {
				t.Fatalf("%s: the hooks weren't run", name)
			}
			if h == nil {
				h = run.h
			} else if run.h != h {
				t.Fatalf("%s: another host serves it: a line spoiled the last one", name)
			}
			if !run.isOwn(run.Body) {
				t.Errorf("%s: the accepted request isn't the run's own: it is copied again with the reply", name)
			}
			run.Finish(t.Context(), []byte(`{"answer":1}`), true, run.Body)
			n += 2
			got := read(name, n)[n-2:]
			var want, accepted any
			json.Unmarshal(body, &want)
			json.Unmarshal(run.Body, &accepted)
			if got[0].At != "begin" || got[0].Valid || !reflect.DeepEqual(got[0].Body, want) {
				t.Errorf("%s: onRequest saw another request, or was told it is valid", name)
			}
			if got[1].At != "finish" || got[1].Reply == nil || !reflect.DeepEqual(got[1].Body, accepted) {
				t.Errorf("%s: onResponse saw another request than the accepted one", name)
			}
			if name == "rewritten" && reflect.DeepEqual(want, accepted) {
				t.Error("the rewriting hook changed nothing")
			}
		}
	}
	// cut short, and one whose rest would read as the call's own members
	for _, body := range [][]byte{long[:len(long)-1], append(bytes.Clone(long), `,"x":1`...)} {
		if run := GatewayBegin(t.Context(), body, GatewayContext{}); run != nil {
			t.Error("a request that isn't JSON reached the hooks")
		}
	}
	// one that isn't the run's own is checked, whatever its run began with
	run := GatewayBegin(t.Context(), long, GatewayContext{Valid: true})
	if run == nil || run.h != h {
		t.Fatal("the host is gone after a request that isn't JSON")
	}
	run.Finish(t.Context(), []byte(`{}`), true, bytes.Clone(long)[:len(long)-1])
	n += 2
	if got := read("cut short", n)[n-1]; got.Body != nil {
		t.Error("an accepted request that isn't JSON reached onResponse")
	}
	if run = GatewayBegin(t.Context(), long, GatewayContext{Valid: true}); run == nil || run.h != h {
		t.Fatal("a request that isn't JSON spoiled the host's line")
	}
	run.Close()
}

// A long request's bytes aren't copied for the hooks, as it comes nor with
// its reply: each was once on every turn of an agent's conversation.
func TestHooksCopyNoLongRequest(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	sandbox(t)
	gatewayFixture(t, `export function onRequest(){}
export function onResponse(){}`)
	if _, err := Plugins(t.Context()); err != nil {
		t.Fatal(err)
	}
	body := talkBody(4<<20, "")
	turn := func() {
		t.Helper()
		run := GatewayBegin(t.Context(), body, GatewayContext{Valid: true})
		if run == nil || run.Quiet {
			t.Fatalf("run %v", run)
		}
		run.Finish(t.Context(), []byte(`{}`), true, run.Body)
		// the finish is sent on its own: this one's answer comes after it
		if run = GatewayBegin(t.Context(), []byte(`{}`), GatewayContext{}); run == nil {
			t.Fatal("no run")
		}
		run.Close()
	}
	turn()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const turns = 3
	for range turns {
		turn()
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / turns; per > uint64(len(body))/4 {
		t.Fatalf("a turn of %d bytes allocated %d for its hooks", len(body), per)
	}
}
