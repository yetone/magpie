package catalog

import (
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// SyntheticAPI says u is Synthetic's own API (api.synthetic.new), whose
// model list says each model's reasoning levels, its reasoning switch and
// its reply limit (syntheticFacts).
func SyntheticAPI(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	return err == nil && strings.EqualFold(u.Hostname(), "api.synthetic.new")
}

// syntheticFacts keeps the capabilities Synthetic lists, including for an
// Infinite alias whose underlying Hugging Face id isn't its request id
// (zent00, #7430). Its models docs describe Infinite as a separate service
// mode, so keep both ids and name that mode in its otherwise identical label.
func syntheticFacts(m *Model, r liveModel) {
	if p, ok := r.ReasoningParameters.(map[string]any); ok {
		if levels := levelsOf(p["efforts"]); len(levels) > 0 {
			m.Efforts = levels
		}
	}
	if slices.Contains(strs(r.SupportedFeatures), "reasoning") {
		m.Reasoning = true
	}
	// A fractional or out-of-int-range value is no usable token limit;
	// keep the compatible field already read instead of truncating it.
	if n, ok := r.OutputLength.(float64); ok && n > 0 && n < math.Exp2(strconv.IntSize-1) && math.Trunc(n) == n {
		m.Output = int(n)
	}
	if strings.HasPrefix(m.ID, "infinite:") && !strings.Contains(strings.ToLower(m.Name), "infinite") {
		m.Name += " (Infinite)"
	}
}

// KeepListedLevels gives each model of out the levels its own list gave it,
// in place of the ones Decorate took from the catalog: Synthetic's list
// names levels the catalog lacks (xhigh), and an Infinite alias no catalog
// knows by its id (#7430). A model its list gave no levels keeps the
// catalog's.
func KeepListedLevels(out, live []Model) {
	listed := make(map[string][]string, len(live))
	for _, m := range live {
		if len(m.Efforts) > 0 {
			listed[m.ID] = m.Efforts
		}
	}
	for i, m := range out {
		if levels, ok := listed[m.ID]; ok {
			out[i].Efforts = levels
		}
	}
}
