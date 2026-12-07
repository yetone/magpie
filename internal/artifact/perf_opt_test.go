package artifact

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func seedBenchDB(b *testing.B, n int) *DB {
	b.Helper()
	dir := b.TempDir()
	old := Dir
	Dir = func() string { return dir }
	b.Cleanup(func() {
		assetSyncs.Wait()
		Dir = old
		CloseDBs()
	})
	c, err := ParseCapabilities(json.RawMessage(`{"db":{}}`))
	if err != nil {
		b.Fatal(err)
	}
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Bench</title><p>x"), Capabilities: c})
	if err != nil {
		b.Fatal(err)
	}
	db, err := OpenDB(a.ID, 0, Viewer{Agent: true})
	if err != nil {
		b.Fatal(err)
	}
	pad := strings.Repeat("payload-", 40)
	const batchSz = 500
	for base := 0; base < n; base += batchSz {
		end := min(base+batchSz, n)
		ops := make([]Op, 0, end-base)
		for i := base; i < end; i++ {
			status := "closed"
			if i%250 == 0 {
				status = "open"
			}
			ops = append(ops, Op{
				Op:   "set",
				Path: fmt.Sprintf("items/d%05d", i),
				Data: map[string]any{
					"status":   status,
					"priority": float64((i * 37) % 10000),
					"owner":    fmt.Sprintf("user_%03d", i%200),
					"tags":     []any{fmt.Sprintf("t%d", i%50), status},
					"note":     pad,
				},
			})
		}
		if err := db.Batch(ops); err != nil {
			b.Fatal(err)
		}
	}
	return db
}

func TestDBRunPushdownMatchesFullScan(t *testing.T) {
	_, db := withDB(t, `{"db":{}}`)
	docs := []Op{
		{Op: "set", Path: "t/a", Data: map[string]any{"s": "open", "n": float64(10), "b": true, "z": nil, "tags": []any{"x", float64(1), true, nil}, "arr": []any{float64(2)}, "obj": map[string]any{"k": "b"}}},
		{Op: "set", Path: "t/b", Data: map[string]any{"s": "open", "n": float64(10), "b": false, "tags": []any{"y"}}},
		{Op: "set", Path: "t/c", Data: map[string]any{"s": "closed", "n": float64(20), "arr": []any{float64(1)}, "obj": map[string]any{"k": "a"}}},
		{Op: "set", Path: "t/d", Data: map[string]any{"s": "pending", "n": "not-a-number"}},
		{Op: "set", Path: "t/e", Data: map[string]any{"other": float64(1)}},
		{Op: "set", Path: "t/f", Data: map[string]any{"s": "open", "n": float64(5.5), "z": "str"}},
	}
	// Add enough docs to trigger lazy index creation (>= 256).
	for i := range 270 {
		docs = append(docs, Op{
			Op:   "set",
			Path: fmt.Sprintf("t/p%03d", i),
			Data: map[string]any{"s": fmt.Sprintf("bulk_%d", i%5), "n": float64(i % 15), "tags": []any{fmt.Sprintf("g%d", i%7)}},
		})
	}
	if err := db.Batch(docs); err != nil {
		t.Fatal(err)
	}
	queries := []Query{
		{Collection: "t", Limit: 5},
		{Collection: "t", Where: []Filter{{Field: "s", Op: "==", Value: "open"}}, Limit: 2},
		{Collection: "t", Where: []Filter{{Field: "s", Op: "!=", Value: "bulk_0"}}, Limit: 10},
		{Collection: "t", Where: []Filter{{Field: "z", Op: "==", Value: nil}}},
		{Collection: "t", Where: []Filter{{Field: "b", Op: "==", Value: false}}},
		{Collection: "t", Where: []Filter{{Field: "n", Op: ">=", Value: float64(10)}, {Field: "n", Op: "<=", Value: float64(20)}}, OrderBy: "n", Desc: true, Limit: 8},
		{Collection: "t", Where: []Filter{{Field: "s", Op: "in", Value: []any{"open", "closed"}}}, OrderBy: "s", Desc: false, Limit: 3},
		{Collection: "t", Where: []Filter{{Field: "s", Op: "not-in", Value: []any{"bulk_0", "bulk_1", "bulk_2", "bulk_3", "bulk_4"}}}},
		{Collection: "t", Where: []Filter{{Field: "tags", Op: "array-contains", Value: "x"}}},
		{Collection: "t", Where: []Filter{{Field: "tags", Op: "array-contains", Value: float64(1)}}},
		{Collection: "t", Where: []Filter{{Field: "tags", Op: "array-contains", Value: true}}},
		{Collection: "t", Where: []Filter{{Field: "tags", Op: "array-contains", Value: nil}}},
		{Collection: "t", OrderBy: "n", Desc: true, Limit: 5},
		{Collection: "t", OrderBy: "n", Desc: false, Limit: 5},
		{Collection: "t", OrderBy: "arr", Desc: false, Limit: 4},
		{Collection: "t", OrderBy: "arr", Desc: true, Limit: 4},
		{Collection: "t", OrderBy: "obj", Desc: false, Limit: 4},
		{Collection: "t", OrderBy: "z", Desc: true, Limit: 5},
	}
	all, err := db.Run(Query{Collection: "t"})
	if err != nil {
		t.Fatal(err)
	}
	for qi, q := range queries {
		got, err := db.Run(q)
		if err != nil {
			t.Fatalf("q[%d] err: %v", qi, err)
		}
		var want []*Doc
		for _, d := range all {
			if matches(d.Data, q.Where) {
				want = append(want, d)
			}
		}
		if q.OrderBy != "" {
			sortDocs(want, q.OrderBy, q.Desc)
		}
		if q.Limit > 0 && len(want) > q.Limit {
			want = want[:q.Limit]
		}
		if len(got) != len(want) {
			t.Fatalf("q[%d] %+v: got %d docs, want %d", qi, q, len(got), len(want))
		}
		for i := range got {
			if got[i].Path != want[i].Path {
				t.Fatalf("q[%d] %+v: doc[%d] = %s, want %s", qi, q, i, got[i].Path, want[i].Path)
			}
		}
	}
}

func BenchmarkDBRunLimit(b *testing.B) {
	db := seedBenchDB(b, 5000)
	q := Query{Collection: "items", Limit: 10}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		docs, err := db.Run(q)
		if err != nil || len(docs) != 10 {
			b.Fatalf("len=%d err=%v", len(docs), err)
		}
	}
}

func BenchmarkDBRunWhereEq(b *testing.B) {
	db := seedBenchDB(b, 5000)
	q := Query{
		Collection: "items",
		Where:      []Filter{{Field: "status", Op: "==", Value: "open"}},
		Limit:      10,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		docs, err := db.Run(q)
		if err != nil || len(docs) != 10 {
			b.Fatalf("len=%d err=%v", len(docs), err)
		}
	}
}

func BenchmarkDBRunOrderByLimit(b *testing.B) {
	db := seedBenchDB(b, 5000)
	q := Query{
		Collection: "items",
		OrderBy:    "priority",
		Desc:       true,
		Limit:      10,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		docs, err := db.Run(q)
		if err != nil || len(docs) != 10 {
			b.Fatalf("len=%d err=%v", len(docs), err)
		}
	}
}

func BenchmarkDBRunWhereArrayContains(b *testing.B) {
	db := seedBenchDB(b, 5000)
	q := Query{
		Collection: "items",
		Where:      []Filter{{Field: "tags", Op: "array-contains", Value: "open"}},
		Limit:      10,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		docs, err := db.Run(q)
		if err != nil || len(docs) != 10 {
			b.Fatalf("len=%d err=%v", len(docs), err)
		}
	}
}

func BenchmarkDBBatchOverwriteLarge(b *testing.B) {
	dir := b.TempDir()
	old := Dir
	Dir = func() string { return dir }
	b.Cleanup(func() {
		assetSyncs.Wait()
		Dir = old
		CloseDBs()
	})
	c, err := ParseCapabilities(json.RawMessage(`{"db":{}}`))
	if err != nil {
		b.Fatal(err)
	}
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Bench</title><p>x"), Capabilities: c})
	if err != nil {
		b.Fatal(err)
	}
	db, err := OpenDB(a.ID, 0, Viewer{Agent: true})
	if err != nil {
		b.Fatal(err)
	}
	const n = 100
	big := strings.Repeat("abcdefgh", 8*1024) // 64 KB
	ops := make([]Op, n)
	for i := range n {
		ops[i] = Op{Op: "set", Path: fmt.Sprintf("blobs/d%03d", i), Data: map[string]any{"v": big, "i": float64(i)}}
	}
	if err := db.Batch(ops); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := db.Batch(ops); err != nil {
			b.Fatal(err)
		}
	}
}
