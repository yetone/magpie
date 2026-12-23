package gui

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// What the row of an app that takes magpie's file and key by hand is sent:
// the file and the key to give it; the new key alone while it still sends
// its old one, its file being chosen already (#11235); and neither when
// there is no key to give, with why.
func TestChosenInOf(t *testing.T) {
	for _, c := range []struct {
		name string
		in   agent.Chosen
		want string
	}{
		{"given", agent.Chosen{Where: "Settings", Key: "k"}, `{"where":"Settings","path":"/f.json","key":"k"}`},
		{"old", agent.Chosen{Where: "Settings", Key: "k", Old: true, Say: "Still old."}, `{"where":"Settings","path":"","key":"k","say":"Still old.","mark":"wait"}`},
		{"unread", agent.Chosen{Where: "Settings", Err: errors.New("no"), Say: "Can't be read: no."}, `{"where":"Settings","path":"","key":"","say":"Can't be read: no.","mark":"bad"}`},
	} {
		if got, _ := json.Marshal(chosenInOf("/f.json", c.in)); string(got) != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
