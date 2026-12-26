package gateway

// A gateway key can be held to a range of thinking levels, "only low to
// high" (access.Key.EffortMin and EffortMax; Yi_timeL on X). A request made
// with it is never refused for the level it asks: one above the range goes
// at its top, one below it, thinking off among those, at its bottom, each
// as the model asked has them (catalog.EffortRange).
//
// It is held where a request leaves, not where it comes in: the level may
// be the agent's own, a group's, a rule's, a member's, a map's or the
// provider's extra body's, and each member of a group has levels of its
// own. So there are two places:
//   - withinKeyLevels, on every try in the client's own API, once whatever
//     picks a level has (serve), which also names the top where a request
//     naming none would think above it;
//   - toppedForKey, on the body as it goes on the wire (forwardOnce), which
//     only ever lowers: the last word on a level translated, fitted, asked
//     again or added on the way.
//
// What doesn't go through those is held where it is sent: Codex's own
// requests to OpenAI (codexWithinKeyLevels), a count (countOn), a plugin's
// provider that takes requests as sent (relayAsSent), a vendor's own API and
// a Realtime session (key_levels_routes.go).
//
// Both read a level wherever a request may name one (levelSpots) and write
// over that value alone, every other byte as it came. A key without the
// setting is asked nothing of: its requests aren't read for it.

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// levelKind is how a member of a request says how much to think.
type levelKind uint8

const (
	levelNamed  levelKind = iota // a level's name: "high"
	levelBudget                  // the tokens to think with
	levelSwitch                  // on or off: a bool, or thinking.type
)

// levelSpot is one place a request says how much to think.
type levelSpot struct {
	kind    levelKind
	in      string // the object it is in, by levelName; "" at the top
	v0, v1  int    // its value, in the body
	word    string // a level's, in EffortRank's words: "none" for off, "" for one that leaves it to the model
	budget  int    // a budget's: 0 is off, less leaves it to the model
	off     bool   // a switch's
	isInput bool   // named by an item of the conversation, not by the request
}

// levelObjects are the objects of a request, by levelName, that say how
// much to think or hold one that does, in every API magpie serves or asks:
// reasoning (Responses, OpenRouter), output_config and thinking (Anthropic,
// DeepSeek, Zhipu), chat_template_kwargs (vLLM, SGLang), extra_body's
// google.thinking_config (Gemini's Chat API), generationConfig's
// thinkingConfig (Gemini), request (Code Assist's envelope), Bedrock's
// additionalModelRequestFields and reasoning_config, parameters (DashScope's
// own API), and a Realtime event's session, response and setup.
var levelObjects = map[string]bool{
	"reasoning": true, "outputconfig": true, "thinking": true, "chattemplatekwargs": true,
	"extrabody": true, "google": true, "generationconfig": true, "thinkingconfig": true,
	"request": true, "additionalmodelrequestfields": true, "reasoningconfig": true,
	"parameters": true, "session": true, "response": true, "setup": true,
}

// levelName is a member's name as the APIs' two spellings of one read:
// thinking_config and thinkingConfig are thinkingconfig. "" for one too long
// to be any of a level's.
func levelName(key []byte) string {
	k, ok := keyName(key)
	if !ok || len(k) > 32 {
		return ""
	}
	var b [32]byte
	n := 0
	for _, c := range k {
		if c == '_' {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c |= 0x20
		}
		b[n] = c
		n++
	}
	return string(b[:n])
}

// levelSpots are the places body, a request in proto's words, says how much
// to think, in their order. What the conversation holds, a tool's arguments
// among it, isn't looked in, but for the two items of it that set a level: a
// Messages turn's own output_config, and Codex's configuration_update.
func levelSpots(proto provider.Protocol, body []byte) []levelSpot {
	_, members, ok := topMembers(body)
	if !ok {
		return nil
	}
	w := levelWalk{proto: proto, body: body}
	lead := skipJSONSpace(body, 0)
	for _, m := range members {
		w.member("", 0, lead+m.k0, lead+m.k1, lead+m.v0, lead+m.v1)
	}
	return w.spots
}

type levelWalk struct {
	proto   provider.Protocol
	body    []byte
	spots   []levelSpot
	isInput bool
}

// object reads the members of the object at [v0, v1).
func (w *levelWalk) object(in string, depth, v0, v1 int) {
	eachMemberAt(w.body[v0:v1], func(a, b, c, d int) bool {
		w.member(in, depth, v0+a, v0+b, v0+c, v0+d)
		return true
	})
}

func (w *levelWalk) member(in string, depth, k0, k1, v0, v1 int) {
	name, val := levelName(w.body[k0:k1]), w.body[v0:v1]
	if name == "" || len(val) == 0 {
		return
	}
	switch val[0] {
	case '{':
		if depth < 5 && levelObjects[name] {
			w.object(name, depth+1, v0, v1)
		}
		return
	case '[':
		if in != "" {
			return
		}
		switch {
		case name == "messages" && hasNameFold(val, "output_config"):
			w.items(v0, v1, "outputconfig")
		case name == "input" && bodyHas(val, "configuration_update"):
			w.items(v0, v1, "reasoning")
		}
		return
	}
	s := levelSpot{in: in, v0: v0, v1: v1, isInput: w.isInput}
	str, quoted := stringBytes(val)
	switch name {
	case "reasoningeffort", "thinkinglevel", "thinkingeffort":
		s.kind = levelNamed
	case "effort":
		if in != "reasoning" && in != "outputconfig" && in != "thinking" && in != "reasoningconfig" {
			return
		}
		s.kind = levelNamed
	case "think": // Ollama's own API: a level, or a switch
		if in != "" {
			return
		}
		s.kind = levelNamed
		if !quoted {
			s.kind = levelSwitch
		}
	case "budgettokens", "thinkingbudget", "thinkingbudgettokens", "reasoningbudget":
		s.kind = levelBudget
	case "maxtokens":
		if in != "reasoning" {
			return
		}
		s.kind = levelBudget
	case "tokenbudget": // Cohere's
		if in != "thinking" {
			return
		}
		s.kind = levelBudget
	case "type":
		if in != "thinking" && in != "reasoningconfig" || !quoted {
			return
		}
		s.kind = levelSwitch
		s.off = strings.EqualFold(string(str), "disabled")
	case "enabled":
		if in != "reasoning" && in != "thinking" {
			return
		}
		s.kind = levelSwitch
	case "enablethinking":
		s.kind = levelSwitch
	case "thinking":
		if in != "chattemplatekwargs" {
			return
		}
		s.kind = levelSwitch
	default:
		return
	}
	switch s.kind {
	case levelNamed:
		switch {
		case quoted:
			s.word = levelOf(string(str), w.proto == provider.Responses && in == "reasoning")
		case val[0] >= '0' && val[0] <= '9':
			// Gemini's API takes an enum by its number too: a level no
			// range knows, held as one above it
			s.word = string(val)
		}
	case levelBudget:
		if !quoted {
			str = val
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(string(str)), 64)
		if err != nil {
			return // null, or nothing any API reads as a budget
		}
		s.budget = int(max(min(n, 1<<30), -1))
	case levelSwitch:
		if name != "type" {
			if val[0] != 't' && val[0] != 'f' {
				return
			}
			s.off = val[0] == 'f'
		}
	}
	w.spots = append(w.spots, s)
}

// items reads the level each item of the array at [v0, v1) sets, in its
// member of the name in.
func (w *levelWalk) items(v0, v1 int, in string) {
	w.isInput = true
	defer func() { w.isInput = false }()
	for i := skipJSONSpace(w.body, v0+1); i < v1 && w.body[i] != ']'; {
		end := skipJSONValue(w.body, i)
		if w.body[i] == '{' && (in == "outputconfig" || bodyHas(w.body[i:end], "configuration_update")) {
			at := i
			update := in == "outputconfig"
			eachMember(w.body[at:end], func(k, v []byte) bool {
				if !update && keyIs(k, "type") {
					t, _ := stringBytes(v)
					update = string(t) == "configuration_update"
				}
				return true
			})
			if update {
				eachMemberAt(w.body[at:end], func(a, b, c, d int) bool {
					if w.body[at+c] == '{' && levelName(w.body[at+a:at+b]) == in {
						w.object(in, 1, at+c, at+d)
					}
					return true
				})
			}
		}
		i = skipJSONSpace(w.body, end)
		if i < v1 && w.body[i] == ',' {
			i = skipJSONSpace(w.body, i+1)
		}
	}
}

// levelOf is a level named in a request in EffortRank's words: Gemini's
// THINKING_LEVEL_HIGH is high, off is none, and one that leaves the level
// to the model is "". Responses' "disabled" is Codex's persistent
// (responsesEffort); any other API's is off.
func levelOf(s string, responses bool) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "thinking_level_")
	switch s {
	case "auto", "default", "dynamic", "unspecified", "adaptive":
		return ""
	case "off":
		return "none"
	case "disabled":
		if responses {
			return provider.PersistentEffort
		}
		return "none"
	}
	return catalog.EffortLevel(s)
}

// budgetLevel is the level a budget of n tokens is nearest, 24576 as high:
// Gemini's figure for it, and the most its Flash takes.
func budgetLevel(n int) string {
	if n > 24000 && n <= 24576 {
		return "high"
	}
	return effortOfBudget(n)
}

// levelBudgetOf is the budget a level goes as.
func levelBudgetOf(level string) int {
	switch level {
	case "none":
		return 0
	case "minimal":
		return 1024
	}
	return budgetOf(effortOf(level))
}

// levelFit is what a request to one model is held to.
type levelFit struct {
	held   catalog.EffortRange
	proto  provider.Protocol // the API body is in
	model  string            // the model asked, by its vendor's name
	levels []string          // its levels, where known
	thinks bool              // whether it is known to think
	bare   bool              // it thinks with a switch alone, no level to name
	inID   string            // the level its id names for itself (LevelInID)
	// unasked is the level the model thinks at on a request that names
	// none, given whether the request turns thinking on without a level;
	// "" when it doesn't think then or that isn't known. nil never names one.
	unasked func(on bool) string
	// topOnly lowers a level above the range and does nothing else.
	topOnly bool
}

type levelEdit struct {
	v0, v1 int
	val    string
}

// within is body at a level the range lets it ask.
func (f levelFit) within(body []byte) []byte {
	if f.held.Open() {
		return body
	}
	spots := levelSpots(f.proto, body)
	var edits []levelEdit
	set := func(s levelSpot, v string) { edits = append(edits, levelEdit{s.v0, s.v1, v}) }
	named, off, on := "", false, false // the level it goes at; whether it turns thinking off, or on
	raise := ""                        // the level a budget too small is asked at instead
	for _, s := range spots {
		switch s.kind {
		case levelSwitch:
			off, on = off || s.off, on || !s.off
		case levelNamed:
			if s.word == "none" {
				off = true
			}
			if s.word == "none" || s.word == "" {
				continue
			}
			if named = s.word; !f.topOnly || f.held.Above(s.word) {
				named = f.held.Fit(s.word, f.levels)
			}
			if named != s.word {
				set(s, levelWordAs(body, s, named))
			}
		case levelBudget:
			if s.budget <= 0 {
				off = off || s.budget == 0
				continue
			}
			at := budgetLevel(s.budget)
			if named = at; !f.topOnly || f.held.Above(at) {
				named = f.held.Fit(at, f.levels)
			}
			switch n := levelBudgetOf(named); {
			case named == at:
			case n < s.budget:
				set(s, strconv.Itoa(f.budgetIn(n)))
			case n > s.budget:
				raise = named
				if f.proto != provider.Anthropic {
					set(s, strconv.Itoa(f.budgetIn(n)))
				}
			}
		}
	}
	switch {
	case named == "none":
		// the range holds no level the model has but off
		return f.off(levelsSpliced(body, edits), spots, edits)
	case off:
		to := cmp.Or(named, f.held.Fit("none", f.levels))
		if to == "none" || f.held.Min == "" || !f.thinks || f.topOnly {
			break
		}
		switch f.proto {
		case provider.Anthropic:
			body = levelsSpliced(body, edits)
			if forcesToolUse(body) {
				return body // Anthropic takes no thinking with a forced call
			}
			return withFixedEffort(f.proto, body, to)
		case provider.Gemini:
			return withGeminiEffortFor(levelsSpliced(body, edits), f.model, to, f.levels)
		}
		for _, s := range spots {
			switch {
			case s.kind == levelSwitch && s.off:
				set(s, switchOn(body, s, true))
			case s.kind == levelNamed && s.word == "none":
				named = to
				set(s, levelWordAs(body, s, to))
			case s.kind == levelBudget && s.budget == 0:
				named = to
				set(s, strconv.Itoa(f.budgetIn(levelBudgetOf(to))))
			}
		}
		body = levelsSpliced(body, edits)
		if named == "" && !f.bare {
			body = withFixedEffort(f.proto, body, to)
		}
		return body
	case raise != "" && f.proto == provider.Anthropic:
		// within its max_tokens, and in a Claude's own words
		return withFixedEffort(f.proto, levelsSpliced(body, edits), raise)
	case named == "" && f.inID != "":
		if !f.held.Holds(f.inID) {
			return f.name(body, spots, f.held.Fit(f.inID, f.levels))
		}
	case named == "" && f.held.Max != "" && f.unasked != nil:
		if d := f.unasked(on); d != "" && f.held.Above(d) {
			return f.name(body, spots, f.held.Fit(d, f.levels))
		}
	}
	return levelsSpliced(body, edits)
}

// name asks a request that names no level for one.
func (f levelFit) name(body []byte, spots []levelSpot, to string) []byte {
	switch {
	case to == "none":
		return f.off(body, spots, nil)
	case f.proto == provider.Anthropic && claudeTakesEffort(f.model):
		// the effort alone, which such a Claude reads whether or not the
		// request says it is to think
		oc := map[string]any{}
		if raw := topGet(body, "output_config"); raw.IsObject() {
			_ = decodeJSON([]byte(raw.Raw), &oc)
		}
		oc["effort"] = effortOf(to)
		return withFields(body, map[string]any{"output_config": oc})
	case f.proto == provider.Gemini:
		return withGeminiEffortFor(body, f.model, to, f.levels)
	}
	// a budget left to the model is given one, not a level beside it
	var edits []levelEdit
	for _, s := range spots {
		if s.kind == levelBudget && s.budget < 0 {
			edits = append(edits, levelEdit{s.v0, s.v1, strconv.Itoa(f.budgetIn(levelBudgetOf(to)))})
		}
	}
	if len(edits) > 0 {
		return levelsSpliced(body, edits)
	}
	return withFixedEffort(f.proto, body, to)
}

// off is body, whose levels are written as edits has them, with thinking
// turned off: the one level its model has inside the range.
func (f levelFit) off(body []byte, spots []levelSpot, edits []levelEdit) []byte {
	switch f.proto {
	case provider.Anthropic:
		return withFixedEffort(f.proto, body, "none")
	case provider.Gemini:
		return withGeminiEffortFor(body, f.model, "none", f.levels)
	}
	if !slices.ContainsFunc(spots, func(s levelSpot) bool { return s.kind == levelSwitch && !s.off }) {
		if len(edits) > 0 {
			return body
		}
		return withFixedEffort(f.proto, body, "none")
	}
	var flips []levelEdit
	for _, s := range levelSpots(f.proto, body) { // where edits left them
		if s.kind == levelSwitch && !s.off {
			flips = append(flips, levelEdit{s.v0, s.v1, switchOn(body, s, false)})
		}
	}
	return levelsSpliced(body, flips)
}

// budgetIn is a budget of n as the model takes one: a Gemini 2.5's is in
// its range.
func (f levelFit) budgetIn(n int) int {
	m := strings.ToLower(f.model)
	if off, least, most, ok := vertexBudgets(m[strings.LastIndexByte(m, '/')+1:]); ok {
		if n <= 0 {
			return off
		}
		return min(max(n, least), most)
	}
	return n
}

// levelWordAs is level as the place s names one writes it: in Gemini's
// capitals where the client's was, and no lower than low where Claude's
// output_config names it, which knows neither minimal nor off.
func levelWordAs(body []byte, s levelSpot, level string) string {
	if s.in == "outputconfig" && offEffort(level) {
		level = "low"
	}
	was, _ := stringBytes(body[s.v0:s.v1])
	w := strings.TrimSpace(string(was))
	if len(w) > len("thinking_level_") && strings.EqualFold(w[:len("thinking_level_")], "thinking_level_") {
		level = w[:len("thinking_level_")] + level
	}
	if w != "" && w == strings.ToUpper(w) && w != strings.ToLower(w) {
		level = strings.ToUpper(level)
	}
	return strconv.Quote(level)
}

// switchOn is a switch's value turned on or off, in its own words.
func switchOn(body []byte, s levelSpot, on bool) string {
	switch quoted := body[s.v0] == '"'; {
	case quoted && on:
		return `"enabled"`
	case quoted:
		return `"disabled"`
	}
	return strconv.FormatBool(on)
}

// forcesToolUse is whether a Messages request makes the model call a tool.
func forcesToolUse(body []byte) bool {
	switch topGet(body, "tool_choice").Get("type").String() {
	case "any", "tool":
		return true
	}
	return false
}

// levelsSpliced is body with each edit's value in place of its own.
func levelsSpliced(body []byte, edits []levelEdit) []byte {
	if len(edits) == 0 {
		return body
	}
	slices.SortFunc(edits, func(a, b levelEdit) int { return a.v0 - b.v0 })
	var out bytes.Buffer
	out.Grow(len(body) + 16*len(edits))
	at := 0
	for _, e := range edits {
		if e.v0 < at {
			continue // written once
		}
		out.Write(body[at:e.v0])
		out.WriteString(e.val)
		at = e.v1
	}
	out.Write(body[at:])
	return out.Bytes()
}

// levelsLeft are the levels p's model may be asked at: those its vendor
// said it takes when it turned one away (noteEffortsTaken), else its own,
// less those it turned away by themselves (turnedAway).
func (s *Server) levelsLeft(p provider.Provider, model string, proto provider.Protocol) []string {
	s.mu.Lock()
	levels := s.effortsTaken[effortsTakenKey(p.ID, model)]
	s.mu.Unlock()
	if len(levels) == 0 {
		levels = p.Efforts(model)
	}
	return slices.DeleteFunc(slices.Clone(levels), func(l string) bool { return s.turnedAway(p, model, l, proto) })
}

// keyLevels are the levels the request in ctx may ask for: its key's. A
// call magpie makes for it on a model of its own settings (magpieChose: a
// title, a search, an image read) is held to the highest alone: the lowest is
// about the work the key's user asked for, and would only slow and price
// those.
func keyLevels(ctx context.Context) catalog.EffortRange {
	held := access.Caller(ctx).Efforts
	if chose, _ := ctx.Value(magpieChoseKey{}).(bool); chose {
		held.Min = ""
	}
	return held
}

// withinKeyLevels is body, a request to p's model in proto's words, at a
// level the key it came with may use, and at the highest of them when it
// names no level and the model would think above it (unaskedLevel).
func (s *Server) withinKeyLevels(ctx context.Context, proto provider.Protocol, body []byte, p provider.Provider, model string) []byte {
	held := keyLevels(ctx)
	if held.Open() || provider.Reasonless(p.ID, model) {
		return body
	}
	base, inID := p.LevelInID(model)
	levels := s.levelsLeft(p, cmp.Or(base, model), proto)
	name := provider.UpstreamName(p, model)
	to := p // p's copy for unasked to keep: a key held to no level makes none
	f := levelFit{
		held: held, proto: proto, model: name, levels: levels,
		thinks: len(levels) > 0 || p.Thinks(model),
		bare:   len(levels) == 0 && p.Levelless(model),
		inID:   inID,
		unasked: func(on bool) string {
			if _, _, claude := claudeVersionOf(name); proto == provider.Anthropic && !claude && !on {
				// a Messages request that asks for no thinking goes to
				// another vendor's model with it off
				// (thinkingOffUnlessAsked), or translated, where the level
				// is named (keyLevelUnasked)
				return ""
			}
			return unaskedLevel(to, model, on, levels)
		},
	}
	if whole, _ := ctx.Value(unaryCompactKey{}).(bool); whole && !compactsByTrigger(p) {
		f.unasked = nil // /responses/compact, which may take no level at all
	}
	return f.within(body)
}

// namedWithinKeyLevels is body with the levels it names within the key's,
// and none named for it: a request of an API that may know none.
func (s *Server) namedWithinKeyLevels(ctx context.Context, body []byte, p provider.Provider, model string) []byte {
	held := keyLevels(ctx)
	if held.Open() {
		return body
	}
	return levelFit{
		held: held, proto: provider.Chat, model: provider.UpstreamName(p, model),
		levels: s.levelsLeft(p, model, provider.Chat), thinks: true, bare: true,
	}.within(body)
}

// codexWithinKeyLevels is body, a request of Codex's on its way to OpenAI on
// the account on, or on Codex's own sign-in, held as withinKeyLevels has it.
func (s *Server) codexWithinKeyLevels(ctx context.Context, on *provider.Provider, body []byte) []byte {
	p := provider.Provider{ID: "codex"}
	if on != nil {
		p = *on
	} else if own, err := provider.Find("codex"); err == nil {
		p = *own
	}
	return s.withinKeyLevels(ctx, provider.Responses, body, p, modelOf(body))
}

// toppedForKey is body, as it goes to p's model in to's words, with no
// level above the highest its key may use: one an earlier step raised, or
// the provider's own extra body names, among them. It names none.
func (s *Server) toppedForKey(ctx context.Context, p provider.Provider, to provider.Protocol, body []byte) []byte {
	held := keyLevels(ctx)
	if held.Max == "" {
		return body
	}
	model := cmp.Or(p.ModelIn(ctx), modelOf(body))
	return levelFit{held: held, proto: to, model: provider.UpstreamName(p, model), levels: s.levelsLeft(p, model, to), topOnly: true}.within(body)
}

// keyLevelUnasked is req naming the highest level its key may use, where it
// names none and p's model would think above it: the request translated
// from an API that said nothing of thinking, and magpie's own beside one.
// One that turns thinking off, sent where nothing says so and the model
// thinks as with no level named, is asked at the least the key's range has.
func (s *Server) keyLevelUnasked(ctx context.Context, req *Request, p provider.Provider, model string, to provider.Protocol) *Request {
	held := keyLevels(ctx)
	if held.Max == "" || req.Effort != "" || provider.Reasonless(p.ID, model) {
		return req
	}
	if req.ThinkOff && (to == provider.Anthropic || req.GeminiCompat) {
		return req // said as it is, or as the least the model has
	}
	if to == provider.Anthropic && !req.Thinking {
		if _, _, claude := claudeVersionOf(provider.UpstreamName(p, model)); !claude {
			return req
		}
	}
	levels := s.levelsLeft(p, model, to)
	d := unaskedLevel(p, model, req.Thinking && !req.ThinkOff, levels)
	if d == "" || !held.Above(d) {
		return req
	}
	r := *req
	if r.Effort = held.Fit(d, levels); r.Effort == "none" {
		r.ThinkOff = true
	} else if of := held.Of(levels); req.ThinkOff && len(of) > 0 {
		r.Effort = catalog.NearestEffort("minimal", of)
	}
	return &r
}

// sentIDFor is the id a request for model at effort goes to p under
// (Provider.SentIDAt), for the key it came with: a relay's id with a level
// written into it (gemini-4-argon-high) at a level the key may use, where
// the relay lists the model at one.
func sentIDFor(ctx context.Context, p provider.Provider, model, effort string) string {
	id := p.SentIDAt(model, effort)
	if held := keyLevels(ctx); !held.Open() {
		return p.LevelMember(id, held.Fit)
	}
	return id
}

// unaskedLevel is the level p's model thinks at on a request that names
// none, where that is known; on is whether the request turns thinking on
// all the same. Its list's word first (Kimi Code's), then the vendors' docs:
//   - Claude 5 and later think unasked, at medium for Opus and Haiku 5.5
//     and Sonnet 5.6 on, at high for the others; 4.6 to 4.9 at high, once
//     told to think adaptively (platform.claude.com, effort);
//   - OpenAI's reasoning models at medium, a pro at high, but for gpt-5.1
//     to 5.4, which don't think unasked;
//   - Gemini 2.5 and later at high or as they see fit
//     (geminiThinksByDefault), and DeepSeek on Tencent's at high;
//   - a model that always thinks, or is told to without a level, at its
//     strongest: nothing says less.
//
// "" for any other, which is asked as it came.
func unaskedLevel(p provider.Provider, model string, on bool, levels []string) string {
	if len(levels) == 0 && p.Levelless(model) {
		return "" // a switch alone: no level to name
	}
	if l := p.FamilyDefaultLevel(model); l != "" {
		return l
	}
	always := false
	cat := provider.Served()
	for i := range cat {
		if e := &cat[i]; e.Group == "" && e.Provider.ID == p.ID && (e.Model == model || e.ID == model) {
			if e.DefaultEffort != "" {
				return e.DefaultEffort
			}
			always = e.AlwaysThinks
			break
		}
	}
	name := strings.ToLower(provider.UpstreamName(p, model))
	name = name[strings.LastIndexByte(name, '/')+1:]
	if major, minor, ok := claudeVersionOf(name); ok {
		switch {
		case major > 5, major == 5 && minor >= 6, major == 5 && minor == 5 && !strings.Contains(name, "sonnet"):
			if strings.Contains(name, "opus") || strings.Contains(name, "sonnet") || strings.Contains(name, "haiku") {
				return "medium"
			}
			return "high"
		case major == 5, on && adaptiveOnly(name):
			return "high"
		}
		return ""
	}
	switch {
	case strings.Contains(name, "gemini") && geminiThinksByDefault(name), thinksByDefault(p, model):
		return "high"
	case openAIReasoningModel(name):
		m := gptVersion.FindStringSubmatch(name)
		switch {
		case strings.Contains(name, "-pro"):
			return "high"
		case m != nil && m[1] == "5" && m[2] >= "1" && m[2] <= "4" && len(m[2]) == 1 && !strings.Contains(name, "codex"):
			if !on {
				return ""
			}
		}
		return "medium"
	}
	if !on && !always {
		return ""
	}
	top := ""
	for _, l := range catalog.EffortRank {
		if slices.Contains(levels, l) {
			top = l
		}
	}
	return top
}

var gptVersion = lazyre.New(`^gpt-(\d+)(?:\.(\d+))?`)
