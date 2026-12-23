package catalog

import "testing"

// A snapshot's date is a day there is, at the end of an id, in one of the
// ways vendors write one.
func TestSnapshot(t *testing.T) {
	for _, c := range []struct{ id, name, date string }{
		{"deepseek-v4.1-flash-1214", "deepseek-v4.1-flash", "1214"},
		{"deepseek-v4.1-flash-0229", "deepseek-v4.1-flash", "0229"},
		{"doubao-seed-261214", "doubao-seed", "261214"},
		{"claude-opus-4-5-20251101", "claude-opus-4-5", "20251101"},
		{"gpt-4o-2024-05-13", "gpt-4o", "2024-05-13"},
	} {
		if name, date, ok := Snapshot(c.id); !ok || name != c.name || date != c.date {
			t.Errorf("Snapshot(%s) = %q, %q, %v; want %q, %q", c.id, name, date, ok, c.name, c.date)
		}
	}
	for _, id := range []string{
		"", "1214", "-1214", "m-0000", "m-0231", "m-1301", "m-0100", "m-261301", "m-991214", "m-19991214", "m-20261301",
		"m-2026-13-01", "m-1999-12-14", "m-2026-12", "m1214", "m-1214-eco", "m-1214 ", "m-12a4", "m-+123", "deepseek-v4.1-flash",
	} {
		if name, date, ok := Snapshot(id); ok {
			t.Errorf("Snapshot(%q) = %q, %q", id, name, date)
		}
	}
}

// SnapshotPriced answers for a dated id alone, by the provider asked, and
// PricedBy never does (TestDashedSnapshotIsNotPriced).
func TestSnapshotPriced(t *testing.T) {
	writeCatalog(t, `{"deepseek": {"models": {"deepseek-v4.1-flash": {"id": "deepseek-v4.1-flash", "cost": {"input": 0.15, "output": 0.6}}}},
	  "other": {"models": {"m-x": {"id": "m-x", "cost": {"input": 1, "output": 2}}}}}`)
	for _, id := range []string{"deepseek-v4.1-flash-1214", "deepseek/DeepSeek-V4.1-Flash-1214", "deepseek-v4.1-flash-1214[1m]"} {
		if pr, name, ok := SnapshotPriced("deepseek", id); !ok || pr.Input != 0.15 || name != "deepseek-v4.1-flash" {
			t.Errorf("SnapshotPriced(deepseek, %s) = %+v, %q, %v", id, pr, name, ok)
		}
		if pr, ok := PricedBy([]string{"deepseek"}, id); ok {
			t.Errorf("PricedBy(deepseek, %s) = %+v", id, pr)
		}
	}
	for _, id := range []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash-0000", "m-x-1214"} {
		if pr, name, ok := SnapshotPriced("deepseek", id); ok {
			t.Errorf("SnapshotPriced(deepseek, %s) = %+v, %q", id, pr, name)
		}
	}
}
