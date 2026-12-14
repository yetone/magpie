package gateway

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// A secret known only by its field's name in a tool call's structured
// arguments is masked in what goes upstream when nothing else in the
// request is (#10128): previously MaskJSON never reported the hit to
// o.Seen, leaving redactedHits with 0 hits and sending the original body
// unmasked.
func TestNamedSecretAloneIsMasked(t *testing.T) {
	fresh(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	const pw = "correct-horse-battery"
	for _, body := range []string{
		`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"login","input":{"password":"` + pw + `"}}]}]}`,
		`{"input":[{"type":"local_shell_call","call_id":"c1","action":{"type":"exec","password":"` + pw + `"}}]}`,
	} {
		_, out, done, hits, err := redactedHits(context.Background(), httptest.NewRecorder(), []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		done()
		if strings.Contains(string(out), pw) || hits.n != 1 {
			t.Errorf("%d hits, sent %s", hits.n, out)
		}
	}

	// Allow, Warn and Block apply to namedSecret as they do to shape rules.
	body := `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"login","input":{"password":"` + pw + `"}}]}]}`
	var warned []redact.Hit
	out, n := redact.MaskJSON([]byte(body), redact.Options{
		Secrets: true,
		Actions: map[string]string{"SECRET": redact.Warn},
		Seen:    func(h redact.Hit) { warned = append(warned, h) },
	})
	if n != 0 || !strings.Contains(string(out), pw) || len(warned) != 1 || warned[0].Action != redact.Warn {
		t.Errorf("warn: n=%d out=%s hits=%+v", n, out, warned)
	}
	var blocked []redact.Hit
	out, n = redact.MaskJSON([]byte(body), redact.Options{
		Secrets: true,
		Actions: map[string]string{"SECRET": redact.Block},
		Seen:    func(h redact.Hit) { blocked = append(blocked, h) },
	})
	if n != 1 || strings.Contains(string(out), pw) || len(blocked) != 1 || blocked[0].Action != redact.Block {
		t.Errorf("block: n=%d out=%s hits=%+v", n, out, blocked)
	}
	var allowed []redact.Hit
	out, n = redact.MaskJSON([]byte(body), redact.Options{
		Secrets: true,
		Allow:   []string{pw},
		Seen:    func(h redact.Hit) { allowed = append(allowed, h) },
	})
	if n != 0 || !strings.Contains(string(out), pw) || len(allowed) != 0 {
		t.Errorf("allow: n=%d out=%s hits=%+v", n, out, allowed)
	}
}
