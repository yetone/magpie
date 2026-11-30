package gateway

import (
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// plugins#1749: a turn with texts the local model hadn't read in time is
// counted for its agent as masked by the rules alone, which the Masking
// page says beside its checked turns; one the model read in full, or
// one sent as written, isn't.
func TestTurnMaskedByTheRulesAloneIsCounted(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/responses", nil)
	r.Header.Set("User-Agent", "pi/0.70.2")
	before := checkedOf("pi")
	noteChecked(r, false, maskHits{unread: 3})
	noteChecked(r, false, maskHits{})
	noteChecked(r, true, maskHits{unread: 2})
	c := checkedOf("pi")
	if c.Looked-before.Looked != 2 || c.Rules-before.Rules != 1 {
		t.Fatalf("before %+v, after %+v", before, c)
	}
}
