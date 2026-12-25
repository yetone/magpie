package artifact

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// pele.js is there every way mermaid.js is: by script tag, by import in a
// JSX/TSX page or file, through the import map, in the guide and with its
// licences. What it draws is internal/gui/tests/artifact-pele.test.cjs.
func TestPeleIsServedEveryWayMermaidIs(t *testing.T) {
	sandbox(t)
	data, ct, bundled, err := ReadLib("pele.js", "/a/_libs/", false)
	if err != nil || !bundled || !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("pele.js: bundled=%v ct=%q err=%v", bundled, ct, err)
	}
	if !strings.HasPrefix(string(data), "/*! Pele 1.13.0 | MIT License |") {
		t.Errorf("pele.js starts %q", data[:60])
	}
	i := slices.IndexFunc(LibManifest("/a/_libs/", false), func(e LibEntry) bool { return e.Name == "pele.js" })
	if i < 0 {
		t.Fatal("pele.js isn't in manifest.json")
	}
	if e := LibManifest("/a/_libs/", false)[i]; e.Version != "1.13.0" || e.Global != "pele" || e.Description == "" {
		t.Errorf("manifest.json's pele.js: %+v", e)
	}

	var imap struct{ Imports map[string]string }
	if err := json.Unmarshal([]byte(ImportMapJSON("")), &imap); err != nil || imap.Imports["pele"] != "/a/_libs/esm-pele.mjs" {
		t.Errorf("importmap.json's pele = %q (%v)", imap.Imports["pele"], err)
	}
	shim, _, _, err := ReadLib("esm-pele.mjs", "/a/_libs/", false)
	if err != nil {
		t.Fatal(err)
	}
	// every name the shim exports is one pele.js has
	names := regexp.MustCompile(`export const (\w+) = __mod\.`).FindAllStringSubmatch(string(shim), -1)
	if len(names) < 5 || !strings.Contains(string(shim), `await __loadScript("pele.js")`) {
		t.Errorf("esm-pele.mjs:\n%s", shim)
	}
	for _, n := range names {
		if !regexp.MustCompile(`[{,]` + n[1] + `:\(\)=>`).Match(data) {
			t.Errorf("esm-pele.mjs exports %s, which pele.js hasn't", n[1])
		}
	}

	if !strings.Contains(guideIntro, "/a/_libs/pele.js") {
		t.Error("the guide doesn't name pele.js")
	}
	lic, err := os.ReadFile(filepath.Join("libs", "THIRD_PARTY_LICENSES.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--- Pele v1.13.0 (MIT) ---", "Copyright (c) 2026 kepano", "Copyright (c) 2026 Lucide Icons and Contributors"} {
		if !strings.Contains(string(lic), want) {
			t.Errorf("THIRD_PARTY_LICENSES.txt lacks %q", want)
		}
	}
}

// pele.js declares its global with a top-level var, so a compiled .tsx that
// follows it in a script of its own can't declare the same name with const.
// The libraries that were there before are imported as they were.
func TestPeleImportsInJSX(t *testing.T) {
	sandbox(t)
	for in, want := range map[string]string{
		`import * as pele from "pele";`:                   `var pele = (globalThis.pele || {});`,
		`import pele from "pele";`:                        `var pele = (globalThis.pele || {});`,
		`import pele, { render } from 'pele';`:            `var pele = (globalThis.pele || {}); const { render } = (globalThis.pele || {});`,
		`import { render as draw, mount } from "pele";`:   `const { render: draw, mount } = (globalThis.pele || {});`,
		`import * as P from "pele";`:                      `const P = (globalThis.pele || {});`,
		`import mermaid from "mermaid";`:                  `const mermaid = (globalThis.mermaid || {});`,
		`import * as d3 from "d3";`:                       `const d3 = (globalThis.d3 || {});`,
		`import React, { useState } from "react";`:        `const React = (globalThis.React || {}); const { useState } = (globalThis.React || {});`,
		`import { helper } from "./pele";`:                `import { helper } from "./pele";`,
		`import { renderAsync } from "pele/lazy"; // own`: `import { renderAsync } from "pele/lazy"; // own`,
	} {
		if got := rewriteOfflineModuleImports(in); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}

	page, err := WrapStandaloneJSX(context.Background(), "Flow.tsx", `import React from "react";
import { render } from "pele";
export default function App() {
  return <div dangerouslySetInnerHTML={{ __html: render("flowchart LR\n A-->B").svg }} />;
}`, "Flow", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `<script src="/a/_libs/pele.js"></script>`) || strings.Contains(string(page), `<script src="/a/_libs/mermaid.js">`) {
		t.Errorf("a TSX page that imports pele:\n%s", page)
	}
}

// A shared page takes pele.js along, by script tag and by import.
func TestSharedPageCarriesPele(t *testing.T) {
	for name, body := range map[string]string{
		"script tag": `<script src="/a/_libs/pele.js"></script>`,
		"import":     `<script type="importmap">` + ImportMapJSON("") + `</script><script type="module">import { mount } from "pele";</script>`,
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t)
			site := newFakeSite(t)
			a, err := PublishPage(Publish{Title: "Pele", Page: []byte("<!doctype html><html><head></head><body>" + body + "</body></html>")})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ShareLatest(context.Background(), a.ID); err != nil {
				t.Fatal(err)
			}
			_, got := site.only(t)
			if !strings.HasPrefix(string(got.files["_libs/pele.js"]), "/*! Pele 1.13.0") || got.files["_libs/mermaid.js"] != "" {
				t.Errorf("shared with %v", phase18MapKeys(got.files))
			}
			if strings.Contains(string(got.files[Page]), "/a/_libs/pele.js") {
				t.Error("the shared page still asks for /a/_libs/pele.js")
			}
		})
	}
}
