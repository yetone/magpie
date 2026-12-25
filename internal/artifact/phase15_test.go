package artifact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase15OfflineFrontendEcosystemLibs(t *testing.T) {
	dir := t.TempDir()
	orig := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { Dir = orig })

	manifest := LibManifest("/a/_libs/", true)
	byName := map[string]LibEntry{}
	for _, m := range manifest {
		byName[m.Name] = m
	}

	checks := []struct {
		name     string
		minBytes int
		ctPrefix string
		mustHave string
		version  string
	}{
		{"react.js", 8_000, "text/javascript", "createElement", "18.3.1"},
		{"react-dom.js", 100_000, "text/javascript", "createRoot", "18.3.1"},
		{"jsx.js", 150_000, "text/javascript", "MagpieJSX", "3.35.0"},
		{"tailwind.js", 30_000, "text/javascript", "twind", "1.0.8"},
		{"lucide.js", 200_000, "text/javascript", "Sparkles", "0.469.0"},
		{"d3.js", 200_000, "text/javascript", "selectAll", "7.9.0"},
		{"three.js", 500_000, "text/javascript", "WebGLRenderer", "0.170.0"},
		{"three-188.js", 500_000, "text/javascript", "WebGLRenderer", "0.188.0"},
		{"katex.js", 200_000, "text/javascript", "renderToString", "0.16.21"},
		{"katex.css", 10_000, "text/css", ".katex", "0.16.21"},
	}

	for _, c := range checks {
		entry, ok := byName[c.name]
		if !ok {
			t.Fatalf("manifest missing %q", c.name)
		}
		if entry.Version != c.version {
			t.Errorf("%s version = %q, want %q", c.name, entry.Version, c.version)
		}
		data, ct, bundled, err := ReadLib(c.name, "/a/_libs/", true)
		if err != nil {
			t.Fatalf("ReadLib(%q): %v", c.name, err)
		}
		if !bundled || !strings.HasPrefix(ct, c.ctPrefix) || len(data) < c.minBytes {
			t.Errorf("ReadLib(%q) bundled=%v ct=%q len=%d (min %d)", c.name, bundled, ct, len(data), c.minBytes)
		}
		if !strings.Contains(string(data), c.mustHave) {
			t.Errorf("ReadLib(%q) missing marker %q", c.name, c.mustHave)
		}
		if c.name == "katex.css" && strings.Contains(string(data), "@font-face") {
			t.Errorf("katex.css must not embed missing relative @font-face rules")
		}
	}

	b, err := os.ReadFile(filepath.Join("libs", "THIRD_PARTY_LICENSES.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"React & ReactDOM v18.3.1", "Sucrase v3.35.0", "Twind CDN v1.0.8", "Lucide v0.469.0", "D3 v7.9.0", "Three.js r170 (three.js)", "Three.js r188 (three-188.js)", "KaTeX v0.16.21"} {
		if !strings.Contains(string(b), needle) {
			t.Errorf("THIRD_PARTY_LICENSES.txt missing attribution %q", needle)
		}
	}
}

func TestPhase15ServerSideJSXTSXCompileAndWrap(t *testing.T) {
	if !IsTranspilableScript("App.tsx") || !IsTranspilableScript("Card.jsx") || !IsTranspilableScript("util.ts") {
		t.Fatal("expected .tsx/.jsx/.ts to be transpilable")
	}
	if IsTranspilableScript("types.d.ts") || IsTranspilableScript("app.js") || IsTranspilableScript("index.html") {
		t.Fatal("unexpected transpilable classification")
	}

	src := `
import React, { useState } from "react";
import { Sparkles as Star } from "lucide-react";
import * as d3 from "d3";

interface Props { initial?: number; }

export default function Counter({ initial = 1 }: Props) {
  const [count, setCount] = useState<number>(initial);
  const scale = d3.scaleLinear().domain([0, 10]).range([0, 100]);
  return (
    <div className="p-6 bg-slate-900 text-white">
      <Star size={18} />
      <button onClick={() => setCount(c => c + 1)}>Count: {count} ({scale(count)})</button>
    </div>
  );
}
`
	compiled, err := TransformJSX(t.Context(), "Counter.tsx", src)
	if err != nil {
		t.Fatalf("TransformJSX failed: %v", err)
	}
	if strings.Contains(compiled, "interface Props") || strings.Contains(compiled, "<div") {
		t.Fatalf("expected TS interfaces and JSX tags stripped/compiled, got:\n%s", compiled)
	}
	if !strings.Contains(compiled, "React.createElement") || !strings.Contains(compiled, "globalThis.LucideReact") || !strings.Contains(compiled, "globalThis.d3") {
		t.Fatalf("missing React.createElement or rewritten offline globals:\n%s", compiled)
	}

	// Second call hits cache identically.
	compiled2, err := TransformJSX(t.Context(), "Counter.tsx", src)
	if err != nil || compiled2 != compiled {
		t.Fatalf("cached TransformJSX mismatch: err=%v", err)
	}

	// WrapStandaloneJSX produces complete offline HTML with auto-detected d3.js + React + Tailwind + Lucide.
	wrapped, err := WrapStandaloneJSX(t.Context(), "Counter.tsx", src, "My Counter <Demo>", nil)
	if err != nil {
		t.Fatalf("WrapStandaloneJSX failed: %v", err)
	}
	htmlStr := string(wrapped)
	for _, want := range []string{
		`<title>My Counter &lt;Demo&gt;</title>`,
		`/a/_libs/tailwind.js`,
		`/a/_libs/react.js`,
		`/a/_libs/react-dom.js`,
		`/a/_libs/lucide.js`,
		`/a/_libs/jsx.js`,
		`/a/_libs/d3.js`,
		`globalThis.__MagpieApp =`,
		`RD.createRoot`,
	} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("wrapped HTML missing %q", want)
		}
	}
}
