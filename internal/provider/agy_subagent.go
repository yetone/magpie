package provider

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// Antigravity CLI's subagents (invoke_subagent's flash, pro and flash_lite)
// and its swarm's workers name only agy's own models, never a custom one: swarm turns a
// custom model's name away ("unknown model … name one of" agy's list, agy
// 1.5.19), and the tiers are agy's. On magpie's launch (GEMINI_API_KEY,
// GOOGLE_GEMINI_BASE_URL) they reach magpie's gateway by their Gemini
// names (gemini-3.8-flash, gemini-4-argon, gemini-4-hydrogen …), which
// only a provider serving that name took, else 404 (songlairui on X).
// settings.AgySubagentModel is the model magpie puts them on instead, read
// on each request (gateway agySubagentPick), so agy needn't restart.

// AgySubagentModel is the model agy's requests for its own models are put
// on, "" for the one they ask. A provider renamed since it was set is
// named by its new id (RenamedRef), as Desktop's subagent model is.
func AgySubagentModel() string {
	id := strings.TrimSpace(heldSettings().AgySubagentModel)
	if id == "" {
		return ""
	}
	return RenamedRef(id)
}

// SetAgySubagentModel puts agy's subagents and swarm workers on id, a
// model or routing group of magpie's (provider/model, group/<id>); ""
// leaves them on the model they ask for. One magpie doesn't serve now is
// kept, as Desktop's is (SetDesktopSubagentModel); a bare name is refused.
func SetAgySubagentModel(id string) error {
	id = strings.TrimSpace(id)
	if pid, model, ok := strings.Cut(id, "/"); id != "" && (!ok || pid == "" || model == "") {
		return fmt.Errorf("Antigravity CLI's subagents can't be put on %q: pick one of magpie's models (provider/model)", id)
	}
	s := settings.Load()
	if s.AgySubagentModel == id {
		return nil
	}
	s.AgySubagentModel = id
	if err := settings.Save(s); err != nil {
		return err
	}
	Changed()
	return nil
}
