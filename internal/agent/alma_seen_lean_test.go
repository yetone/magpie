package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// almaProvidersBody is an answer shaped as Alma's /api/providers: a few
// providers, one offering hundreds of models with their capabilities,
// models kept as ids or as objects, and plugin providers stamped with
// when they changed. All made up.
func almaProvidersBody(stamp int64) []byte {
	var b strings.Builder
	b.WriteString(`[`)
	b.WriteString(`{"id":"mg","name":"magpie","type":"custom","baseURL":"http://127.0.0.1:3425/v1","apiKey":"sk-made-up","models":["a","b"],"availableModels":[`)
	for i := range 120 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":"magpie/model-%d","name":"Model %d","contextWindow":200000,"capabilities":{"vision":true,"functionCalling":true,"reasoning":%v}}`, i, i, i%2 == 0)
	}
	b.WriteString(`],"isResponseAPI":false,"customHeaders":{},"acpArgs":[]},`)
	b.WriteString(`{"id":"relay","name":"Relay","type":"openai","baseURL":"https://relay.example/v1","apiKey":"sk-other","models":[{"id":"gpt-x","name":"GPT X","enabled":true,"capabilityOverrides":{"vision":false}}],"availableModels":[`)
	for i := range 600 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":"vendor/model-%d","name":"Vendor model %d","owned_by":"vendor","pricing":{"prompt":"0.000001","completion":"0.000002"},"architecture":{"modality":"text+image->text","input_modalities":["text","image"]}}`, i, i)
	}
	b.WriteString(`]},`)
	b.WriteString(`{"id":"deepseek","name":"DeepSeek","type":"deepseek","baseURL":"","models":[],"availableModels":[{"id":"deepseek-chat"}]},`)
	fmt.Fprintf(&b, `{"id":"plugin:one","name":"One","type":"plugin","enabled":true,"createdAt":1765000000000,"updatedAt":%d,"models":["x"],"availableModels":[{"id":"x"}],"accounts":[{"id":"acc","label":"made up"}]},`, stamp)
	fmt.Fprintf(&b, `{"id":"plugin:two","name":"Two","type":"plugin","enabled":false,"updatedAt":%d,"models":[],"availableModels":[]}`, stamp+1)
	b.WriteString(`]`)
	return []byte(b.String())
}

// A look reads of each of Alma's providers what a whole decode reads,
// and finds magpie's among them the same.
func TestAlmaSeenReadsWhatAWholeDecodeDoes(t *testing.T) {
	body := almaProvidersBody(1765000000123)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.Write(body) }))
	t.Cleanup(srv.Close)
	oldAPI, oldFor := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, 0
	t.Cleanup(func() { almaAPI, almaReadFor = oldAPI, oldFor })

	var whole []almaProvider
	if err := json.Unmarshal(body, &whole); err != nil {
		t.Fatal(err)
	}
	seen, err := almaProvidersSeen()
	if err != nil || len(seen) != len(whole) {
		t.Fatalf("%v: %d providers, want %d", err, len(seen), len(whole))
	}
	for i, w := range whole {
		s := seen[i]
		if s.ID != w.ID || s.Name != w.Name || s.Type != w.Type || s.BaseURL != w.BaseURL || s.Enabled != w.Enabled {
			t.Errorf("provider %d: looked %+v, whole %s %s %s %s %v", i, s, w.ID, w.Name, w.Type, w.BaseURL, w.Enabled)
		}
		if s.APIKey != "" || len(s.Models) != 0 || len(s.Known) != 0 {
			t.Errorf("provider %s: a look holds its key or models", s.ID)
		}
	}
	w, s := almaMagpie(whole), almaMagpie(seen)
	if w == nil || s == nil || w.ID != s.ID {
		t.Errorf("magpie's provider: looked %v, whole %v", s, w)
	}
}

// A look at a new answer decodes none of the providers' models. Alma's
// answer changes every few seconds (its plugin providers' timestamps),
// so each look past the 5s one is kept decoded the whole answer again.
func TestAlmaSeenDecodesNoModels(t *testing.T) {
	// made before, so what the fake Alma allocates making them isn't
	// counted as the look's
	bodies := make([][]byte, 32)
	for i := range bodies {
		bodies[i] = almaProvidersBody(1765000000000 + int64(i))
	}
	var mu sync.Mutex
	next := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		b := bodies[next%len(bodies)]
		next++
		mu.Unlock()
		rw.Write(b)
	}))
	t.Cleanup(srv.Close)
	oldAPI, oldFor := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, 0
	t.Cleanup(func() { almaAPI, almaReadFor = oldAPI, oldFor })

	body := almaProvidersBody(1)
	whole := allocated(10, func() {
		var ps []almaProvider
		if err := json.Unmarshal(body, &ps); err != nil {
			t.Fatal(err)
		}
	})
	look := allocated(10, func() {
		if ps, err := almaProvidersSeen(); err != nil || len(ps) != 5 {
			t.Fatal(err, len(ps))
		}
	})
	t.Logf("answer %d B: a whole decode allocates %d B, a look (HTTP included) %d B", len(body), whole, look)
	if look*2 > whole {
		t.Errorf("a look at a new answer allocates %d B, a whole decode %d B: models decoded", look, whole)
	}
}

// allocated is the bytes f allocates, the least of runs.
func allocated(runs int, f func()) uint64 {
	least := ^uint64(0)
	var a, b runtime.MemStats
	for range runs {
		runtime.ReadMemStats(&a)
		f()
		runtime.ReadMemStats(&b)
		least = min(least, b.TotalAlloc-a.TotalAlloc)
	}
	return least
}

// An answer's body is read whole, its length named or not, and into one
// buffer of that length when it is named.
func TestAlmaBodyReadAtItsLength(t *testing.T) {
	body := almaProvidersBody(7)
	for _, chunked := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if chunked {
				rw.Write(body[:1000])
				rw.(http.Flusher).Flush()
				rw.Write(body[1000:])
				return
			}
			rw.Header().Set("Content-Length", fmt.Sprint(len(body)))
			rw.Write(body)
		}))
		resp, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if got := almaBody(resp); !bytes.Equal(got, body) {
			t.Errorf("chunked %v: read %d B, want %d", chunked, len(got), len(body))
		}
		resp.Body.Close()
		srv.Close()
	}
	n := allocated(10, func() {
		almaBody(&http.Response{ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))})
	})
	if n > uint64(len(body))+8<<10 {
		t.Errorf("a %d B body took %d B to read", len(body), n)
	}
	// a body shorter than it said is what came
	short := almaBody(&http.Response{ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body[:500]))})
	if !bytes.Equal(short, body[:500]) {
		t.Errorf("short body read as %d B", len(short))
	}
}
