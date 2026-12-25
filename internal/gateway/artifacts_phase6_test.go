package gateway

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase6MCPArtifactTypesAndShareActions(t *testing.T) {
	h := artifacts(t)

	// publish_artifact with type: "slides" seeds starter HTML & capabilities without explicit html.
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"type":  "slides",
		"title": "Q4 Review Deck",
	})
	if isErr || !strings.Contains(said, "Q4 Review Deck") {
		t.Fatalf("publish_artifact(type=slides) failed: err=%v out=%s", isErr, said)
	}

	// artifact_guide with type: "data" returns the data dashboard type manifest.
	g, isErr := artifactsCall(t, h, artifactGuideTool, map[string]any{"type": "data"})
	if isErr || !strings.Contains(g, "data (Data Dashboard)") {
		t.Fatalf("artifact_guide(type=data) failed: err=%v out=%s", isErr, g)
	}

	// share_artifact action: "import" imports a shared bundle locally.
	caps := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/shares/abcdefghijklmnop/bundle" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"capabilities": caps,
				"id":           "abcdefghijklmnop",
				"title":        "Imported Chart",
				"description":  "Shared copy",
				"version":      1,
				"files": []map[string]any{
					{"path": "index.html", "contentBase64": base64.StdEncoding.EncodeToString([]byte("<!doctype html><title>Imported Chart</title><p>ok</p>"))},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	imp, isErr := artifactsCall(t, h, artifactShareTool, map[string]any{
		"action": "import",
		"url":    srv.URL + "/a/abcdefghijklmnop",
	})
	if isErr || !strings.Contains(imp, "Imported \"Imported Chart\" locally") || strings.Contains(imp, artifact.CodeStays) {
		t.Fatalf("share_artifact(import) failed: err=%v out=%s", isErr, imp)
	}
	// one whose endpoints run code the copy hasn't
	caps["endpoints"] = map[string]any{"entry": "_endpoints.js", "paths": map[string]any{"/x": map[string]any{"get": map[string]any{}}}}
	imp, isErr = artifactsCall(t, h, artifactShareTool, map[string]any{"action": "import", "url": srv.URL + "/a/abcdefghijklmnop"})
	if isErr || !strings.Contains(imp, artifact.CodeStays) {
		t.Fatalf("imported without its server code: err=%v out=%s", isErr, imp)
	}
}
