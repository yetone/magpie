package budget

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/usage"
)

// A name is cut on a whole character, and one that fits stays itself.
func TestName(t *testing.T) {
	for _, s := range []string{"", "gpt-6.1-sol", strings.Repeat("a", NameMost)} {
		if got := Name(s); got != s {
			t.Errorf("Name(%.20q) = %.20q", s, got)
		}
	}
	long := "a" + strings.Repeat("模", NameMost)
	got := Name(long)
	if !utf8.ValidString(got) || len(got) > NameMost+len("…") || !strings.HasPrefix(long, strings.TrimSuffix(got, "…")) {
		t.Errorf("cut to %d bytes: %.20q", len(got), got)
	}
}

// Every name of a row its caller or its provider gave is cut, and a row
// with names as they are is the same row.
func TestNamedCutsEveryName(t *testing.T) {
	long := strings.Repeat("a", 1<<20)
	rec := named(usage.Record{Agent: long, Model: long, Requested: long, Served: long, Wire: long, Upstream: long,
		Effort: long, TierServed: long, ErrType: long, RequestID: long, ResponseID: long, Stop: long})
	for what, s := range map[string]string{"agent": rec.Agent, "model": rec.Model, "requested": rec.Requested,
		"served": rec.Served, "wire": rec.Wire, "upstream": rec.Upstream, "effort": rec.Effort, "tier served": rec.TierServed,
		"error type": rec.ErrType, "request id": rec.RequestID, "response id": rec.ResponseID, "stop": rec.Stop} {
		if len(s) > NameMost+len("…") {
			t.Errorf("%s keeps %d bytes", what, len(s))
		}
	}
	short := usage.Record{Agent: "codex", Model: "gpt-6.1-sol", RequestID: "req_1", Stop: "stop", Error: long}
	if got := named(short); got.Agent != "codex" || got.Model != "gpt-6.1-sol" || got.RequestID != "req_1" || got.Stop != "stop" || got.Error != long {
		t.Error("a row with short names came back another")
	}
}
