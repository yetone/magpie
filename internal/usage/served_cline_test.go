package usage

import "testing"

// ClinePass answers a cline-pass/ model under its virtual model config's
// name, the version's dot written "p" (cline-pass/deepseek-v4.1-flash-1017
// as vmc/deepseek-v4p1-flash-1017, hy125245 on X and zRain on Discord),
// with -contributor-fallbacks after it whether DeepSeek or a private pool
// answered (#3713), and since 11-30 as vmc/cw-<model>-fallbacks with the
// dot dropped (leon38998 on Discord, 12-03, the three names below as the
// replies carried them): the model asked for, whichever upstream served
// it. Another model under a vmc/ name, and a vmc/ name for a model not
// asked of ClinePass, are still swaps.
func TestSwappedClineServingName(t *testing.T) {
	for _, c := range [][2]string{
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/deepseek-v4p1-flash-1017"},
		{"cline/cline-pass/deepseek-v4.1-flash-1017", "vmc/deepseek-v4p1-flash-1017"},
		{"cline-pass/deepseek-v4.1-flash", "vmc/deepseek-v4p1-flash"},
		{"cline-pass/deepseek-v4.1-flash", "VMC/DeepSeek-V4p1-Flash"},
		{"cline-pass/glm-5.3", "vmc/glm-5p3"},
		{"cline-pass/deepseek-v4-pro", "vmc/deepseek-v4-pro"},
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/cw-deepseek-v41-flash-1017-fallbacks"},
		{"cline-pass/glm-5.3-flash", "vmc/cw-glm-53-flash-fallbacks"},
		{"cline-pass/glm-5.3", "vmc/cw-glm-53-fallbacks"},
		{"clinepass/cline-pass/glm-5.3", "vmc/cw-glm-53-fallbacks"},
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/deepseek-v4p1-flash-1017-contributor-fallbacks"},
		{"cline-pass/deepseek-v4.1-flash", "vmc/deepseek-v4p1-flash-contributor-fallbacks"},
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/deepseek-v4p1-flash-1017-fallbacks"},
		{"cline-pass/muse-spark-1.3-contributor", "vmc/muse-spark-1p3-contributor-fallbacks"},
	} {
		if Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is the model asked for", c[0], c[1])
		}
	}
	for _, c := range [][2]string{
		{"cline-pass/deepseek-v4-pro", "vmc/deepseek-v4p1-flash"},
		{"cline-pass/deepseek-v4.1-flash", "vmc/deepseek-v4p1-pro"},
		{"cline-pass/deepseek-v4.1-flash", "vmc/deepseek-v4p2-flash"},
		{"cline-pass/glm-5.3", "vmc/glm-5p3-flash"},
		{"deepseek/deepseek-v4.1-flash", "vmc/deepseek-v4p1-flash"},
		{"cline-pass/deepseek-v4.1-flash", "other/deepseek-v4p1-flash"},
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/deepseek-v4p1-flash-1017-contributor"},
		{"cline-pass/glm-5.3", "vmc/cw-glm-53-flash-fallbacks"},
		{"cline-pass/glm-5.3-flash", "vmc/cw-glm-53-fallbacks"},
		{"cline-pass/glm-5", "vmc/cw-glm-53-fallbacks"},
		{"cline-pass/deepseek-v4-pro", "vmc/cw-deepseek-v41-flash-1017-fallbacks"},
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/cw-deepseek-v41-pro-fallbacks"},
		{"cline-pass/glm-5.3", "vmc/cw-glm-53-other"},
		{"zai/glm-5.3", "vmc/cw-glm-53-fallbacks"},
		{"cline-pass/glm-5.3", "other/cw-glm-53-fallbacks"},
	} {
		if !Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is another model", c[0], c[1])
		}
	}
}

// A row kept marked swapped before is read back as not swapped when
// ClinePass named its vmc/ config for the model, in the cw-…-fallbacks
// names of 11-30 on (leon38998) too; a real swap stays one.
func TestKeptRowClineServingNameNotSwapped(t *testing.T) {
	c := &rowChunk{}
	c.add(Row{Record: Record{Model: "cline-pass/deepseek-v4.1-flash-1017", Served: "vmc/deepseek-v4p1-flash-1017"}, Swapped: true}, "", 0, false)
	c.add(Row{Record: Record{Model: "cline-pass/deepseek-v4-pro", Served: "vmc/deepseek-v4p1-flash"}, Swapped: true}, "", 1, false)
	c.add(Row{Record: Record{Model: "cline-pass/glm-5.3-flash", Served: "vmc/cw-glm-53-flash-fallbacks", Upstream: "openai-compatible-private"}, Swapped: true}, "", 2, false)
	c.add(Row{Record: Record{Model: "cline-pass/glm-5.3", Served: "vmc/cw-glm-53-flash-fallbacks"}, Swapped: true}, "", 3, false)
	for _, chunk := range []*rowChunk{c, c.pack().unpack()} {
		if chunk.row(0).Swapped || !chunk.row(1).Swapped || chunk.row(2).Swapped || !chunk.row(3).Swapped {
			t.Fatalf("serving name %v, another model %v, cw serving name %v, cw another model %v",
				chunk.row(0).Swapped, chunk.row(1).Swapped, chunk.row(2).Swapped, chunk.row(3).Swapped)
		}
		if chunk.row(2).Upstream != "openai-compatible-private" {
			t.Fatalf("upstream %q", chunk.row(2).Upstream)
		}
	}
}
