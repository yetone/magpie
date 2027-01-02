package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// hooksLast is a package whose request hooks read only the last item.
const hooksLast = `{"magpie":{"hooks":"./request.js","hooksRead":"last"}}`

// hooksAll is one whose hooks read all of it.
const hooksAll = `{"magpie":{"hooks":"./request.js"}}`

// tellingHooks is a plugin whose hooks can say what they were given, one
// line of out a call.
func tellingHooks(t *testing.T, name, pkg, out, hooks string) string {
	t.Helper()
	return gatewayPackage(t, pkg, `import fs from "node:fs";
const say = (o) => fs.appendFileSync(`+strconv.Quote(out)+`, JSON.stringify({ name: `+strconv.Quote(name)+`, ...o }) + "\n");
`+hooks)
}

type hookSays struct {
	Name    string
	At      string
	Body    map[string]any
	Request map[string]any
	Has     bool
}

// saidBy waits for n lines of out and is them, in order.
func saidBy(t *testing.T, out string, n int) []hookSays {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		b, err := os.ReadFile(out)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if bytes.Count(b, []byte("\n")) >= n {
			var all []hookSays
			for line := range bytes.Lines(b) {
				var s hookSays
				if err := json.Unmarshal(line, &s); err != nil {
					t.Fatal(err)
				}
				all = append(all, s)
			}
			if len(all) != n {
				t.Fatalf("the hooks said %d things, want %d", len(all), n)
			}
			return all
		}
		if time.Now().After(end) {
			t.Fatalf("the hooks said %d things, want %d", bytes.Count(b, []byte("\n")), n)
		}
	}
}

const sayBoth = `export function onRequest(body) { say({ at: "begin", body }) }
export function onResponse(reply, ctx) { say({ at: "finish", has: "request" in ctx, request: ctx.request }) }`

// marked is wholeBody as the gateway cuts it for hooks that read the last
// item, and a mark: the host's own cut has none.
const marked = `{"model":"m","tools":[{"name":"t"}],"marked":true,"messages":[{"role":"tool","content":"two"}]}`

var wholeBody = []byte(`{"model":"m","tools":[{"name":"t"}],"messages":[{"role":"user","content":"one"},{"role":"tool","content":"two"}]}`)

func asMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestHooksReadLast: hooks whose packages all say they read only the last
// item (magpie.hooksRead "last") are sent that and no more, when the request
// begins and when it ends, and the run keeps no request for them. One hook
// that doesn't say so has everybody's whole request sent, and is given it
// whole itself, with the reply too.
func TestHooksReadLast(t *testing.T) {
	sandbox(t)
	out := filepath.Join(t.TempDir(), "said.jsonl")
	tellingHooks(t, "last", hooksLast, out, sayBoth)
	asked := 0
	info := GatewayContext{Last: func() []byte { asked++; return []byte(marked) }}
	run := GatewayBegin(t.Context(), wholeBody, info)
	if run == nil {
		t.Fatal("the hooks weren't run")
	}
	if asked != 1 || !run.Forgets || run.Quiet || run.begun != nil || string(run.Body) != string(wholeBody) {
		t.Fatalf("asked for the last item %d times; forgets %v, quiet %v, begun %d bytes, body %s", asked, run.Forgets, run.Quiet, len(run.begun), run.Body)
	}
	run.Finish(t.Context(), json.RawMessage(`{"answer":1}`), true)
	said := saidBy(t, out, 2)
	if !reflect.DeepEqual(said[0].Body, asMap(t, []byte(marked))) {
		t.Errorf("the hook was given %v", said[0].Body)
	}
	if said[1].At != "finish" || said[1].Has {
		t.Errorf("with the reply: %+v", said[1])
	}

	// nothing to tell the last item by: the whole request goes, and the host
	// cuts it
	run = GatewayBegin(t.Context(), wholeBody, GatewayContext{Last: func() []byte { return nil }})
	if run == nil || !run.Forgets {
		t.Fatalf("run %+v", run)
	}
	run.Close()
	cut := asMap(t, []byte(strings.Replace(marked, `"marked":true,`, "", 1)))
	if said = saidBy(t, out, 3); !reflect.DeepEqual(said[2].Body, cut) {
		t.Errorf("a whole request reached the hook as %v", said[2].Body)
	}

	// a second hook that reads everything
	tellingHooks(t, "whole", hooksAll, out, sayBoth)
	asked = 0
	run = GatewayBegin(t.Context(), wholeBody, info)
	if run == nil {
		t.Fatal("the hooks weren't run")
	}
	if asked != 0 || run.Forgets || !run.isOwn(run.Body) {
		t.Fatalf("asked for the last item %d times; forgets %v, its own body %v", asked, run.Forgets, run.isOwn(run.Body))
	}
	run.Finish(t.Context(), json.RawMessage(`{"answer":1}`), true, run.Body)
	for _, s := range saidBy(t, out, 7)[3:] {
		whole := asMap(t, wholeBody)
		switch {
		case s.At == "begin" && s.Name == "last" && !reflect.DeepEqual(s.Body, cut),
			s.At == "begin" && s.Name == "whole" && !reflect.DeepEqual(s.Body, whole),
			s.At == "finish" && s.Name == "last" && s.Has,
			s.At == "finish" && s.Name == "whole" && !reflect.DeepEqual(s.Request, whole):
			t.Errorf("%+v", s)
		}
	}
}

// TestHooksReadLastOfEachProtocol: the last item is that of the list each
// protocol keeps its conversation in. What isn't a list goes as it is.
func TestHooksReadLastOfEachProtocol(t *testing.T) {
	sandbox(t)
	out := filepath.Join(t.TempDir(), "said.jsonl")
	tellingHooks(t, "last", hooksLast, out, `export function onRequest(body) { say({ at: "begin", body }) }`)
	n := 0
	for in, want := range map[string]string{
		`{"messages":[1,{"a":[2,3]}],"x":[1,2]}`:       `{"messages":[{"a":[2,3]}],"x":[1,2]}`,
		`{"input":[1,2,[3,4]],"instructions":"i"}`:     `{"input":[[3,4]],"instructions":"i"}`,
		`{"contents":[{"parts":[1,2]},{"parts":[3]}]}`: `{"contents":[{"parts":[3]}]}`,
		`{"input":"all of it","model":"m"}`:            `{"input":"all of it","model":"m"}`,
		`{"messages":[]}`:                              `{"messages":[]}`,
		`{"model":"m"}`:                                `{"model":"m"}`,
	} {
		run := GatewayBegin(t.Context(), []byte(in), GatewayContext{})
		if run == nil {
			t.Fatalf("%s: the hooks weren't run", in)
		}
		if !run.Quiet || !run.Forgets {
			t.Errorf("%s: quiet %v, forgets %v", in, run.Quiet, run.Forgets)
		}
		run.Close()
		n++
		if got := saidBy(t, out, n)[n-1].Body; !reflect.DeepEqual(got, asMap(t, []byte(want))) {
			t.Errorf("%s: the hook was given %v", in, got)
		}
	}
}

// TestHookReadingLastWritesNoRequest: a hook given only the last item can't
// say what the request becomes. One that returns a body has failed: the
// request goes as it came, and the hook is told of no reply.
func TestHookReadingLastWritesNoRequest(t *testing.T) {
	sandbox(t)
	out := filepath.Join(t.TempDir(), "said.jsonl")
	tellingHooks(t, "writes", hooksLast, out, `export function onRequest(body) { body.messages.push("more"); return body }
export function onResponse() { say({ at: "finish" }) }`)
	tellingHooks(t, "after", hooksLast, out, sayBoth)
	run := GatewayBegin(t.Context(), wholeBody, GatewayContext{})
	if run == nil {
		t.Fatal("the hooks weren't run")
	}
	if string(run.Body) != string(wholeBody) || !run.Forgets {
		t.Fatalf("forgets %v, body %s", run.Forgets, run.Body)
	}
	run.Finish(t.Context(), json.RawMessage(`{}`), true)
	for _, s := range saidBy(t, out, 2) {
		if s.Name != "after" {
			t.Errorf("%+v", s)
		}
	}
}

// TestHookLoadedBeforeItReadLast: a package.json on the disk can say "last"
// while the host still runs the hook it loaded before, one that reads the
// whole request. The host says so, runs nothing, and is sent all of it.
func TestHookLoadedBeforeItReadLast(t *testing.T) {
	sandbox(t)
	out := filepath.Join(t.TempDir(), "said.jsonl")
	dir := tellingHooks(t, "older", hooksAll, out, sayBoth)
	run := GatewayBegin(t.Context(), wholeBody, GatewayContext{})
	if run == nil {
		t.Fatal("the hooks weren't run")
	}
	h := run.h
	run.Close()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(hooksLast), 0o644); err != nil {
		t.Fatal(err)
	}
	lookAgain()
	asked := 0
	run = GatewayBegin(t.Context(), wholeBody, GatewayContext{Last: func() []byte { asked++; return []byte(marked) }})
	if run == nil {
		t.Fatal("the hooks weren't run")
	}
	defer run.Close()
	if run.h != h || asked != 1 {
		t.Fatalf("the same host %v, asked for the last item %d times: nothing was tried", run.h == h, asked)
	}
	if run.Forgets || !run.isOwn(run.Body) {
		t.Errorf("forgets %v, its own body %v", run.Forgets, run.isOwn(run.Body))
	}
	if said := saidBy(t, out, 2); !reflect.DeepEqual(said[1].Body, asMap(t, wholeBody)) {
		t.Errorf("a hook that reads the whole request was given %v", said[1].Body)
	}
}

// TestReadsLast: only "last" is an answer.
func TestReadsLast(t *testing.T) {
	for pkg, want := range map[string]bool{
		hooksLast: true, hooksAll: false, `{}`: false, `{"magpie":{"hooksRead":" last "}}`: true,
		`{"magpie":{"hooksRead":"all"}}`: false, `{"magpie":{"hooksRead":["last"]}}`: false, `{"hooksRead":"last"}`: false, `no json`: false,
	} {
		if got := readsLast([]byte(pkg)); got != want {
			t.Errorf("%s: %v", pkg, got)
		}
	}
}
