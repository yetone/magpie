package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A request that names no output_config anywhere has none, found without
// decoding its conversation; one that names it, in any case or in a
// turn, is read as before.
func TestOutputConfigEffortReadOnlyWhereNamed(t *testing.T) {
	turns := strings.Repeat(`{"role":"user","content":"fix the build_config of my_output"},`, 200)
	for _, c := range []struct{ body, want string }{
		{`{"model":"m","messages":[` + turns + `{"role":"user","content":"hi"}]}`, ""},
		{`{"model":"m","output_config":{"effort":"high"},"messages":[` + turns + `{"role":"user","content":"hi"}]}`, "high"},
		{`{"model":"m","Output_Config":{"effort":"max"},"messages":[]}`, "max"},
		{`{"model":"m","OUTPUT_CONFIG":{"effort":"low"},"messages":[]}`, "low"},
		{`{"model":"m","messages":[` + turns + `{"role":"system","output_config":{"effort":"medium"}},{"role":"user","content":"hi"}]}`, "medium"},
		{`{"model":"m","output_config":{"format":{"type":"json"}},"messages":[]}`, ""},
		{`{"output_config":{"effort":"xhigh"}}`, "xhigh"},
		{`output_confi`, ""},
	} {
		if got := outputConfigEffort([]byte(c.body)); got != c.want {
			t.Errorf("%.60s…: %q, want %q", c.body, got, c.want)
		}
	}
	none := []byte(`{"model":"m","messages":[` + turns + `{"role":"user","content":"hi"}]}`)
	if n := testenv.AllocsPerRun(20, func() { outputConfigEffort(none) }); n != 0 {
		t.Errorf("a body naming no output_config was decoded: %v allocations", n)
	}
}

func TestHasNameFold(t *testing.T) {
	for _, c := range []struct {
		body string
		want bool
	}{
		{`x"output_config"`, true},
		{`"OutPut_ConFig"`, true},
		{`output_config`, true},
		{`_output_configx`, true},
		{`output-config`, false},
		{`outpu_config`, false},
		{`_config output`, false},
		{`output_confi`, false},
		{``, false},
		{`ouTput_config_`, true},
		{`output_c0nfig`, false},
		{`OUTPUT@CONFIG`, false},
	} {
		if got := hasNameFold([]byte(c.body), "output_config"); got != c.want {
			t.Errorf("%q: %v", c.body, got)
		}
	}
	if !hasNameFold([]byte("xxThinkingyy"), "thinking") || hasNameFold([]byte("thinkin"), "thinking") {
		t.Error("a name of letters alone")
	}
}
