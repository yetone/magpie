package access

import (
	"strings"
	"testing"
	"time"
)

// gakiclin1 on X: a gateway key gets a limit on its conversations at
// once. sessions-key sets it, Authenticate tells it, 0 takes it off, a
// value outside 0..MaxKeySessions is refused and the key is left as it
// was, and a key issued under it is told its issuer's too.
func TestKeySessions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	id, secret := addKey(t, "Team")
	if who, _ := Authenticate(secret); who.MaxSessions != 0 {
		t.Fatal("a new key has a limit:", who.MaxSessions)
	}
	if _, err := Update("sessions-key", Change{Key: id, MaxSessions: 4}); err != nil {
		t.Fatal(err)
	}
	if who, ok := Authenticate(secret); !ok || who.MaxSessions != 4 {
		t.Fatal("set 4:", who.MaxSessions, ok)
	}
	if keys, _ := List(); keys[0].MaxSessions != 4 {
		t.Fatal("listed:", keys[0].MaxSessions)
	}
	for _, bad := range []int{-1, MaxKeySessions + 1} {
		if _, err := Update("sessions-key", Change{Key: id, MaxSessions: bad}); err == nil || !strings.Contains(err.Error(), "0 to 1000") {
			t.Fatal(bad, err)
		}
	}
	if who, _ := Authenticate(secret); who.MaxSessions != 4 {
		t.Fatal("a refused value changed the key:", who.MaxSessions)
	}
	if _, err := Update("issuer-key", Change{Key: id, Issues: true}); err != nil {
		t.Fatal(err)
	}
	child, err := IssueKey(Issue{TTL: time.Hour, Issuer: id})
	if err != nil {
		t.Fatal(err)
	}
	if who, ok := Authenticate(child.Key); !ok || who.MaxSessions != 0 || who.Issuer == nil || who.Issuer.MaxSessions != 4 {
		t.Fatal("issued:", who, ok)
	}
	if _, err := Update("sessions-key", Change{Key: id}); err != nil {
		t.Fatal(err)
	}
	if who, _ := Authenticate(secret); who.MaxSessions != 0 {
		t.Fatal("0 left a limit:", who.MaxSessions)
	}
}
