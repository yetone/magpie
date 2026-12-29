package library

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// heldAfter is what f left in memory, in bytes, while what it gave is
// still in use.
func heldAfter(f func() any) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	kept := f()
	runtime.GC()
	runtime.ReadMemStats(&b)
	runtime.KeepAlive(kept)
	if b.HeapAlloc < a.HeapAlloc {
		return 0
	}
	return b.HeapAlloc - a.HeapAlloc
}

// pagedServer lists page(n) as the tools of its n-th page, and always
// names one after it.
func pagedServer(t *testing.T, page func(n int) string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Cursor string `json:"cursor"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		if r.Method != http.MethodPost || len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if m.Method == "initialize" {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"p","version":"1"}}}`, m.ID)
			return
		}
		n := 0
		fmt.Sscanf(m.Params.Cursor, "c%d", &n)
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[%s],"nextCursor":"c%d"}}`, m.ID, page(n), n+1)
	}))
	t.Cleanup(s.Close)
	return s
}

func listedBy(t *testing.T, s *httptest.Server) (tools []map[string]json.RawMessage, held uint64, took time.Duration) {
	t.Helper()
	b := &backend{s: &Server{Name: "p", Transport: "http", URL: s.URL}}
	t.Cleanup(b.stop)
	at := time.Now()
	held = heldAfter(func() any {
		ts, err := b.listAll(t.Context())
		t.Logf("%d tools, %v", len(ts), err)
		tools = ts
		return ts
	})
	return tools, held, time.Since(at)
}

// A tool of two bytes, {}, takes a map: a server's list of nothing but
// them is refused before one is made.
func TestAnMCPServersEmptyToolsAreNotHeld(t *testing.T) {
	hubSandbox(t)
	page := strings.TrimSuffix(strings.Repeat("{},", 1_000_000), ",")
	tools, held, _ := listedBy(t, pagedServer(t, func(int) string { return page }))
	if held > 32<<20 {
		t.Errorf("%d tools of two bytes are held in %d MB", len(tools), held>>20)
	}
}

// So is one of tools with very many members.
func TestAnMCPToolsManyMembersAreNotHeld(t *testing.T) {
	hubSandbox(t)
	var b strings.Builder
	b.WriteString(`{"name":"wide"`)
	for i := range 500_000 {
		fmt.Fprintf(&b, `,"%x":0`, i)
	}
	b.WriteString("}")
	_, held, _ := listedBy(t, pagedServer(t, func(int) string { return b.String() }))
	if held > 32<<20 {
		t.Errorf("a tool of %d MB is held in %d MB", b.Len()>>20, held>>20)
	}
}

// Every page of a list is bounded; so are they together, and the tools of
// the pages before are kept.
func TestAnMCPServersPagesAreHeldInBounds(t *testing.T) {
	hubSandbox(t)
	long := strings.Repeat("d", 8<<20)
	tools, held, _ := listedBy(t, pagedServer(t, func(n int) string {
		return fmt.Sprintf(`{"name":"t%d","description":"%s","inputSchema":{"type":"object"}}`, n, long)
	}))
	if held > 40<<20 || len(tools) == 0 {
		t.Errorf("%d tools are held in %d MB", len(tools), held>>20)
	}
}

// The arguments a tool's schema has sent as headers too are kept by where
// they are in it: a schema nested thousands deep, one at each level, was
// kept as the square of its depth.
func TestAnMCPToolsDeepHeadersAreNotHeld(t *testing.T) {
	const deep = 2000
	var b strings.Builder
	for i := range deep {
		fmt.Fprintf(&b, `"properties":{"h%d":{"type":"string","x-mcp-header":"h%d"},"a":{`, i, i)
	}
	schema := "{" + b.String() + strings.Repeat("}}", deep) + "}"
	var tools []string
	for i := range 10 {
		tools = append(tools, fmt.Sprintf(`{"name":"deep%d","inputSchema":%s}`, i, schema))
	}
	tools = append(tools, `{"name":"plain","inputSchema":{"type":"object","properties":{"where":{"type":"object","properties":{"region":{"type":"string","x-mcp-header":"Region"}}}}}}`)
	list := `{"tools":[` + strings.Join(tools, ",") + `]}`
	c := &httpSession{s: &Server{Name: "deep"}}
	at := time.Now()
	var out json.RawMessage
	held := heldAfter(func() any {
		out = c.headerTools([]byte(`{"method":"tools/list"}`), json.RawMessage(list))
		return c
	})
	t.Logf("%d KB, %v", len(list)>>10, time.Since(at))
	if held > 16<<20 {
		t.Errorf("a list of %d KB left %d MB", len(list)>>10, held>>20)
	}
	if hp := c.params["plain"]; len(hp) != 1 || hp[0].name != "Region" || strings.Join(hp[0].path, ".") != "where.region" {
		t.Errorf("plain's headers are %+v", hp)
	}
	if !strings.Contains(string(out), `"plain"`) {
		t.Error("plain is left out")
	}
}

// Every page's headers are kept until the tools are listed again: names of
// 512 KB, twenty to a page, took 100 MB over ten pages.
func TestAnMCPServersLongHeadersAreNotHeld(t *testing.T) {
	c := &httpSession{s: &Server{Name: "long"}}
	held := heldAfter(func() any {
		for page := range 10 {
			var tools []string
			if page == 0 {
				tools = append(tools, `{"name":"plain","inputSchema":{"type":"object","properties":{"region":{"type":"string","x-mcp-header":"Region"}}}}`)
			}
			for i := range 20 {
				tools = append(tools, fmt.Sprintf(`{"name":"t%d-%d","inputSchema":{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"%s"}}}}`, page, i, strings.Repeat("h", 512<<10)))
			}
			ask := `{"method":"tools/list"}`
			if page > 0 {
				ask = fmt.Sprintf(`{"method":"tools/list","params":{"cursor":"%d"}}`, page)
			}
			c.headerTools([]byte(ask), json.RawMessage(`{"tools":[`+strings.Join(tools, ",")+`]}`))
		}
		return c
	})
	if held > 16<<20 {
		t.Errorf("ten pages of tools left %d MB", held>>20)
	}
	if hp := c.params["plain"]; len(hp) != 1 || hp[0].name != "Region" {
		t.Errorf("plain's headers are %+v", hp)
	}
}

// A call on its way reads which arguments go in headers while the server's
// tools are listed again: the list is another one, not the one being read.
// Go may end the whole process for a map written while it is read; only the
// race detector sees it each time.
func TestListingAgainWhileACallIsSent(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	defer up.Close()
	var tools []string
	for i := range 500 {
		tools = append(tools, fmt.Sprintf(`{"name":"t%d","inputSchema":{"type":"object","properties":{"region":{"type":"string","x-mcp-header":"Region"}}}}`, i))
	}
	list := json.RawMessage(`{"tools":[` + strings.Join(tools, ",") + `]}`)
	c := &httpSession{s: &Server{Name: "again", Transport: "http", URL: up.URL}, version: "2026-07-28"}
	c.headerTools([]byte(`{"method":"tools/list"}`), list)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				c.headerTools([]byte(`{"method":"tools/list","params":{"cursor":"c1"}}`), list)
			}
		}
	}()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "t1", "arguments": map[string]any{"region": "eu"},
		"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28"}}})
	for range 300 {
		res, err := c.post(t.Context(), body)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	close(stop)
	<-done
}

// What a server refuses in is shown and kept with its check: its first
// words, not the megabytes there may be of them.
func TestAnMCPServersLongRefusalIsCut(t *testing.T) {
	hubSandbox(t)
	long := strings.Repeat("é", 2<<20)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&m)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32603,"message":"no: %s"}}`, m.ID, long)
	}))
	defer up.Close()
	h := CheckServer(t.Context(), &Server{Name: "long", Transport: "http", URL: up.URL})
	if h.State != "error" || !strings.Contains(h.Detail, "no: é") {
		t.Fatalf("the check says %s, %s, %.80q", h.State, h.Why, h.Detail)
	}
	if len(h.Detail) > 8<<10 || !utf8.ValidString(h.Detail) {
		t.Errorf("the check keeps %d bytes of it", len(h.Detail))
	}
}

// A call's result may ask the user for anything it likes, by name: a
// thousand questions at once are put to no one.
func TestAnMCPCallAsksTheUserSoMuch(t *testing.T) {
	asks := func(n int) (asked int, err error) {
		var qs []string
		for i := range n {
			qs = append(qs, fmt.Sprintf(`"q%d":{"method":"elicitation/create","params":{}}`, i))
		}
		r := inputRequiredOf(json.RawMessage(`{"resultType":"input_required","inputRequests":{` + strings.Join(qs, ",") + `}}`))
		if r == nil {
			t.Fatal("it isn't read as asking for input")
		}
		ctx := withNotes(t.Context(), &callNotes{ctx: t.Context(), ask: func(context.Context, string, json.RawMessage) (json.RawMessage, json.RawMessage, error) {
			asked++
			return json.RawMessage(`{"action":"accept"}`), nil, nil
		}})
		_, err = r.answer(ctx)
		return asked, err
	}
	if n, err := asks(1000); n != 0 || err == nil {
		t.Errorf("the user was asked %d questions, %v", n, err)
	}
	if n, err := asks(5); n != 5 || err != nil {
		t.Errorf("of 5 questions the user was asked %d, %v", n, err)
	}
}
