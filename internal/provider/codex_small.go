package provider

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// CodexSmallModel is the model that stands in for the small one Codex asks
// for in its memory and prompt-suggestion calls where no provider of the
// conversation's serves it, "" for none. A provider renamed since it was
// set is named by its new id (RenamedRef).
func CodexSmallModel() string {
	id := strings.TrimSpace(heldSettings().CodexSmallModel)
	if id == "" {
		return ""
	}
	return RenamedRef(id)
}

// SetCodexSmallModel sets it to id, a model or routing group of magpie's
// (provider/model, group/<id>); "" sets none.
func SetCodexSmallModel(id string) error {
	id = strings.TrimSpace(id)
	if pid, model, ok := strings.Cut(id, "/"); id != "" && (!ok || pid == "" || model == "") {
		return fmt.Errorf("%q can't stand in for Codex's small model: pick one of magpie's models (provider/model)", id)
	}
	s := settings.Load()
	if s.CodexSmallModel == id {
		return nil
	}
	s.CodexSmallModel = id
	if err := settings.Save(s); err != nil {
		return err
	}
	Changed()
	return nil
}
