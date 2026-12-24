package gateway

import (
	"context"
	"slices"

	"github.com/yetone/magpie/internal/provider"
)

// notElsewhere is cands and pl without the candidates that work in a
// folder on the computer magpie runs on, when the agent asking isn't
// connected to magpie directly there (provider.StaysHere), and the ones
// left out, those held or past their cap no less: they don't serve an
// agent on another computer. An agent connected directly here gets both
// back as they were.
func notElsewhere(ctx context.Context, cands []candidate, pl planned) ([]candidate, planned, []candidate) {
	if !askerElsewhere(ctx) {
		return cands, pl, nil
	}
	// a provider's package.json is read once, however many accounts it has
	stays := map[string]bool{}
	here := func(c candidate) bool {
		yes, ok := stays[c.p.ID]
		if !ok {
			yes = provider.StaysHere(ctx, c.p)
			stays[c.p.ID] = yes
		}
		return yes
	}
	var out []candidate
	for _, cs := range [][]candidate{cands, pl.held, pl.capped} {
		for _, c := range cs {
			if here(c) {
				out = append(out, c)
			}
		}
	}
	if len(out) == 0 && !slices.ContainsFunc(pl.unlisted, here) {
		return cands, pl, nil
	}
	cands, pl = candsWithout(cands, pl, here)
	return cands, pl, out
}

// passedOver are the words of the call's record (Call.Fallback) for the
// candidates notElsewhere left out: each provider once, and why.
func passedOver(out []candidate) []string {
	var said []string
	seen := map[string]bool{}
	for _, c := range out {
		if !seen[c.p.ID] {
			seen[c.p.ID] = true
			said = append(said, c.p.ID+": "+provider.LocalFolderSkip(c.p))
		}
	}
	return said
}
