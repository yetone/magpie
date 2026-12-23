package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase15GatewayPublishStandaloneTSXAndServeTranspiledModule(t *testing.T) {
	fresh(t)
	h := New().Handler()

	// 1. Publish a standalone .tsx component via file_path -> auto-wrapped into React+Tailwind HTML,
	//    while preserving the original .tsx source file and serving it transpiled on GET!
	work := t.TempDir()
	tsxPath := filepath.Join(work, "Widget.tsx")
	tsxSrc := `import React, { useState } from "react";
import { Sparkles } from "lucide-react";
export default function Widget() {
  const [n, setN] = useState<number>(0);
  return <div className="p-4"><Sparkles size={16} /><button onClick={() => setN(n + 1)}>{n}</button></div>;
}`
	if err := os.WriteFile(tsxPath, []byte(tsxSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"file_path": tsxPath,
		"title":     "React Widget",
	})
	if isErr {
		t.Fatalf("publish .tsx failed: %s", said)
	}
	id := publishedID(t, said)

	localGet := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3425"+path, nil)
		req.RemoteAddr = "127.0.0.1:54321"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Index HTML serves wrapped React+Tailwind offline page.
	rrHTML := localGet(ArtifactPagePath + id + "/")
	if rrHTML.Code != http.StatusOK || !strings.Contains(rrHTML.Body.String(), "/a/_libs/react.js") || !strings.Contains(rrHTML.Body.String(), "React.createElement") {
		t.Fatalf("wrapped .tsx index unexpected: code=%d body=%s", rrHTML.Code, rrHTML.Body.String())
	}

	// Supporting Widget.tsx is transparently compiled to JS on serve.
	rrMod := localGet(ArtifactPagePath + id + "/Widget.tsx")
	if rrMod.Code != http.StatusOK || !strings.HasPrefix(rrMod.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(rrMod.Body.String(), "React.createElement") || strings.Contains(rrMod.Body.String(), "<button") {
		t.Fatalf("served .tsx was not transpiled: code=%d ct=%q body=%s", rrMod.Code, rrMod.Header().Get("Content-Type"), rrMod.Body.String())
	}

	// ?raw=1 returns the original unmodified TSX source.
	rrRaw := localGet(ArtifactPagePath + id + "/Widget.tsx?raw=1")
	if rrRaw.Code != http.StatusOK || !strings.Contains(rrRaw.Body.String(), "useState<number>") {
		t.Fatalf("?raw=1 did not return raw TSX: code=%d body=%s", rrRaw.Code, rrRaw.Body.String())
	}

	// Preview handler (used by artifact_check / artifact_repl) also compiles .tsx transparently.
	art, err := artifact.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	ph, home, err := artifactPreviewHandler(art, art.Latest(), "light")
	if err != nil {
		t.Fatal(err)
	}
	reqPrev := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234"+home+"Widget.tsx", nil)
	rrPrev := httptest.NewRecorder()
	ph.ServeHTTP(rrPrev, reqPrev)
	if rrPrev.Code != http.StatusOK || !strings.HasPrefix(rrPrev.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(rrPrev.Body.String(), "React.createElement") {
		t.Fatalf("preview .tsx transpile failed: code=%d ct=%q body=%s", rrPrev.Code, rrPrev.Header().Get("Content-Type"), rrPrev.Body.String())
	}
}
