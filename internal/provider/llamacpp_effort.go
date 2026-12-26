package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// A custom Chat provider on this machine or the LAN can be llama-server
// too. Its list must name llama.cpp as the owner before we ask for /props.
func (p *Provider) localChat() bool {
	return p.Preset == "" && p.Account == nil && local(strings.ToLower(hostnameOf(p.Chat)))
}

// llamaCppEfforts reads the loaded template once alongside the Chat list.
// /props describes one model, never the whole of a router's list.
func (p *Provider) llamaCppEfforts(ctx context.Context, list string, ms []catalog.Model) {
	preset := p.Preset == LlamaCppPreset
	if len(ms) == 0 || !preset && (!p.localChat() || !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.LlamaCpp })) {
		return
	}
	root, ok := strings.CutSuffix(list, "/models")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(root, "/v1")+"/props", nil)
	if err != nil || p.Sign(ctx, req, Chat, nil) != nil {
		return
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	var props struct {
		Alias    string `json:"model_alias"`
		Template string `json:"chat_template"`
		Caps     struct {
			Supports *bool    `json:"supports_reasoning_effort"`
			Levels   []string `json:"reasoning_effort_levels"`
			Rejected []string `json:"reasoning_effort_rejected"`
		} `json:"chat_template_caps"`
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || json.Unmarshal(b, &props) != nil {
		return
	}
	caps := props.Caps
	if len(caps.Levels) == 0 || caps.Supports != nil && !*caps.Supports {
		return
	}
	levels, off := llamaCppLevels(caps.Levels, caps.Rejected, props.Template)
	if len(levels) == 0 {
		return
	}
	for i := range ms {
		m := &ms[i]
		if !preset && !m.LlamaCpp || m.Draws || m.Films || m.Decides || m.Serves != "" {
			continue
		}
		if props.Alias == m.ID || props.Alias == "" && len(ms) == 1 {
			m.Efforts, m.Reasoning = levels, true
			m.TemplateEffort, m.TemplateOff = true, off
		}
	}
}

func llamaCppLevels(listed, rejected []string, template string) ([]string, bool) {
	// llama-server b13030 probes none through max with enable_thinking
	// true, never "off" (common/jinja/caps.cpp). Qwen4's template tests
	// for that word separately. Don't offer off from positive levels alone.
	off := !slices.Contains(rejected, "off") && (slices.Contains(listed, "off") ||
		strings.Contains(template, "enable_thinking") && llamaCppOff.MatchString(template))
	var levels []string
	for _, level := range Levels {
		if level == "none" && off || slices.Contains(listed, level) && !slices.Contains(rejected, level) {
			levels = append(levels, level)
		}
	}
	return levels, off
}

// Look for the branch that sets off, not a comparison that may reject it.
var llamaCppOff = lazyre.New(`\{%-?\s*set\s+effort\s*=\s*["']off["']\s*-?%\}`)

// LlamaCppTemplate says whether this model takes effort in template kwargs
// and whether its word for none is off. No network call on a turn.
func (p *Provider) LlamaCppTemplate(ctx context.Context) (effort, off bool) {
	if p.Preset != LlamaCppPreset && !p.localChat() {
		return false, false
	}
	model := p.modelOf(ctx)
	if model == "" || Reasonless(p.ID, model) {
		return false, false
	}
	for _, m := range p.liveByID(model) {
		if m.TemplateEffort {
			return true, m.TemplateOff
		}
	}
	// An older server without /props, or one whose list the user turned
	// off: use the levels the user supplied on the llama.cpp preset. Levels
	// kept of a model's own known ones only narrow the menu (#92), so they
	// say nothing of the template.
	if p.Preset == LlamaCppPreset {
		key := p.ID + "/" + model
		s := heldSettings()
		levels := s.ModelEffortOverrides[key]
		if len(levels) == 0 && len(p.Known(model)) == 0 {
			levels = s.ModelEfforts[key]
		}
		return len(levels) > 0, slices.Contains(levels, "none")
	}
	return false, false
}
