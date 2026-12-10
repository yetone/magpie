package provider

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

func TestMoveSignInsTakesTheRotatingOnes(t *testing.T) {
	signIn(t)
	declaresRotating(t)
	writePluginAuth(t, map[string]any{
		"minimax-code": map[string]any{"type": "oauth", "access": "m", "refresh": "r1", "expires": 3000, "accountId": "k@x.com"},
		"kiro":         map[string]any{"type": "oauth", "access": "k", "refresh": "r", "expires": 3000, "accountId": "k2@x.com"},
	})
	before, _ := os.ReadFile(plugin.AuthPath())
	s, err := CollectSignIns()
	if err != nil {
		t.Fatal(err)
	}
	mv, err := MoveSignIns(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Moved["minimax-code"]; !ok || len(s.Moved) != 1 {
		t.Fatalf("moved %v", s.Moved)
	}
	if len(s.Stay) != 0 {
		t.Fatalf("a moved sign-in is named as left here: %v", s.Stay)
	}
	if _, ok := s.Plugins["minimax-code"]; ok {
		t.Fatal("a moved sign-in is carried as a copy too")
	}
	if _, ok := s.Plugins["kiro"]; !ok {
		t.Fatal("a plain sign-in stopped being carried")
	}
	// the file wasn't written: nothing here changes
	if names, err := mv.Done(false); err != nil || len(names) != 0 {
		t.Fatalf("Done(false) = %v, %v", names, err)
	}
	if after, _ := os.ReadFile(plugin.AuthPath()); string(after) != string(before) {
		t.Fatalf("plugin-auth.json changed by a move not written:\n%s\n%s", before, after)
	}
}

// A sign-in renewed on the importing computer after the file was made is
// newer than the file's, and stays.
func TestRestoreMovedKeepsOneRenewedHere(t *testing.T) {
	signIn(t)
	declaresRotating(t)
	here := map[string]any{"type": "oauth", "access": "m3", "refresh": "r3", "expires": 9000, "accountId": "k@x.com"}
	writePluginAuth(t, map[string]any{"minimax-code": here})
	s := &SignIns{Moved: map[string]json.RawMessage{
		"minimax-code":   json.RawMessage(`{"type":"oauth","access":"m2","refresh":"r2","expires":5000,"accountId":"k@x.com"}`),
		"minimax-code#b": json.RawMessage(`{"type":"oauth","access":"mb","refresh":"rb","expires":5000,"accountId":"b@x.com"}`),
	}}
	r, err := RestoreSignIns(s)
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 1 || r.Kept != 1 {
		t.Fatalf("restore: %+v", r)
	}
	m, _ := plugin.AuthEntries()
	var got map[string]any
	json.Unmarshal(m["minimax-code"], &got)
	if got["refresh"] != "r3" {
		t.Fatalf("the sign-in renewed here was written over: %s", m["minimax-code"])
	}
	if _, ok := m["minimax-code#b"]; !ok {
		t.Fatalf("the moved sign-in wasn't put in: %v", m)
	}
}
