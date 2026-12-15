package usage

import (
	"math"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// Gateway requests ("glm-5.4") and native session logs ("GLM-5.4") for the
// same model must aggregate as one model across Requests breakdown, Series,
// Filter, Summary, GatewaySessions, SpeedRank and UsageCleared while keeping
// each row's verbatim Model ID, provider, and independent pricing (#10290).
func TestUsageModelCaseNormalization(t *testing.T) {
	resetUsageTest(t)
	cfg := settings.Load()
	cfg.ModelPrices = map[string]settings.ModelPrice{
		"*/glm-5.4": {Input: new(2.0), Output: new(0.0), CacheRead: new(0.0), CacheWrite: new(0.0)},
	}
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	at := now.Add(-2 * time.Minute)
	gwRecs := []Record{
		{Time: at, Agent: "opencode", Session: "s1", Provider: "zhipu", Model: "glm-5.4", Input: 2000000, Output: 1000, Millis: 2200, TTFT: 200, Status: 200},
		{Time: at.Add(time.Second), Agent: "opencode", Session: "s1", Provider: "zhipu", Model: "GLM-5.4", Input: 160000, Output: 1000, Millis: 2200, TTFT: 200, Status: 200},
	}
	for _, r := range gwRecs {
		Append(r)
	}
	logCalls := []sessions.Call{
		{Time: at.Add(2 * time.Second), Agent: "zcode", Session: "z1", Model: "GLM-5.4", Tokens: sessions.Tokens{Input: 1940000, Output: 0}, File: "/zcode.jsonl", To: 1},
	}

	// 1. Direct Breakdown & Filter on combined gateway + session log rows
	rows, _, _, _ := ledgerWith(time.Time{}, Filter{}, gwRecs, logCalls)
	byModel := Breakdown(rows, "model")
	if len(byModel) != 1 || byModel[0].ID != "glm-5.4" || byModel[0].Input != 4100000 {
		t.Fatalf("Breakdown(model) = %+v, want single glm-5.4 with Input=4100000", byModel)
	}
	byAt := map[string]Share{}
	for _, s := range Breakdown(rows, "modelAt") {
		byAt[s.ID] = s
	}
	if len(byAt) != 2 || byAt["zhipu/glm-5.4"].Input != 2160000 || byAt[UnknownProvider+"/glm-5.4"].Input != 1940000 {
		t.Fatalf("Breakdown(modelAt) = %+v, want zhipu/glm-5.4 (2160000) and session-unknown/glm-5.4 (1940000)", byAt)
	}

	// Filtering by normalized "glm-5.4" matches both lowercase and uppercase rows
	// while preserving each row's verbatim Model and Provider.
	filtered, _, _, _ := ledgerWith(time.Time{}, Filter{Model: "glm-5.4"}, gwRecs, logCalls)
	if len(filtered) != 3 {
		t.Fatalf("Filter{Model: glm-5.4} matched %d rows, want 3: %+v", len(filtered), filtered)
	}
	seenRaw := map[string]int{}
	for _, r := range filtered {
		seenRaw[r.Model]++
	}
	if seenRaw["glm-5.4"] != 1 || seenRaw["GLM-5.4"] != 2 {
		t.Fatalf("verbatim Row.Model not preserved: %+v", seenRaw)
	}

	// 2. Indexed RequestPage fast-path agrees with direct pageFromLedger & Breakdown
	price := Pricer()
	pack := func(r Record, source string) Row {
		x := Row{Record: r, Source: source, Swapped: r.Served != "" && Swapped(r.Model, r.Served)}
		if p := price(r); p != nil && r.Input+r.Output > 0 {
			x.Cost = p.Cost(r.Input, r.Output, r.CacheRead, r.CacheWrite)
			x.Priced = true
		}
		x.Agent = AgentOf(r.Agent)
		return x
	}
	gwChunk := &rowChunk{}
	for i, r := range gwRecs {
		gwChunk.add(pack(r, ""), "", int64(i), false)
	}
	logChunk := &rowChunk{Source: sessions.CallSource{Path: "/zcode.jsonl"}}
	for _, c := range logCalls {
		logChunk.add(pack(logRecord(c), "log"), "", c.To, c.Error != "")
	}
	allRows, allSum, allAgents, allProviders := ledgerWith(time.Time{}, Filter{}, gwRecs, logCalls)
	all := Ledgered{allRows, allSum, allAgents, allProviders}
	page := buildRequestPage(All, Filter{}, 0, 10, gwChunk, []*rowChunk{logChunk})
	equalPage(t, page, pageFromLedger(All, Filter{}, 0, 10, all))
	if len(page.By["model"]) != 1 || page.By["model"][0].ID != "glm-5.4" || page.By["model"][0].Input != 4100000 {
		t.Fatalf("RequestPage By[model] = %+v, want single glm-5.4 (4100000)", page.By["model"])
	}
	if len(page.Speeds) != 1 || page.Speeds[0].Model != "glm-5.4" || page.Speeds[0].Requests != 2 {
		t.Fatalf("RequestPage Speeds = %+v, want single glm-5.4 with 2 requests", page.Speeds)
	}
	filteredPage := buildRequestPage(All, Filter{Model: "glm-5.4"}, 0, 10, gwChunk, []*rowChunk{logChunk})
	equalPage(t, filteredPage, pageFromLedger(All, Filter{Model: "glm-5.4"}, 0, 10, all))
	if filteredPage.Total != 3 {
		t.Fatalf("RequestPage Filter{Model: glm-5.4} total = %d, want 3", filteredPage.Total)
	}

	// 3. Summarize (summary_fold + direct) merges same-provider mixed-case models
	s := Summarize(All)
	if len(s.Models) != 1 || s.Models[0].ID != "zhipu/glm-5.4" || s.Models[0].Model != "glm-5.4" || s.Models[0].Input != 2160000 {
		t.Fatalf("Summarize.Models = %+v, want single zhipu/glm-5.4 (2160000)", s.Models)
	}
	if wantCost := 2.16 * 2.0; math.Abs(s.Models[0].Cost-wantCost) > 1e-6 {
		t.Fatalf("Summarize cost = %v, want %v", s.Models[0].Cost, wantCost)
	}

	// 4. GatewaySessions merges mixed-case models in one session & day
	gs := GatewaySessions(time.Time{}, nil)
	if len(gs) != 1 || len(gs[0].Models) != 1 || gs[0].Models[0].Model != "glm-5.4" || gs[0].Models[0].Input != 2160000 {
		t.Fatalf("GatewaySessions = %+v, want single glm-5.4 (2160000)", gs)
	}

	// 5. UsageCleared hides uppercase variant when lowercase model is cleared
	cs := &clearSet{marks: []settings.UsageClear{{Provider: "zhipu", Model: "glm-5.4", At: now.UnixMilli()}}}
	if !cs.hides(&Record{Time: at, Provider: "zhipu", Model: "GLM-5.4"}) {
		t.Fatal("clearSet.hides failed to match GLM-5.4 when glm-5.4 was cleared")
	}
}
