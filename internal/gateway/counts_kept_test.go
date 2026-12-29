package gateway

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A vendor that says its counts with every event of a reply's thinking takes
// no more memory for each: they are kept until the reply says something, and
// a gigabyte of them, which a stream may be, was tens of gigabytes kept.
func TestCountsSaidOverAreKeptOnce(t *testing.T) {
	fresh(t)
	noRests()
	const many = 100_000
	read := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		think := func(s string) {
			io.WriteString(w, `data: {"id":"c","choices":[{"index":0,"delta":{"reasoning_content":"`+s+`"}}]}`+"\n\n")
			w.(http.Flusher).Flush()
		}
		think("thebeginning")
		for range many / 100 {
			io.WriteString(w, strings.Repeat(`data: {"usage":{"prompt_tokens":9,"completion_tokens":1}}`+"\n\n", 100))
		}
		think("allofthemcame")
		select {
		case <-read:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, `data: {"id":"c","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()
	defer up.CloseClientConnections()
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Chat: up.URL + "/v1", Key: "k", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(New().Handler())
	defer gw.Close()
	defer gw.CloseClientConnections()
	res, err := http.Post(gw.URL+"/v1/messages", "application/json",
		strings.NewReader(`{"model":"fake/m1","stream":true,"max_tokens":1000,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	limit := time.AfterFunc(time.Minute, func() { res.Body.Close() })
	defer limit.Stop()
	in := bufio.NewReader(res.Body)
	until := func(word string) string {
		t.Helper()
		var all strings.Builder
		for {
			line, err := in.ReadString('\n')
			all.WriteString(line)
			if word != "" && strings.Contains(line, word) || word == "" && err == io.EOF {
				return all.String()
			}
			if err != nil {
				t.Fatalf("%v before %q: %.600s", err, word, all.String())
			}
		}
	}
	held := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	until("thebeginning")
	before := held()
	until("allofthemcame")
	grew := (held() - before) >> 20
	t.Logf("%d counts read, %d MB more held", many, grew)
	if grew > 16 {
		t.Errorf("%d counts of a reply that said nothing yet hold %d MB", many, grew)
	}
	close(read)
	if got := until(""); !strings.Contains(got, "hello") || !strings.Contains(got, `"output_tokens":1`) {
		t.Errorf("the reply after them: %.600s", got)
	}
}
