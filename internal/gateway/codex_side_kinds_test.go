package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// TestCodexSideKindsNamed: every side turn of the Codex app the gateway
// tells apart is named on the Usage page, and the kinds one setting
// treats alike are one purpose there (CyberCaius on Discord: Codex's
// commit_message read "Unrecognized request purpose" in the Purpose filter)
func TestCodexSideKindsNamed(t *testing.T) {
	named := usage.PurposeKinds()
	for _, group := range [][]string{codexTitleKinds, codexCommitKinds, codexDescriptionKinds, codexSummaryKinds, codexPredictionKinds} {
		for _, kind := range group {
			p, ok := named[kind]
			if !ok || p.Name == "" {
				t.Errorf("%s has no name on the Usage page", kind)
				continue
			}
			if want := usage.PurposeOf(group[0]); p.Purpose != want {
				t.Errorf("%s is purpose %s, apart from %s's %s", kind, p.Purpose, group[0], want)
			}
		}
	}
	for _, kind := range []string{"commit_message", "pull_request_message", "commit_pull_request_message"} {
		if !isCommitKind(kind) {
			t.Errorf("%s is not a commit kind", kind)
		}
	}
	if !isSummaryKind("thread_summary") {
		t.Error("thread_summary is not a summary kind")
	}
}
