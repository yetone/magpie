package tuitools

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The callback's far end is magpie's gateway, net/http's server: post reads
// each way it answers (a length, chunks when the answer outgrows its
// buffer or is flushed, to EOF from a server that closes) and sends what
// net/http's client sent (POST, the path, JSON with its length).
func TestPostReadsEveryAnswer(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 1<<14) // 256 KB: chunked
	var got struct {
		method, path, ctype string
		length              int64
		body                []byte
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path, got.ctype, got.length = r.Method, r.URL.Path, r.Header.Get("Content-Type"), r.ContentLength
		got.body, _ = io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/small/tok":
			_ = json.NewEncoder(w).Encode(map[string]any{"content": "ok"})
		case "/big/tok":
			_ = json.NewEncoder(w).Encode(map[string]any{"content": big})
		case "/flushed/tok":
			w.Write([]byte(`{"content":`))
			w.(http.Flusher).Flush()
			w.Write([]byte(`"later"}`))
		case "/ended/tok":
			http.Error(w, "unknown or expired Claude run", http.StatusNotFound)
		case "/eof/tok":
			c, rw, _ := w.(http.Hijacker).Hijack()
			rw.WriteString("HTTP/1.0 200 OK\r\nContent-Type: application/json\r\n\r\n{\"content\":\"to eof\"}")
			rw.Flush()
			c.Close()
		}
	}))
	defer srv.Close()
	payload := []byte(`{"tool_call_id":"toolu_1","name":"read","arguments":{"path":"` + big + `"}}`)
	for _, c := range []struct {
		path   string
		status int
		want   string
	}{
		{"/small/tok", 200, `{"content":"ok"}` + "\n"},
		{"/big/tok", 200, `{"content":"` + big + `"}` + "\n"},
		{"/flushed/tok", 200, `{"content":"later"}`},
		{"/ended/tok", 404, "unknown or expired Claude run\n"},
		{"/eof/tok", 200, `{"content":"to eof"}`},
	} {
		status, body, err := post(srv.URL+c.path, payload)
		if err != nil || status != c.status || string(body) != c.want {
			t.Errorf("%s: %d %v, body %d bytes %.60q; want %d, %d bytes", c.path, status, err, len(body), body, c.status, len(c.want))
		}
		if got.method != "POST" || got.path != c.path || got.ctype != "application/json" || got.length != int64(len(payload)) || !bytes.Equal(got.body, payload) {
			t.Errorf("%s: the server got %s %s %q length %d, %d bytes", c.path, got.method, got.path, got.ctype, got.length, len(got.body))
		}
	}
	if _, _, err := post("https://127.0.0.1:1/tok", payload); err == nil {
		t.Error("an https callback was taken")
	}
}

// The bridge takes net/http's client and post alike, a call of any size,
// and answers either with the whole result.
func TestBridgeBigCallBothClients(t *testing.T) {
	big := strings.Repeat("x", 3<<20)
	calls := make(chan Call, 4)
	b, err := NewBridge(json.RawMessage(`[{"name":"read","inputSchema":{"type":"object"}}]`), func(c Call) { calls <- c }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	go func() {
		for c := range calls {
			var a struct{ Path string }
			_ = json.Unmarshal(c.Arguments, &a)
			_ = b.Answer(Result{ID: c.ID, Content: json.RawMessage(`"` + a.Path + `"`)})
		}
	}()
	defer close(calls)
	cb, err := os.ReadFile(b.callbackFile())
	if err != nil {
		t.Fatal(err)
	}
	url := strings.TrimSpace(string(cb))
	payload := []byte(`{"name":"read","arguments":{"path":"` + big + `"}}`)
	want := `{"content":[{"text":"` + big + `","type":"text"}]}` + "\n"

	status, body, err := post(url, payload)
	if err != nil || status != 200 || string(body) != want {
		t.Errorf("post: %d %v, %d bytes, want %d", status, err, len(body), len(want))
	}
	res, err := http.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != want || res.Header.Get("Content-Type") != "application/json" {
		t.Errorf("net/http: %d %q, %d bytes, want %d", res.StatusCode, res.Header.Get("Content-Type"), len(body), len(want))
	}
	status, body, _ = post(url, []byte(`{"arguments":{}}`))
	if status != 400 || string(body) != "not a tool call\n" {
		t.Errorf("a call without a name: %d %q", status, body)
	}
}
