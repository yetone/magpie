package gateway

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Google's native Decisions API names no model in its answer. Magpie still
// owes a System One client the routed model, and records the same name as
// the served model in usage (#9499).
func TestGoogleSystemOneNamesTheModel(t *testing.T) {
	fresh(t)
	up := &googleDecisionsUp{reply: googleChoiceReply}
	s := googleKey(t, up)
	code, out := sendTo(s, "/v1/systemone", `{"model":"google/`+provider.GoogleDecision+`","state":{"message":"hi"},"questions":{"ticket_route":{"type":"choice","instructions":"Pick one","criteria":{"billing":"b","technical_support":"t"}}}}`)
	if code != 200 {
		t.Fatalf("System One: %d %s", code, out)
	}
	var answer struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Model != provider.GoogleDecision {
		t.Fatalf("model %q, want %q: %s", answer.Model, provider.GoogleDecision, out)
	}
	recs := usage.Load(time.Time{})
	if len(recs) != 1 || recs[0].Served != provider.GoogleDecision {
		t.Fatalf("usage served %+v", recs)
	}
}
