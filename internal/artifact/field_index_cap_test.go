package artifact

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// seedFieldDB is a store of n docs in items, each with a status.
func seedFieldDB(t *testing.T, n int) *DB {
	t.Helper()
	dir := t.TempDir()
	old := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() {
		assetSyncs.Wait()
		CloseDBs()
		Dir = old
	})
	c, err := ParseCapabilities(json.RawMessage(`{"db":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Idx</title><p>x"), Capabilities: c})
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(a.ID, 0, Viewer{Agent: true})
	if err != nil {
		t.Fatal(err)
	}
	ops := make([]Op, 0, n)
	for i := range n {
		status := "closed"
		if i%50 == 0 {
			status = "open"
		}
		ops = append(ops, Op{Op: "set", Path: fmt.Sprintf("items/d%05d", i), Data: map[string]any{"status": status}})
	}
	if err := db.Batch(ops); err != nil {
		t.Fatal(err)
	}
	return db
}

// fieldIndexes is the store's docs_jf_ indexes on disk, name → CREATE.
func fieldIndexes(t *testing.T, db *DB) map[string]string {
	t.Helper()
	h, err := handle(db.id, false)
	if err != nil || h == nil {
		t.Fatalf("handle: %v", err)
	}
	rows, err := h.Query(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND name LIKE 'docs_jf_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			t.Fatal(err)
		}
		out[name] = ddl
	}
	return out
}

func queryEq(t *testing.T, db *DB, field string) {
	t.Helper()
	if _, err := db.Run(Query{Collection: "items", Where: []Filter{{Field: field, Op: "==", Value: "x"}}}); err != nil {
		t.Fatal(err)
	}
}

// A page's script picks the fields that get an index. Queries sent at
// once each passed the cap before any index was recorded, so 80 of them
// built 80 indexes against a cap of 12.
func TestFieldIndexCapHoldsUnderParallelQueries(t *testing.T) {
	db := seedFieldDB(t, 300)
	var wg sync.WaitGroup
	for i := range 80 {
		wg.Go(func() {
			q := Query{Collection: "items", Where: []Filter{{Field: fmt.Sprintf("nofield%d", i), Op: "==", Value: "x"}}}
			if _, err := db.Run(q); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(fieldIndexes(t, db)); n > autoIndexMaxPer {
		t.Fatalf("%d field indexes on disk, cap %d", n, autoIndexMaxPer)
	}
}

// The cap was counted in memory only, so every restart gave out 12 more.
func TestFieldIndexCapHoldsAcrossRestart(t *testing.T) {
	db := seedFieldDB(t, 300)
	for round := range 3 {
		for i := range autoIndexMaxPer {
			queryEq(t, db, fmt.Sprintf("r%dfield%d", round, i))
		}
		if round == 0 && len(fieldIndexes(t, db)) != autoIndexMaxPer {
			t.Fatalf("first round built %d indexes, want %d", len(fieldIndexes(t, db)), autoIndexMaxPer)
		}
		CloseDBs()
	}
	if n := len(fieldIndexes(t, db)); n > autoIndexMaxPer {
		t.Fatalf("%d field indexes on disk after restarts, cap %d", n, autoIndexMaxPer)
	}
}

// An == index held coll and path for every doc, the ones without the
// field too, so a query on an absent field grew data.db by every path's
// bytes, none of them counted against the quota. It holds only the docs
// with the field now, and the query still uses it.
func TestFieldIndexHoldsOnlyDocsWithTheField(t *testing.T) {
	db := seedFieldDB(t, 300)
	queryEq(t, db, "absent")
	queryEq(t, db, "status")
	idx := fieldIndexes(t, db)
	if len(idx) != 2 {
		t.Fatalf("indexes %v, want 2", idx)
	}
	for name, ddl := range idx {
		if !strings.Contains(ddl, "WHERE json_type(body, ") || !strings.HasSuffix(ddl, "IS NOT NULL") {
			t.Errorf("%s holds every doc: %s", name, ddl)
		}
	}
	h, _ := handle(db.id, false)
	whereSQL, args, _ := buildWhereSQL([]Filter{{Field: "status", Op: "==", Value: "open"}})
	rows, err := h.Query(`EXPLAIN QUERY PLAN SELECT path FROM docs WHERE coll = ?`+whereSQL, append([]any{"items"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail + "\n")
	}
	if !strings.Contains(plan.String(), "docs_jf_") {
		t.Fatalf("an == query doesn't use its field index:\n%s", plan.String())
	}
	got, err := db.Run(Query{Collection: "items", Where: []Filter{{Field: "status", Op: "==", Value: "open"}}})
	if err != nil || len(got) != 6 {
		t.Fatalf("status == open: %d docs, %v; want 6", len(got), err)
	}
}

// A store an older magpie indexed, with an index over every doc and more
// than the cap, is brought back within it when first touched.
func TestFieldIndexOldOnesDropped(t *testing.T) {
	db := seedFieldDB(t, 300)
	h, _ := handle(db.id, false)
	for i := range 20 {
		if _, err := h.Exec(fmt.Sprintf(`CREATE INDEX docs_jf_%016x ON docs(coll, json_type(body, '$."f%d"'), path)`, i, i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Exec(`CREATE INDEX docs_jf_00000000000000ff ON docs(coll, json_type(body, '$."g"')) WHERE json_type(body, '$."g"') IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	CloseDBs()
	queryEq(t, db, "status")
	idx := fieldIndexes(t, db)
	if len(idx) != 2 {
		t.Fatalf("indexes after first touch %v, want the partial old one and status's", idx)
	}
	if _, ok := idx["docs_jf_00000000000000ff"]; !ok {
		t.Fatalf("a partial index from before was dropped: %v", idx)
	}
}
