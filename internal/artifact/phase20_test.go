package artifact

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestPhase20FieldValueOperatorsCommitTxCountAndStartAfter(t *testing.T) {
	sandbox(t)
	a, err := PublishPage(Publish{
		Title:        "DB Phase 20",
		Page:         []byte("<p>ok</p>"),
		Capabilities: Capabilities{"db": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(a.ID, 0, Viewer{Agent: true})
	if err != nil {
		t.Fatal(err)
	}

	// 1. FieldValue operators on set & update: increment, arrayUnion, arrayRemove, serverTimestamp, delete.
	if err := db.Set("counters/c1", map[string]any{
		"count": map[string]any{"__magpie_op__": "increment", "by": 10},
		"tags":  map[string]any{"__magpie_op__": "arrayUnion", "elements": []any{"go", "js"}},
		"at":    map[string]any{"__magpie_op__": "serverTimestamp"},
		"drop":  "bye",
	}); err != nil {
		t.Fatal(err)
	}
	d1, err := db.Get("counters/c1")
	if err != nil || d1 == nil {
		t.Fatalf("get c1: %v %v", d1, err)
	}
	if d1.Data["count"] != float64(10) {
		t.Fatalf("expected count=10, got %#v", d1.Data["count"])
	}
	if ts, _ := d1.Data["at"].(string); len(ts) < 20 {
		t.Fatalf("expected RFC3339 serverTimestamp, got %#v", d1.Data["at"])
	}

	if err := db.Update("counters/c1", map[string]any{
		"count": map[string]any{"__magpie_op__": "increment", "by": -3},
		"tags":  map[string]any{"__magpie_op__": "arrayUnion", "elements": []any{"js", "ts"}},
		"drop":  map[string]any{"__magpie_op__": "delete"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Update("counters/c1", map[string]any{
		"tags": map[string]any{"__magpie_op__": "arrayRemove", "elements": []any{"go"}},
	}); err != nil {
		t.Fatal(err)
	}
	d2, err := db.Get("counters/c1")
	if err != nil {
		t.Fatal(err)
	}
	if d2.Data["count"] != float64(7) {
		t.Fatalf("expected count=7, got %#v", d2.Data["count"])
	}
	if _, exists := d2.Data["drop"]; exists {
		t.Fatalf("expected drop field deleted, got %#v", d2.Data)
	}
	tags, _ := d2.Data["tags"].([]any)
	if len(tags) != 2 || tags[0] != "js" || tags[1] != "ts" {
		t.Fatalf("expected tags=[js ts], got %#v", tags)
	}

	// 2. Optimistic CommitTx aborts on stale version and succeeds on fresh version.
	staleErr := db.CommitTx(
		[]ReadCheck{{Path: "counters/c1", Exists: true, Version: d1.Version}},
		[]Op{{Op: "update", Path: "counters/c1", Data: map[string]any{"count": 999}}},
	)
	var de *DBError
	if !errors.As(staleErr, &de) || de.Code != "aborted" {
		t.Fatalf("expected aborted on stale CommitTx, got %v", staleErr)
	}
	dStill, _ := db.Get("counters/c1")
	if dStill.Data["count"] != float64(7) {
		t.Fatalf("stale tx mutated count: %#v", dStill.Data["count"])
	}
	if err := db.CommitTx(
		[]ReadCheck{{Path: "counters/c1", Exists: true, Version: d2.Version}},
		[]Op{
			{Op: "update", Path: "counters/c1", Data: map[string]any{"count": 42}},
			{Op: "set", Path: "counters/c2", Data: map[string]any{"count": 1}},
		},
	); err != nil {
		t.Fatalf("fresh CommitTx failed: %v", err)
	}

	// 3. Count() & StartAfter cursor pagination.
	if err := db.Batch([]Op{
		{Op: "set", Path: "items/i1", Data: map[string]any{"rank": 1, "active": true}},
		{Op: "set", Path: "items/i2", Data: map[string]any{"rank": 2, "active": true}},
		{Op: "set", Path: "items/i3", Data: map[string]any{"rank": 3, "active": true}},
		{Op: "set", Path: "items/i4", Data: map[string]any{"rank": 4, "active": false}},
	}); err != nil {
		t.Fatal(err)
	}
	cnt, err := db.Count(Query{Collection: "items", Where: []Filter{{Field: "active", Op: "==", Value: true}}})
	if err != nil || cnt != 3 {
		t.Fatalf("expected count=3, got %d err=%v", cnt, err)
	}
	p1, err := db.Run(Query{Collection: "items", OrderBy: "rank", Limit: 2})
	if err != nil || len(p1) != 2 || p1[0].ID != "i1" || p1[1].ID != "i2" {
		t.Fatalf("page 1 unexpected: %+v err=%v", p1, err)
	}
	p2, err := db.Run(Query{Collection: "items", OrderBy: "rank", Limit: 2, StartAfter: p1[1].ID})
	if err != nil || len(p2) != 2 || p2[0].ID != "i3" || p2[1].ID != "i4" {
		t.Fatalf("page 2 startAfter unexpected: %+v err=%v", p2, err)
	}
}
