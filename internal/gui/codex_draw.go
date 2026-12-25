package gui

import (
	"errors"
	"net/http"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
)

// codexNoDraw is how Codex stands with Magpie Image while its sign-in is a
// Free ChatGPT account, "" otherwise. Codex decides whether it has its image
// tool from the plan in its own sign-in, whatever provider the session is
// on, so on a Free account a session has none and says it can't draw
// (xiaoxiaofeihh on X). A plan that can't be read isn't Free, and with an
// unreadable library nothing is said.
func codexNoDraw() string {
	if provider.CodexSignInPlan() != "free" {
		return ""
	}
	at, err := library.SelfDrawing("codex")
	if err != nil {
		return ""
	}
	return at
}

// giveCodexDrawing turns Magpie Image on for Codex, from Codex's sheet:
// only ever on the user's click, since each picture costs money.
func giveCodexDrawing(rw http.ResponseWriter, _ *http.Request) {
	res, err := library.GiveSelfDrawing("codex")
	if err != nil {
		fail(rw, err)
		return
	}
	for _, p := range res.Problems {
		if p.Agent == "codex" {
			fail(rw, errors.New(p.Error))
			return
		}
	}
	writeJSON(rw, settingsState())
}
