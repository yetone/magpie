package memdistill

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A routing group conversations are read with isn't removed under the
// reader, by the switch it is on under (#11568); with both switches off
// its model reads nothing and holds nothing.
func TestGroupTheReaderIsOnStays(t *testing.T) {
	newSandbox(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "relay", Key: "fake", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"relay/m"}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		on, dream bool
		says      string
	}{{true, false, "Learn from conversations"}, {true, true, "Learn from conversations"}, {false, true, "Tidy up every night"}} {
		s, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		s.On, s.Dream, s.Model = tc.on, tc.dream, "magpie/group/pool"
		if err := save(s); err != nil {
			t.Fatal(err)
		}
		if err := provider.DeleteGroup("pool"); err == nil || !strings.Contains(err.Error(), "used by Library › Memory › "+tc.says+":") {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	s, _ := Load()
	s.On, s.Dream = false, false
	if err := save(s); err != nil {
		t.Fatal(err)
	}
	if err := provider.DeleteGroup("pool"); err != nil {
		t.Errorf("both off: %v", err)
	}
}
