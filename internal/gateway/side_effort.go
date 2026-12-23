package gateway

import (
	"context"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The reasoning level picked in Settings for a model magpie asks on its
// own, beside the model in use: Image recognition's and the searcher's
// (MOMO on Discord, "外置模型能不能提供思考深度选项"). Only those calls
// are asked so; every other request goes as it did.

// ModelEfforts are the reasoning levels model ("<provider>/<model>") has,
// weakest first, for Settings to offer beside it; none for one whose
// levels aren't known, or a routing group.
func ModelEfforts(model string) []string {
	p, m, ok := provider.Resolve(model)
	if !ok {
		return nil
	}
	return ByStrength(p.Efforts(m))
}

// sideEffort is want fitted to model's own levels: "" when none is
// wanted, or the model's levels aren't known, so nothing is sent that it
// might refuse.
func sideEffort(model, want string) string {
	levels := ModelEfforts(model)
	if want == "" || len(levels) == 0 {
		return ""
	}
	return fitEffort(want, levels)
}

// VisionEffortNow is the level the Image recognition model in use is
// asked at when one is picked in Settings ("" when none is): the picked
// one fitted to the model's levels, for the row to show.
func VisionEffortNow() string {
	m, ok := seer()
	if !ok {
		return ""
	}
	return sideEffort(m, provider.HeldSettings().VisionEffort)
}

// VisionEfforts are the levels of the model that describes images now.
func VisionEfforts() []string {
	if m, ok := seer(); ok {
		return ModelEfforts(m)
	}
	return nil
}

// searchEffort is the level the searcher's model, provider p's model, is
// asked to search at: the one picked in Settings fitted to its levels,
// or "" to send none.
func searchEffort(p provider.Provider, model string) string {
	if model == "" || model == codexSearchModel {
		return ""
	}
	return sideEffort(p.ID+"/"+model, settings.Shared().SearcherEffort)
}

// SearchEffortNow is the level the searcher in use is asked at, when one
// is picked in Settings.
func SearchEffortNow() string {
	if p, m, ok := searcher(); ok {
		return searchEffort(p, m)
	}
	return ""
}

// SearchEfforts are the levels of the model that searches now: none for
// a Kimi Code plan's search service, which has no model.
func SearchEfforts() []string {
	if p, m, ok := searcher(); ok && m != "" && m != codexSearchModel {
		return ModelEfforts(p.ID + "/" + m)
	}
	return nil
}

// replyRoom is the reply limit a side call asked to think at effort is
// sent with: its usual limit with room for the thinking above it, so a
// level picked higher doesn't spend the reply on thinking and leave no
// answer. The model's own limit still caps it (withMaxOutput).
func replyRoom(usual int, effort string) int {
	switch effort {
	case "", "none":
		return usual
	case "minimal":
		return usual + 1024
	}
	return usual + budgetOf(effortOf(effort))
}

// SideEffort is the level a call magpie makes on its own with model is
// asked at when want is picked for it: want fitted to the model's own
// levels, "" when none is picked or its levels aren't known.
func SideEffort(model, want string) string { return sideEffort(model, want) }

// WithSideEffort is an Anthropic Messages request magpie makes on its own
// with model (an artifact page's sample) asked to reason at want, fitted
// to the model's levels, with room above the reply's usual limit to think
// in whatever API the model is reached on: the page's call has no second
// try behind it, so the room stays where it was.
func WithSideEffort(body []byte, model, want string) []byte {
	return withSideEffort(provider.Anthropic, body, model, sideEffort(model, want), true)
}

// WithSideEffortIn is a request magpie makes on its own with model, in
// proto's API (Chat, Responses or Anthropic: AskProtocol), asked to reason
// at want, fitted to the model's levels as SideEffort fits it, as a
// group's member fixed at a level is asked (withFixedEffort): none turns
// thinking off, any other level asks for it. Room above the reply's usual
// limit to think in (replyRoom) is added only where the thinking budget
// reaches the model (budgetKept): on Chat and Responses only the level
// does, and a model that doesn't bound its thinking by it spent the room
// thinking and still left no answer (glm-5.4, #8874). Nothing picked, or a
// model whose levels aren't known: the body as it was.
func WithSideEffortIn(proto provider.Protocol, body []byte, model, want string) []byte {
	return withSideEffort(proto, body, model, sideEffort(model, want), budgetKept(proto))
}

// budgetKept is whether a thinking budget asked in proto's API reaches the
// model: Anthropic's budget_tokens, which AskProtocol asks in only where
// the provider takes Messages itself or is Gemini's (thinkingConfig), and
// Gemini's own. Chat and Responses carry a level alone.
func budgetKept(proto provider.Protocol) bool {
	return proto == provider.Anthropic || proto == provider.Gemini
}

// WithSideOff is a request magpie makes on its own with model, in proto's
// API, with thinking turned off as that API turns it off: Anthropic's
// thinking disabled; on Chat and Responses the model's own off level (none,
// or minimal where that is its least), and no reasoning field for a model
// without one or whose levels aren't known, which is what the gateway
// sends such a model for thinking disabled (forwardTranslated). A routing
// group, and a model the user said takes no reasoning ask, go as asked.
// Before, the default asked the least level a model has, so one without
// none was asked to think (glm-5.4 at low, #8874).
func WithSideOff(proto provider.Protocol, body []byte, model string) []byte {
	p, m, ok := provider.Resolve(model)
	if !ok || provider.Reasonless(p.ID, m) {
		return body
	}
	if proto == provider.Anthropic || proto == provider.Gemini {
		return withFixedEffort(proto, body, "none")
	}
	if levels := p.Efforts(m); len(levels) > 0 {
		if e := fitEffort("none", levels); offEffort(e) {
			return withFixedEffort(proto, body, e)
		}
	}
	return body
}

// WithSideLeast is a request magpie makes on its own with model, in
// proto's API, at the least reasoning it has with thinking on (onEffort),
// with room above the reply's usual limit for that thinking in every API:
// for a model that thinks with thinking turned off the room is all that
// leaves an answer (deepseek-v4.1-flash, #6731). A model whose levels
// aren't known is sent no level, with the room of the lowest.
func WithSideLeast(proto provider.Protocol, body []byte, model string) []byte {
	level, send := "low", ""
	if p, m, ok := provider.Resolve(model); ok && !provider.Reasonless(p.ID, m) && len(p.Efforts(m)) > 0 {
		level = onEffort(p, m)
		send = level
	}
	body = withReplyRoom(proto, body, level)
	return withFixedEffort(proto, body, send)
}

// withSideEffort is body asked to reason at e, a level of the model's own
// ("" sends nothing), with room for the thinking above its reply limit
// when room.
func withSideEffort(proto provider.Protocol, body []byte, model, e string, room bool) []byte {
	if e == "" {
		return body
	}
	if room {
		body = withReplyRoom(proto, body, e)
	}
	return withFixedEffort(proto, body, e)
}

// withReplyRoom is body with its reply limit (max_tokens, Responses'
// max_output_tokens) raised by replyRoom for thinking at e.
func withReplyRoom(proto provider.Protocol, body []byte, e string) []byte {
	var v struct {
		MaxTokens int `json:"max_tokens"`
		MaxOutput int `json:"max_output_tokens"`
	}
	if decodeJSON(body, &v) != nil {
		return body
	}
	field, n := "max_tokens", v.MaxTokens
	if proto == provider.Responses {
		field, n = "max_output_tokens", v.MaxOutput
	}
	if n > 0 {
		body = withFields(body, map[string]any{field: replyRoom(n, e)})
	}
	return body
}

// sideOffThought is how unfit remembers a model that thought, on a call
// magpie made on its own with thinking turned off (WithSideOff), until its
// reply was cut with nothing said.
func sideOffThought(model string) string { return "side off\x00" + model }

// SideOffTaken reports whether a call magpie makes on its own may ask
// model, in proto's API, with thinking turned off: not when it thought
// anyway before (SideOffFailed), or its provider turned reasoning off away
// on a request (turnedAway, offRefused).
func (s *Server) SideOffTaken(proto provider.Protocol, model string) bool {
	p, m, ok := provider.Resolve(model)
	if !ok {
		return true
	}
	return s.fits(p.ID, sideOffThought(m), proto) && !s.turnedAway(p, m, "none", proto)
}

// SideOffFailed remembers, for this process, that model in proto's API
// can't be asked with thinking off: it refused it, or thought anyway until
// its reply was cut. As the classifier's refused effort is remembered
// (askLeast): one call finds out, and no list per vendor says it.
func (s *Server) SideOffFailed(proto provider.Protocol, model string) {
	if p, m, ok := provider.Resolve(model); ok {
		s.markUnfit(p.ID, sideOffThought(m), proto)
	}
}

// SideOffRefused reports whether a failed side call's reply (status,
// body), asked with thinking off, is its provider turning that away: the
// words the gateway reads as a model that must think (refusesThinkingOff,
// needsReasoning), or the off level itself refused (ownEffortRefused).
func SideOffRefused(status int, body []byte) bool {
	if !badRequest(status) {
		return false
	}
	if refusesThinkingOff(body) || needsReasoning("none", body) {
		return true
	}
	for _, sent := range []string{"none", "minimal"} {
		if refused, _ := ownEffortRefused(status, body, sent); refused {
			return true
		}
	}
	return false
}

// SideRoom is n, the reply limit a side call's work needs, held to the
// most model is known to give (outputLimit).
func SideRoom(model string, n int) int {
	if p, m, ok := provider.Resolve(model); ok {
		if most := outputLimit(p, m); most > 0 {
			return min(n, most)
		}
	}
	return n
}

// WithSideRoom is a side call's body with the reply limit it names raised
// to n, and whether it was less: for a call whose thinking grows with what
// it is shown, at whatever level it is asked (the nightly tidy, #10705).
func WithSideRoom(proto provider.Protocol, body []byte, n int) ([]byte, bool) {
	return withMoreOutput(proto, body, n)
}

// SideRoomRefused reports whether a failed side call's reply (status,
// body), asked with more room (WithSideRoom), is its provider turning
// that limit away without naming the one it takes, which the gateway asks
// again within on its own (refitOverOutput).
func SideRoomRefused(status int, body []byte) bool {
	return status >= 400 && !CutVoid(body) && moreRefused.Match(wordsOf(body))
}

// sideRoomSpent is how unfit remembers a model that spent a side call's
// room (WithSideRoom) at the level picked for it, and answered with
// thinking off.
func sideRoomSpent(model string) string { return "side room\x00" + model }

// SideRoomTaken reports whether a side call at a picked level may give
// model, in proto's API, room to think in: not when it spent it all
// before and answered without thinking (SideRoomSpent).
func (s *Server) SideRoomTaken(proto provider.Protocol, model string) bool {
	p, m, ok := provider.Resolve(model)
	return !ok || s.fits(p.ID, sideRoomSpent(m), proto)
}

// SideRoomSpent remembers, for this process, that model in proto's API
// spends the room it is given at the level picked and has an answer only
// with thinking off: glm-5.4 fills any limit at any level (#8874).
func (s *Server) SideRoomSpent(proto provider.Protocol, model string) {
	if p, m, ok := provider.Resolve(model); ok {
		s.markUnfit(p.ID, sideRoomSpent(m), proto)
	}
}

// SideDeadline bounds a call magpie makes on its own through the gateway:
// the vendor has d from each time the request goes out to it, and the
// whole of it, with waits for a slot or a rest, three times that
// (sideDeadline). what names the call in the usage log.
func SideDeadline(ctx context.Context, what string, d time.Duration) (context.Context, context.CancelFunc) {
	return sideDeadline(ctx, what, d, 3*d)
}

// SideTimedOut reports whether ctx was ended by SideDeadline's limit.
func SideTimedOut(ctx context.Context) bool {
	_, ok := sideTimeout(ctx)
	return ok
}
