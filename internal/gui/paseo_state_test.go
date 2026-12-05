package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Paseo is on the page once ~/.paseo is there, with magpie to put in its
// Claude model picker (@TheMist016 on X).
func TestStateListsPaseo(t *testing.T) {
	home := sandboxHome(t)
	t.Setenv("PASEO_HOME", "")
	find := func() *agentJSON {
		for _, a := range state().Agents {
			if a.ID == "paseo" {
				return &a
			}
		}
		return nil
	}
	if find() != nil {
		t.Fatal("listed with no ~/.paseo")
	}
	os.MkdirAll(filepath.Join(home, ".paseo"), 0o755)
	a := find()
	if a == nil {
		t.Fatal("Paseo not listed")
	}
	if a.Name != "Paseo" || len(a.Fields) != 1 || a.Fields[0].Key != "provider" || a.Fields[0].Options[0].Value != "magpie" {
		t.Fatalf("Paseo: %+v", a)
	}
	if a.MenuIn != "" || a.MenuOff {
		t.Errorf("not connected, yet says where its models are: %+v", a)
	}
	// connected, its row says the models are in Claude Code's menu, and
	// that Claude is off where Paseo has it off (BoYanZh, #9088)
	path := filepath.Join(home, ".paseo", "config.json")
	for _, c := range []struct {
		claude string
		off    bool
	}{{``, false}, {`"enabled":true,`, false}, {`"enabled":false,`, true}} {
		os.WriteFile(path, []byte(`{"agents":{"providers":{"claude":{`+c.claude+`"additionalModels":[{"id":"x/y","label":"Y","description":"`+provider.ViaMagpie+`"}]}}}}`), 0o600)
		a = find()
		if !a.Wired || a.MenuIn != "Claude Code" || a.MenuOff != c.off {
			t.Errorf("claude {%s}: wired %v, menuIn %q, menuOff %v", c.claude, a.Wired, a.MenuIn, a.MenuOff)
		}
	}
}
