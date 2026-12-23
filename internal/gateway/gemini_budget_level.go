package gateway

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// budgetRefusal is a Gemini 4's 400 for a thinkingBudget, on Vertex AI and
// Google AI Studio alike: "Thinking budget is not supported for this
// model. Use thinking level instead." (#2083, #9964).
var budgetRefusal = lazyre.New(`(?i)thinking[ _]?budget is not supported`)

// budgetRefused is the fits key of a model that turned a thinkingBudget
// away: from then on it is asked a level from the start.
func budgetRefused(model string) string { return "thinking budget\x00" + model }

// geminiBudgetAsLevel asks a Gemini 4 or later model on Gemini's own API
// (Vertex AI, Google AI Studio, a custom provider's Gemini URL) for a
// thinking level where the client's request named a budget, which every
// Gemini 4 turns away. A Gemini client's request goes on as it came
// (passthrough), and Antigravity CLI's, on a custom model with no level of
// its own, asks thinkingBudget -1 (agy 1.5.29, testdata/agy-gemini4), so
// a Gemini 4 Hydrogen picked in agy was a 400 on every turn (TomXPRIME,
// T_t__biu on X, #9964). The level is the budget's nearest of the model's
// own (geminiLevelForEfforts): -1, the model's own choice, goes as no
// level at all, and 0 as the least level it has (low where its levels
// aren't known), since Gemini 4 can't stop thinking. A request naming a
// level too keeps that level. Gemini's OpenAI-compatible API is sent the
// same for extra_body's google thinking_config (geminiLevelBody leaves
// that API's body alone).
//
// Gemini 2.5 takes budgets only and Gemini 3 takes both, so either one's
// body goes as it came; so does one whose id names no generation and whose
// levels aren't known (geminiGeneration), until it turns a budget away
// (refused: the model is then asked a level, the request again and the
// model's later ones, budgetRefused).
func geminiBudgetAsLevel(p provider.Provider, proto provider.Protocol, model, upstream string, body []byte, refused bool) []byte {
	m := strings.ToLower(model)
	later := geminiGeneration(m) >= 4 || geminiGeneration(strings.ToLower(upstream)) >= 4
	switch proto {
	case provider.Gemini:
		if !later && !refused || !bodyHas(body, "hinkingBudget") && !bodyHas(body, "hinking_budget") {
			return body
		}
		return geminiNativeBudgetAsLevel(p, m, body)
	case provider.CodeAssist:
		if !later && !refused || !bodyHas(body, "hinkingBudget") && !bodyHas(body, "hinking_budget") {
			return body
		}
		return rewriteTopMember(body, "request", func(raw []byte) ([]byte, bool) {
			next := geminiNativeBudgetAsLevel(p, m, raw)
			if bytes.Equal(next, raw) {
				return nil, false
			}
			return next, true
		})
	case provider.Chat:
		if !refused && !(later && geminiCompat(p.VendorHost(), model)) || !bodyHas(body, "hinking_budget") && !bodyHas(body, "hinkingBudget") {
			return body
		}
		return geminiCompatBudgetAsLevel(p, m, body)
	}
	return body
}

// geminiNativeBudgetAsLevel is a generateContent body's thinkingConfig,
// in either spelling, with its budget as a level (geminiBudgetAsLevel).
func geminiNativeBudgetAsLevel(p provider.Provider, m string, body []byte) []byte {
	var tops map[string]json.RawMessage
	if decodeJSONView(body, &tops) != nil || tops == nil {
		return body
	}
	gcKey := "generationConfig"
	if _, ok := tops[gcKey]; !ok {
		gcKey = "generation_config"
	}
	raw, ok := tops[gcKey]
	if !ok {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var gc map[string]any
	if dec.Decode(&gc) != nil || gc == nil {
		return body
	}
	tcKey := "thinkingConfig"
	if _, ok := gc[tcKey]; !ok {
		tcKey = "thinking_config"
	}
	tc, _ := gc[tcKey].(map[string]any)
	if !budgetAsLevel(p, m, tc, "thinkingLevel") {
		return body
	}
	gc[tcKey] = tc
	return withTopMembers(body, map[string]any{gcKey: gc})
}

// geminiCompatBudgetAsLevel is a Chat body's extra_body.google
// thinking_config with its budget as a level (geminiBudgetAsLevel).
func geminiCompatBudgetAsLevel(p provider.Provider, m string, body []byte) []byte {
	var tops map[string]json.RawMessage
	if decodeJSONView(body, &tops) != nil || tops == nil {
		return body
	}
	raw, ok := tops["extra_body"]
	if !ok {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var eb map[string]any
	if dec.Decode(&eb) != nil || eb == nil {
		return body
	}
	google, _ := eb["google"].(map[string]any)
	key := "thinking_config"
	if _, ok := google[key]; !ok {
		key = "thinkingConfig"
	}
	tc, _ := google[key].(map[string]any)
	if !budgetAsLevel(p, m, tc, "thinking_level") {
		return body
	}
	google[key] = tc
	eb["google"] = google
	return withTopMembers(body, map[string]any{"extra_body": eb})
}

// budgetAsLevel takes tc's budget, in either spelling, out of it and puts
// in its place the level it is nearest of the model's, under levelKey,
// unless tc names a level already; false when tc has no budget.
func budgetAsLevel(p provider.Provider, m string, tc map[string]any, levelKey string) bool {
	var budget json.Number
	found := false
	for _, k := range [...]string{"thinkingBudget", "thinking_budget"} {
		v, ok := tc[k]
		if !ok {
			continue
		}
		if n, isNum := v.(json.Number); isNum && budget == "" {
			budget = n
		}
		delete(tc, k)
		found = true
	}
	if !found {
		return false
	}
	for _, k := range [...]string{"thinkingLevel", "thinking_level"} {
		if l, _ := tc[k].(string); strings.TrimSpace(l) != "" {
			return true // the level the client named stands
		}
	}
	b, err := budget.Int64()
	if err != nil {
		if f, ferr := budget.Float64(); ferr == nil {
			b, err = int64(f), nil
		}
	}
	if err != nil || b < 0 {
		// -1, the model's own choice: no level says it
		return true
	}
	efforts := p.Efforts(m)
	if len(efforts) == 0 {
		efforts = catalog.EffortsOf(m)
	}
	if b == 0 {
		// off: a Gemini 4 can't stop thinking, and thinks least at its
		// lowest, or at low, which every Gemini 4 takes
		level := ""
		for _, l := range efforts {
			at := slices.Index(effortRank, l)
			if l != "none" && at >= 0 && (level == "" || at < slices.Index(effortRank, level)) {
				level = l
			}
		}
		if level == "" {
			level = "low"
		}
		tc[levelKey] = level
		return true
	}
	tc[levelKey] = geminiLevelForEfforts(m, effortOfBudget(int(b)), efforts)
	return true
}
