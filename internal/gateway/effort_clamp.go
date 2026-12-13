package gateway

// A model's levels in magpie may be more than its vendor takes: a relay's
// deepseek-v4.1-flash is given models.dev's low, high and max, and the
// relay turns xhigh and max away, listing the ones it takes ("不支持的
// reasoning.effort: 'xhigh' (可选: high, low, medium, minimal)",
// @EmotionAurora on X). Such a refusal is the request's level, not the
// provider: it is asked again once at the nearest level listed, and the
// model goes at those levels from then on. Only a provider with no
// accounts: an account's refusal may be its plan's, which effort_accounts
// tells apart (#520).

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// effortsTakenKey keys the levels a provider's model was said to take.
func effortsTakenKey(providerID, model string) string { return providerID + "\x00" + model }

// noteEffortsTaken remembers the levels p's vendor said model takes.
func (s *Server) noteEffortsTaken(p provider.Provider, model string, takes []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.effortsTaken == nil {
		s.effortsTaken = map[string][]string{}
	}
	s.effortsTaken[effortsTakenKey(p.ID, model)] = slices.Clone(takes)
}

// fitTaken is e fitted to the levels p's vendor said model takes, when it
// said (noteEffortsTaken); e as it is otherwise, and reasoning off,
// which has its own retries, as it is.
func (s *Server) fitTaken(p provider.Provider, model, e string) string {
	if e == "" || offEffort(e) {
		return e
	}
	s.mu.Lock()
	takes := s.effortsTaken[effortsTakenKey(p.ID, model)]
	s.mu.Unlock()
	if len(takes) == 0 || slices.Contains(takes, e) {
		return e
	}
	return fitEffort(e, takes)
}

// effortClamp reads a 400 as the vendor turning reasoning level sent away
// on model and listing the levels it takes: those are remembered, and the
// level to ask at again is returned. Not for an account (effortRefused in
// the serve loop), reasoning off (its own retries), or a refusal that
// lists no level other than the one sent.
func (s *Server) effortClamp(p provider.Provider, model, sent string, status int, body []byte) (string, bool) {
	if p.Account != nil || sent == "" || offEffort(sent) || status != 400 {
		return "", false
	}
	takes, ok := effortRefused(body, sent)
	if !ok || len(takes) == 0 {
		return "", false
	}
	s.noteEffortsTaken(p, model, takes)
	// "disabled" turned away is Codex's persistent (responsesEffort), which
	// such a vendor is asked at the strongest it lists, and from then on
	// (fitTaken): no level it names is ever persistent
	want := sent
	if strings.EqualFold(sent, "disabled") {
		want = "persistent"
	}
	e := fitEffort(want, takes)
	if e == sent || e == "" {
		return "", false
	}
	return e, true
}
