package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A vendor-specific non-string `type` (such as an integer enum `"type": 1`)
// on one model row must not reject the entire /v1/models catalog (#10273),
// while string `type` classification ("embedding", "rerank", "decision", etc.)
// stays intact.
func TestLiveListNonStringModelType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"object": "list",
			"data": [
				{"id": "example-chat", "object": "model", "type": 1},
				{"id": "bool-typed", "object": "model", "type": true},
				{"id": "obj-typed", "object": "model", "type": {"kind": "chat"}},
				{"id": "other-model", "object": "model"},
				{"id": "embed-model", "object": "model", "type": "embedding"},
				{"id": "rerank-model", "object": "model", "type": "rerank"}
			]
		}`))
	}))
	defer srv.Close()

	got, err := FetchURL(context.Background(), srv.URL+"/v1/models", "", false, nil)
	if err != nil {
		t.Fatalf("FetchURL failed: %v", err)
	}
	want := map[string]string{
		"example-chat": "",
		"bool-typed":   "",
		"obj-typed":    "",
		"other-model":  "",
		"embed-model":  ServesEmbedding,
		"rerank-model": ServesRerank,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d models (%+v), want %d", len(got), got, len(want))
	}
	for _, m := range got {
		if wantServes, ok := want[m.ID]; !ok {
			t.Fatalf("unexpected model %q", m.ID)
		} else if m.Serves != wantServes {
			t.Fatalf("model %q serves=%q, want %q", m.ID, m.Serves, wantServes)
		}
	}
}
