package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// servesUp is the fake plugin's vendor: embeddings, rerank and chat, each
// kept with the model it was asked for.
type servesUp struct {
	mu    sync.Mutex
	asked []string // "path model"
}

func (u *servesUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var q struct{ Model string }
	json.Unmarshal(b, &q)
	u.mu.Lock()
	u.asked = append(u.asked, r.URL.Path+" "+q.Model)
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v1/embeddings":
		io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,-0.2]}],"model":"`+q.Model+`","usage":{"prompt_tokens":3,"total_tokens":3}}`)
	case "/v1/rerank":
		io.WriteString(w, `{"results":[{"index":0,"relevance_score":0.9}]}`)
	default:
		http.Error(w, `{"error":{"message":"this model holds no conversation"}}`, http.StatusBadRequest)
	}
}

func (u *servesUp) took() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.asked
	u.asked = nil
	return out
}

// A plugin says which of its models embed and which rerank (a model's
// serves), for ids that don't show it (#10417): those are listed under
// their kind and answered on their API, stay out of the chat list, and
// Test asks them there. A word magpie doesn't know changes nothing.
func TestPluginSaysWhatAModelServes(t *testing.T) {
	t.Setenv("FAKE_SERVES", "1")
	up := &servesUp{}
	pid := besideFake(t, "fakeco", up)
	s := New()
	h := s.Handler()
	list := func(q string) []string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models"+q, nil))
		var got struct {
			Data []struct{ ID string }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != 200 || err != nil {
			t.Fatalf("/v1/models%s: %d %v", q, rec.Code, err)
		}
		var ids []string
		for _, m := range got.Data {
			if id, ok := strings.CutPrefix(m.ID, pid+"/"); ok {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		return ids
	}
	if got := list("?kind=embedding"); !slices.Equal(got, []string{"listed-vec", "vec-9"}) {
		t.Errorf("?kind=embedding lists %v", got)
	}
	if got := list("?kind=rerank"); !slices.Equal(got, []string{"sort-9"}) {
		t.Errorf("?kind=rerank lists %v", got)
	}
	chat := list("")
	for _, id := range []string{"listed-vec", "vec-9", "sort-9"} {
		if slices.Contains(chat, id) {
			t.Errorf("the chat list has %s: %v", id, chat)
		}
	}
	for _, id := range []string{"fake-1", "talk-9"} {
		if !slices.Contains(chat, id) {
			t.Errorf("the chat list lost %s: %v", id, chat)
		}
	}

	up.took()
	for _, c := range []struct{ path, model, body string }{
		{"/v1/embeddings", "vec-9", `"input":"hi"`},
		{"/v1/embeddings", "listed-vec", `"input":"hi"`},
		{"/v1/rerank", "sort-9", `"query":"q","documents":["a"]`},
	} {
		code, raw := postRetrieval(t, s, c.path, `{"model":"`+pid+`/`+c.model+`",`+c.body+`}`)
		if got := up.took(); code != 200 || !slices.Equal(got, []string{c.path + " " + c.model}) {
			t.Errorf("%s %s: %d, the vendor was asked %v: %s", c.path, c.model, code, got, raw)
		}
	}

	// a routing group of one takes it too, by its own kind
	if err := provider.SaveGroup(provider.Group{ID: "vectors", Name: "Vectors", Members: []string{pid + "/vec-9"}}); err != nil {
		t.Fatal(err)
	}
	if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"group/vectors","input":"hi"}`); code != 200 {
		t.Errorf("the group: %d %s", code, raw)
	}
	up.took()

	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, model string }{
		{"/v1/embeddings", "vec-9"}, {"/v1/embeddings", "listed-vec"}, {"/v1/rerank", "sort-9"},
	} {
		res := p.TestModels(context.Background(), []string{c.model})
		if got := up.took(); len(res) != 1 || !res[0].OK || !slices.Equal(got, []string{c.path + " " + c.model}) {
			t.Errorf("Test on %s: %+v, the vendor was asked %v", c.model, res, got)
		}
	}
}
