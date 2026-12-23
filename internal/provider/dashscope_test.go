package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

func servingIDs(id string) []string {
	var ids []string
	for _, m := range catalog.LiveServing(id, catalog.ServesEmbedding) {
		ids = append(ids, m.ID)
	}
	slices.Sort(ids)
	return ids
}

// TJHHHH on Discord: DashScope's OpenAI-compatible /models leaves out the
// embedding models it can't serve there. They come from its own list, page
// by page, and stay when that list can't be read.
func TestDashScopeEmbeddersJoinTheList(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var native []string
	fail := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-key" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/compatible-mode/v1/models":
			w.Write([]byte(`{"data":[{"id":"qwen3.8-max"},{"id":"text-embedding-v4"}]}`))
		case "/api/v1/models":
			native = append(native, r.URL.RawQuery)
			if fail != 0 {
				w.WriteHeader(fail)
				w.Write([]byte(`{"code":"Throttling","message":"Requests rate limit exceeded"}`))
				return
			}
			rows := `{"model":"qwen3-vl-embedding","name":"Qwen3-VL-Embedding","published_time":"2026-08-02 12:14:32"},{"model":"text-embedding-v4","name":"v4"},{"model":"text-embedding-async-v2","name":"batch"}`
			if r.URL.Query().Get("page_no") == "2" {
				rows = `{"model":"tongyi-embedding-vision-plus","name":""}`
			}
			fmt.Fprintf(w, `{"code":null,"success":true,"output":{"total":4,"page_no":1,"page_size":3,"models":[%s]}}`, rows)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()

	p := Provider{ID: "qwen-cn", Preset: "qwen-cn", Chat: server.URL + "/compatible-mode/v1", Key: "sk-key"}
	all := []string{"qwen3-vl-embedding", "text-embedding-v4", "tongyi-embedding-vision-plus"}
	chat, err := p.Fetch(context.Background())
	if err != nil || len(chat) != 1 || chat[0].ID != "qwen3.8-max" {
		t.Fatalf("chat models %+v, %v", chat, err)
	}
	if got := servingIDs(p.ID); !slices.Equal(got, all) {
		t.Fatalf("embedding models %v, want %v", got, all)
	}
	if len(native) != 2 || !strings.Contains(native[0], "capabilities=ME&capabilities=TR") || !strings.Contains(native[1], "page_no=2") {
		t.Errorf("asked %v", native)
	}
	for _, m := range catalog.LiveServing(p.ID, catalog.ServesEmbedding) {
		if m.ID == "qwen3-vl-embedding" && (m.Name != "Qwen3-VL-Embedding" || m.Released != "2026-08-02") {
			t.Errorf("kept as %+v", m)
		}
	}

	// a list that can't be read says nothing: what it gave stays
	fail = 429
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := servingIDs(p.ID); !slices.Equal(got, all) {
		t.Errorf("after a 429: %v, want %v", got, all)
	}
	// a host without one (Qwen Cloud) has only what it lists
	fail = 404
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := servingIDs(p.ID); !slices.Equal(got, []string{"text-embedding-v4"}) {
		t.Errorf("without a native list: %v", got)
	}

	// a Token Plan has no such list, and another vendor is never asked
	fail, native = 0, nil
	for _, q := range []Provider{
		{ID: "tp", Preset: "qwen-token-plan", Chat: server.URL + "/compatible-mode/v1", Key: "sk-key"},
		{ID: "relay", Chat: server.URL + "/compatible-mode/v1", Key: "sk-key"},
	} {
		if _, err := q.Fetch(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(native) != 0 {
		t.Errorf("asked for others: %v", native)
	}
}

// Test asks a multimodal embedding model where the gateway does, and a
// text one on the OpenAI-compatible API.
func TestTinyDashScopeEmbed(t *testing.T) {
	p := Provider{ID: "qwen", Preset: "qwen", Chat: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", Key: "k"}
	for model, want := range map[string]string{
		"qwen3-vl-embedding":                       "https://dashscope-intl.aliyuncs.com" + DashScopeEmbedPath,
		"tongyi-embedding-vision-flash-2026-03-06": "https://dashscope-intl.aliyuncs.com" + DashScopeEmbedPath,
		"text-embedding-v4":                        "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/embeddings",
	} {
		if u, body := tiny(context.Background(), p, Chat, model); u != want || !strings.Contains(body, model) {
			t.Errorf("%s is tested at %s with %s, want %s", model, u, body, want)
		}
	}
	other := Provider{ID: "relay", Chat: "https://relay.example.com/v1", Key: "k"}
	if u, _ := tiny(context.Background(), other, Chat, "qwen3-vl-embedding"); u != "https://relay.example.com/v1/embeddings" {
		t.Errorf("a relay's is tested at %s", u)
	}
}
