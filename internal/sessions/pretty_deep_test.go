package sessions

import (
	"strings"
	"testing"
)

// A short call's arguments may be deep, and a line of a session holds many:
// 4,000 bytes of them were laid out in 4.6 MB.
func TestDeepArgumentsStayShort(t *testing.T) {
	raw := strings.Repeat("[", 1_200) + strings.Repeat("1,", 700) + "1" + strings.Repeat("]", 1_200)
	if got := pretty([]byte(raw)); got != raw {
		t.Errorf("%d bytes laid out in %d", len(raw), len(got))
	}
	if got := pretty([]byte(`{"path":"a.txt","lines":[1]}`)); got != "{\n  \"path\": \"a.txt\",\n  \"lines\": [\n    1\n  ]\n}" {
		t.Errorf("plain arguments read %q", got)
	}
}
