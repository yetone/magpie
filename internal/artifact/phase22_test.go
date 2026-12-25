package artifact

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPhase22OfflineLibsImportMapAndESMShims(t *testing.T) {
	sandbox(t)
	for _, name := range []string{"papaparse.js", "lodash.js", "recharts.js", "importmap.json", "esm-recharts.mjs", "esm-papaparse.mjs", "esm-lodash.mjs", "esm-react.mjs"} {
		data, ct, bundled, err := ReadLib(name, "/a/_libs/", false)
		if err != nil || len(data) == 0 || !bundled {
			t.Fatalf("ReadLib(%q): len=%d bundled=%v err=%v", name, len(data), bundled, err)
		}
		if strings.HasSuffix(name, ".mjs") && !strings.HasPrefix(ct, "text/javascript") {
			t.Fatalf("ESM shim %q bad content-type %q", name, ct)
		}
	}

	var imap struct {
		Imports map[string]string `json:"imports"`
	}
	if err := json.Unmarshal([]byte(ImportMapJSON("/a/_libs/")), &imap); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []string{"react", "recharts", "papaparse", "lodash", "d3", "three"} {
		if !strings.HasPrefix(imap.Imports[spec], "/a/_libs/esm-") {
			t.Fatalf("importmap missing %q: %v", spec, imap.Imports)
		}
	}

	tsx := `import React from "react";
import { LineChart, Line } from "recharts";
import Papa from "papaparse";
import _ from "lodash";
export default function App() {
  const rows = Papa.parse("a,b\n1,2").data;
  const grp = _.chunk(rows, 1);
  return <LineChart width={300} height={200} data={grp}><Line dataKey="b" /></LineChart>;
}`
	htmlBytes, err := WrapStandaloneJSX(context.Background(), "Chart.tsx", tsx, "Charts", nil)
	if err != nil {
		t.Fatal(err)
	}
	out := string(htmlBytes)
	for _, want := range []string{`<script type="importmap">`, `/a/_libs/recharts.js`, `/a/_libs/papaparse.js`, `/a/_libs/lodash.js`} {
		if !strings.Contains(out, want) {
			t.Fatalf("WrapStandaloneJSX output missing %q", want)
		}
	}
}

func TestPhase22EndpointsBinarySSEFormDataAndSchedules(t *testing.T) {
	sandbox(t)

	// Schedule interval below 60s must be rejected.
	if _, err := ParseEndpointsConfig(json.RawMessage(`{"paths":{"/tick":{"post":{}}},"schedules":[{"name":"fast","everySeconds":10,"path":"/tick"}]}`)); err == nil {
		t.Fatal("expected schedule everySeconds < 60 to be rejected")
	}

	handler := `export default async function(req, ctx) {
  if (req.path === "/binary") {
    return new Response(new Uint8Array([0x89, 0x50, 0x4e, 0x47]), {
      status: 200,
      headers: { "content-type": "image/png", "x-bin": "yes", "set-cookie": "bad=1" }
    });
  }
  if (req.path === "/stream") {
    return new Response("data: alpha\n\ndata: beta\n\n", {
      status: 200,
      headers: { "content-type": "text/event-stream" }
    });
  }
  if (req.path === "/upload") {
    const fd = await req.formData();
    const label = fd.get("label");
    const file = fd.get("csv");
    const txt = await file.text();
    return { status: 200, body: { label, filename: file.name, content: txt } };
  }
  if (req.path === "/tick") {
    const cur = await ctx.db.get("sched/ticks");
    const n = (cur && cur.data && cur.data.n ? cur.data.n : 0) + 1;
    await ctx.db.set("sched/ticks", { n, sched: req.headers && req.headers["x-magpie-schedule"] || "" });
    return { status: 200, body: { n } };
  }
  return { status: 404, body: { error: "nope" } };
}`

	a, err := PublishPage(Publish{
		Title: "Phase 22 Endpoints",
		Page:  []byte("<p>ok</p>"),
		Files: map[string][]byte{"_endpoints.js": []byte(handler)},
		Capabilities: Capabilities{
			"db": json.RawMessage(`{}`),
			"endpoints": json.RawMessage(`{
				"paths": {
					"/binary": {"get": {}},
					"/stream": {"get": {}},
					"/upload": {"post": {}},
					"/tick":   {"post": {}}
				},
				"schedules": [{"name": "hourly-sync", "everySeconds": 300, "method": "POST", "path": "/tick"}]
			}`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	who := Viewer{ID: "u_owner", Level: LevelOwner, Agent: true}
	ctx := context.Background()

	// 1. Binary PNG response (Set-Cookie stripped).
	binRes, err := InvokeEndpoint(ctx, a.ID, 0, EndpointRequest{Method: "GET", Path: "/binary"}, who)
	if err != nil {
		t.Fatalf("binary endpoint failed: %v", err)
	}
	if !binRes.IsBase64 || binRes.Headers["content-type"] != "image/png" {
		t.Fatalf("expected base64 PNG response, got %+v", binRes)
	}
	if _, leaked := binRes.Headers["set-cookie"]; leaked {
		t.Fatal("set-cookie must be stripped")
	}
	decoded, err := base64.StdEncoding.DecodeString(binRes.BodyBase64)
	if err != nil || len(decoded) != 4 || decoded[0] != 0x89 || decoded[1] != 0x50 {
		t.Fatalf("binary bytes mismatch: %x err=%v", decoded, err)
	}

	// 2. Streaming SSE response.
	sseRes, err := InvokeEndpoint(ctx, a.ID, 0, EndpointRequest{Method: "GET", Path: "/stream"}, who)
	if err != nil {
		t.Fatalf("stream endpoint failed: %v", err)
	}
	joined := strings.Join(sseRes.Chunks, "")
	if !strings.Contains(joined, "data: alpha") || !strings.Contains(joined, "data: beta") {
		t.Fatalf("unexpected SSE chunks: %+v", sseRes)
	}

	// 3. Multipart FormData parsing.
	upRes, err := InvokeEndpoint(ctx, a.ID, 0, EndpointRequest{
		Method:     "POST",
		Path:       "/upload",
		FormFields: map[string]string{"label": "Q4"},
		FormFiles: []EndpointFormFile{{
			Name:        "csv",
			Filename:    "sales.csv",
			ContentType: "text/csv",
			DataBase64:  base64.StdEncoding.EncodeToString([]byte("k,v\na,1\n")),
		}},
	}, who)
	if err != nil {
		t.Fatalf("upload endpoint failed: %v", err)
	}
	upBody, _ := upRes.Body.(map[string]any)
	if upBody["label"] != "Q4" || upBody["filename"] != "sales.csv" || upBody["content"] != "k,v\na,1\n" {
		t.Fatalf("unexpected FormData echo: %+v", upBody)
	}

	// 4. Declarative schedule execution & due-check throttling.
	t0 := time.Now()
	if ran := RunDueEndpointSchedules(ctx, t0); ran != 1 {
		t.Fatalf("expected 1 due schedule to run on first tick, got %d", ran)
	}
	// Running again 30s later (< 300s interval) must skip.
	if ran := RunDueEndpointSchedules(ctx, t0.Add(30*time.Second)); ran != 0 {
		t.Fatalf("expected 0 due schedules within interval, got %d", ran)
	}
	// Manual RunEndpointSchedule runs immediately and records log.
	rec, tickRes, err := RunEndpointSchedule(ctx, a.ID, 0, "hourly-sync", who)
	if err != nil || rec.Status != 200 || tickRes.Status != 200 {
		t.Fatalf("manual RunEndpointSchedule failed: rec=%+v res=%+v err=%v", rec, tickRes, err)
	}
	logs, err := EndpointScheduleLogs(a.ID)
	if err != nil || len(logs) != 2 {
		t.Fatalf("expected 2 persisted schedule logs, got %d err=%v", len(logs), err)
	}
}
