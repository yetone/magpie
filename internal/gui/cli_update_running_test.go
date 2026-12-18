package gui

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// A failed update of an agent's CLI answers with what ran and what it
// printed, for the row's Details (pota on Discord), wrapped however deep;
// and the updates running now are a route of their own, empty when none.
func TestFailSaysUpdateOutput(t *testing.T) {
	ue := &agent.UpdateError{Command: "pnpm add -g @openai/codex", Output: "ERR_PNPM_NO_GLOBAL_BIN_DIR  Unable to find the global bin directory"}
	rw := httptest.NewRecorder()
	fail(rw, fmt.Errorf("update: %w", ue))
	var out map[string]string
	if err := json.Unmarshal(rw.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["code"] != "update_failed" || out["command"] != ue.Command || out["output"] != ue.Output {
		t.Fatalf("fail answered %d %v", rw.Code, out)
	}

	h := Handler(nil, nil)
	rw = httptest.NewRecorder()
	h.ServeHTTP(rw, httptest.NewRequest("GET", "/api/agents/cli/running", nil))
	if rw.Code != 200 || rw.Body.String() != "{}\n" && rw.Body.String() != "{}" {
		t.Fatalf("running answered %d %q", rw.Code, rw.Body.String())
	}
}
