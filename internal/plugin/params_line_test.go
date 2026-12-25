package plugin

import (
	"bytes"
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// hookBody is a request a gateway hook sees: a long conversation, with
// whitespace json.Marshal would have taken out, HTML characters, and
// now and then the line separators it would have escaped.
func hookBody(turns int) []byte {
	var b strings.Builder
	b.WriteString("{\n  \"model\": \"m\", \"messages\": [")
	for i := range turns {
		if i > 0 {
			b.WriteString(", ")
		}
		sep := ""
		if i%100 == 1 {
			sep = "\u2028 — \u2029"
		}
		b.WriteString(`{"role": "user", "content": "` + strings.Repeat(`a <b> & é line `, 60) + sep + "\"}")
	}
	b.WriteString("]\n}")
	return []byte(b.String())
}

// escapeSeps writes the separators as json.Marshal does, and leaves
// every other character, ones that start with the same bytes too.
func TestEscapeSeps(t *testing.T) {
	for _, s := range []string{"", "x", "\u2028", "\u2029", "a\u2028b\u2029c", "—\u2028—", "\u2028\u2028\u2029—", "é—…"} {
		v, _ := json.Marshal(s)
		raw := append([]byte(`"k":`), `"`+s+`"`...)
		got := escapeSeps(bytes.Clone(raw), 4)
		if string(got) != `"k":`+string(v) {
			t.Errorf("escapeSeps(%q) = %s, want %s", s, got[4:], v)
		}
	}
}

// A call built through paramsBuf is a line whose JSON reads back as the
// json.Marshal line it replaces, and has no line break or U+2028 in it.
func TestParamsLineAsMarshal(t *testing.T) {
	info := map[string]any{"agent": "codex", "path": "/v1/responses"}
	for _, body := range [][]byte{hookBody(3), []byte(`{}`), []byte(` { "a" : [ 1 , "x" ] } `)} {
		p := newParams(len(body))
		if !p.raw("body", body) {
			t.Fatalf("raw refused %s", body)
		}
		lp, err := p.with(map[string]any{"operation": "begin", "context": info})
		if err != nil {
			t.Fatal(err)
		}
		gotLine, err := callLine(42, "gatewayRequest", lp)
		if err != nil {
			t.Fatal(err)
		}
		wantLine, err := callLine(42, "gatewayRequest", map[string]any{"operation": "begin", "body": json.RawMessage(body), "context": info})
		if err != nil {
			t.Fatal(err)
		}
		got, want := lineOf(t, gotLine), lineOf(t, wantLine)
		var g, w any
		if err := json.Unmarshal(got, &g); err != nil {
			t.Fatalf("%v: %q", err, got)
		}
		json.Unmarshal(want, &w)
		if !reflect.DeepEqual(g, w) {
			t.Fatalf("line %s\nwant %s", got, want)
		}
		if bytes.IndexByte(got, '\n') != len(got)-1 || bytes.ContainsAny(got, "\r\u2028\u2029") {
			t.Fatalf("line breaks inside %q", got)
		}
	}
	// a finish with no request, and with a reply that isn't JSON
	p := newParams(0)
	if p.raw("reply", []byte(`{"a":`)) {
		t.Fatal("raw took a broken reply")
	}
	p.raw("reply", nil)
	lp, _ := p.with(map[string]any{"success": false})
	req, _ := callLine(7, "gatewayRequest", lp)
	line := lineOf(t, req)
	if string(line) != `{"id":7,"method":"gatewayRequest","params":{"reply":null,"success":false}}`+"\n" {
		t.Fatalf("line %q", line)
	}
	lp, _ = newParams(0).with(map[string]any{})
	req, _ = callLine(8, "m", lp)
	if line = lineOf(t, req); string(line) != `{"id":8,"method":"m","params":{}}`+"\n" {
		t.Fatalf("empty params line %q", line)
	}
}

// A hook's request is copied once into the line that carries it: through
// json.Marshal it was some five times its size on every request.
func TestParamsLineCopiesTheBodyOnce(t *testing.T) {
	body := hookBody(400)
	build := func() {
		p := newParams(len(body))
		p.raw("body", body)
		lp, _ := p.with(map[string]any{"operation": "begin", "context": map[string]any{"agent": "codex"}})
		callLine(1, "gatewayRequest", lp)
	}
	build()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const runs = 5
	for range runs {
		build()
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / runs; per > uint64(len(body))*3/2 {
		t.Fatalf("a %d-byte body's line allocated %d bytes", len(body), per)
	}
}

func BenchmarkGatewayBeginLine(b *testing.B) {
	body := hookBody(400)
	info := map[string]any{"agent": "codex"}
	b.Run("marshal", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			callLine(1, "gatewayRequest", map[string]any{"operation": "begin", "body": json.RawMessage(body), "context": info})
		}
	})
	b.Run("params", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			p := newParams(len(body))
			p.raw("body", body)
			lp, _ := p.with(map[string]any{"operation": "begin", "context": info})
			callLine(1, "gatewayRequest", lp)
		}
	})
	talk := talkBody(len(body), "")
	b.Run("shared", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if !shareable(talk) {
				b.Fatal("copied")
			}
			p := newParams(0)
			p.share("body", talk)
			lp, _ := p.with(map[string]any{"operation": "begin", "context": info})
			callLine(1, "gatewayRequest", lp)
		}
	})
	b.Run("copied", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			p := newParams(len(talk))
			p.raw("body", talk)
			lp, _ := p.with(map[string]any{"operation": "begin", "context": info})
			callLine(1, "gatewayRequest", lp)
		}
	})
}
