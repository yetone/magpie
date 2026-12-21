package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
)

// crsStreamOnly is a claude-relay-service Responses endpoint as
// Cyrus_4433 on X met it: "2 个模型中有 2 个没有响应；gpt-6-sol: 400 ·
// Stream must be set to true", for a request that didn't ask for a stream.
func crsStreamOnly(t *testing.T, plain bool) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, string(b))
		mu.Unlock()
		if !gjson.GetBytes(b, "stream").Bool() {
			rw.WriteHeader(http.StatusBadRequest)
			if plain {
				_, _ = io.WriteString(rw, "Stream must be set to true")
			} else {
				_, _ = io.WriteString(rw, `{"error":{"message":"Stream must be set to true","type":"invalid_request_error"}}`)
			}
			return
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(rw, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"r\"}}\n\n"+
			"event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

func sandboxHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
}

// A key provider's model test is streamed by default, and held whole
// when StreamOff is on even if the vendor's words would otherwise make
// the probe retry streamed.
func TestProbeStreamsUnlessHeldWhole(t *testing.T) {
	for _, c := range []struct {
		plain, streamOff, ok bool
		on, off              int
	}{
		{plain: false, ok: true, on: 2},
		{plain: true, ok: true, on: 2},
		{plain: false, streamOff: true, off: 2},
	} {
		sandboxHome(t)
		srv, asked := crsStreamOnly(t, c.plain)
		p := Provider{ID: "relay", Name: "My Relay", Responses: srv.URL + "/v1", Key: "k",
			Models: []string{"gpt-6-sol", "gpt-6.1-sol"}, StreamOff: c.streamOff}
		rs := p.TestModels(context.Background(), []string{"gpt-6-sol", "gpt-6.1-sol"})
		if len(rs) == 0 {
			t.Fatalf("%+v: no results", c)
		}
		for _, r := range rs {
			if r.OK != c.ok {
				t.Errorf("%+v: %+v", c, r)
			}
		}
		on, off := 0, 0
		for _, b := range asked() {
			if gjson.Get(b, "stream").Bool() {
				on++
			} else {
				off++
			}
		}
		if on != c.on || off != c.off {
			t.Errorf("%+v: %d streamed, %d not: %v", c, on, off, asked())
		}
	}
}

// Protocol detection probes the same way, so a stream-only Responses
// endpoint is found.
func TestDetectFindsAStreamOnlyBackend(t *testing.T) {
	sandboxHome(t)
	srv, asked := crsStreamOnly(t, false)
	p := Provider{ID: "relay", Name: "My Relay", Responses: srv.URL + "/v1", Key: "k"}
	ds, err := p.Detect(context.Background(), srv.URL+"/v1", "gpt-6-sol")
	if err != nil {
		t.Fatal(err)
	}
	ok := false
	for _, d := range ds {
		if d.Protocol == Responses && d.OK {
			ok = true
		}
	}
	if !ok {
		t.Errorf("%+v", ds)
	}
	responses := 0
	for _, body := range asked() {
		if !gjson.Get(body, "input").Exists() {
			continue
		}
		responses++
		if !gjson.Get(body, "stream").Bool() {
			t.Errorf("Responses probe was not streamed: %s", body)
		}
	}
	if responses != 1 {
		t.Errorf("asked %d Responses probes, want one: %v", responses, asked())
	}
}

func TestStreamRequired(t *testing.T) {
	for msg, want := range map[string]bool{
		"Stream must be set to true":                          true,
		`{"error":{"message":"stream must be true"}}`:         true,
		"400 · Stream must be set to true":                    true,
		"This endpoint only supports streaming":               true,
		"streaming is required":                               true,
		"non-streaming is not supported":                      true,
		"This provider does not support non-streaming calls":  true,
		"stream=false is not supported":                       true,
		"requests must use streaming":                         true,
		"该供应商不支持非流式请求":                                        true,
		"当前渠道仅支持流式输出":                                         true,
		"必须开启流式传输":                                            true,
		"max_tokens must be at most 8":                        false,
		"stream_options is only allowed when stream is true.": false,
		"model not found":                                     false,
	} {
		if got := StreamRequired([]byte(msg)); got != want {
			t.Errorf("%q: %v", msg, got)
		}
	}
}
