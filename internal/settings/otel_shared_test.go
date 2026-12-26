package settings

import (
	"fmt"
	"maps"
	"testing"
)

// Every call through the gateway asks a few times over whether it is
// exported. That makes no copy of the settings, however many there are, and
// an override given in the environment stays out of the ones kept.
func TestOTelExportCopiesNoSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	saved := map[string]string{"X-Team": "blue"}
	s := Settings{OTel: OTel{Enabled: true, Endpoint: "http://127.0.0.1:4318", Headers: maps.Clone(saved)}, ModelIDs: map[string]string{}}
	for i := range 400 {
		s.ModelIDs[fmt.Sprintf("group-%d", i)] = fmt.Sprintf("vendor/model-%d", i)
	}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	ask := func() OTel {
		t.Helper()
		o, err := OTelExport()
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if o := ask(); !o.Enabled || o.Endpoint != "http://127.0.0.1:4318" || !maps.Equal(o.Headers, saved) {
		t.Fatalf("%+v", o)
	}
	r := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			ask()
		}
	})
	t.Logf("%d ns, %d B, %d allocations", r.NsPerOp(), r.AllocedBytesPerOp(), r.AllocsPerOp())
	if r.AllocedBytesPerOp() > 4<<10 {
		t.Fatalf("%d bytes allocated for one ask: the settings copied?", r.AllocedBytesPerOp())
	}

	t.Setenv("MAGPIE_OTEL_ENABLED", "false")
	t.Setenv("MAGPIE_OTEL_HEADERS", "X-Team=red,X-Other=1")
	if o := ask(); o.Enabled || !maps.Equal(o.Headers, map[string]string{"X-Team": "red", "X-Other": "1"}) {
		t.Fatalf("overridden: %+v", o)
	}
	if o := Shared().OTel; !o.Enabled || !maps.Equal(o.Headers, saved) {
		t.Fatalf("the override went into the settings kept: %+v", o)
	}
}
