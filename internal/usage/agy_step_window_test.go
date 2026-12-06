package usage

import (
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

// Usage → Requests reads what was said in an agy gateway request from the
// step its transcripts pair it with (sessions.FindAgyStep), in the same
// time after the step began that the matcher pairs them in here.
func TestAgyStepWindowIsTheMatchers(t *testing.T) {
	if sessions.AgyStepLongest != agyStepLongest {
		t.Fatalf("sessions.AgyStepLongest %v, the matcher's %v", sessions.AgyStepLongest, agyStepLongest)
	}
}
