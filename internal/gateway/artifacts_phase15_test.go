package gateway

import (
	"bytes"
	"context"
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

// A script compiled as it is served loads as a module in the page, whose
// origin is opaque; a video's .ts segment is served as it is; and a compile
// ends with its request.
func TestArtifactCompiledScriptServed(t *testing.T) {
	fresh(t)
	h := New().Handler()
	segment := append([]byte{0x47, 0x40, 0x00, 0x10, 0x00}, bytes.Repeat([]byte{0xff}, 183)...)
	a, err := artifact.PublishPage(artifact.Publish{
		Page: []byte("<!doctype html><title>T</title><script type=module src=app.tsx></script>"),
		Files: map[string][]byte{
			"app.tsx":  []byte("export const n: number = 1;"),
			"gone.tsx": []byte("export const gone: number = 1;"),
			"bad.tsx":  []byte("const x: = <div"),
			"clip.ts":  segment,
			"long.ts":  []byte("export const long = `" + strings.Repeat("x", artifactScriptTooLong) + "`;"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ph, home, err := artifactPreviewHandler(a, a.Latest(), "light")
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct {
		name, base string
		h          http.Handler
	}{
		{"gateway", "http://127.0.0.1:3425" + ArtifactPagePath + a.ID + "/", h},
		{"preview", "http://127.0.0.1:1234" + home, ph},
	} {
		get := func(ctx context.Context, name string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, at.base+name, nil)
			req.RemoteAddr = "127.0.0.1:54321"
			req.Header.Set("Origin", "null")
			rr := httptest.NewRecorder()
			at.h.ServeHTTP(rr, req)
			return rr
		}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		if rr := get(gone, "gone.tsx"); strings.Contains(rr.Body.String(), "const gone") {
			t.Errorf("%s: gone.tsx was compiled for a request that is gone", at.name)
		}
		rr := get(t.Context(), "app.tsx")
		if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), ": number") || !strings.Contains(rr.Body.String(), "const n") {
			t.Errorf("%s: app.tsx: %d %s", at.name, rr.Code, rr.Body)
		}
		if o := rr.Header().Get("Access-Control-Allow-Origin"); o != "*" {
			t.Errorf("%s: app.tsx for the page's origin: Access-Control-Allow-Origin %q", at.name, o)
		}
		if rr := get(t.Context(), "clip.ts"); rr.Code != http.StatusOK || !bytes.Equal(rr.Body.Bytes(), segment) {
			t.Errorf("%s: clip.ts: %d, %d bytes, want the segment itself", at.name, rr.Code, rr.Body.Len())
		}
		if rr := get(t.Context(), "bad.tsx"); rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: bad.tsx: %d", at.name, rr.Code)
		}
		if rr := get(t.Context(), "long.ts"); rr.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: long.ts: %d", at.name, rr.Code)
		}
		if rr := get(t.Context(), "long.ts?raw=1"); rr.Code != http.StatusOK || rr.Body.Len() < artifactScriptTooLong {
			t.Errorf("%s: long.ts?raw=1: %d, %d bytes", at.name, rr.Code, rr.Body.Len())
		}
	}
}

// over the 2 MiB a script to compile may be
const artifactScriptTooLong = 2<<20 + 1
