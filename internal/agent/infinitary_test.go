package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// Infinitary (#8465) reaches the gateway as a Custom API connection, and
// its requests carry no User-Agent (node:http, customApiTransport.ts), so
// it is known by the key it is given, magpie-infinitary, which the gateway
// reads as the id after "magpie-". Unknown, that id was drawn as the cube
// under its raw name, and /agent/infinitary/v1 wasn't taken as its
// address. It is a client, not an agent magpie configures: there is no
// config of Infinitary's that magpie can write.
func TestInfinitaryIsAClient(t *testing.T) {
	a, _ := FindIn(ClientsIn(nil), "infinitary")
	if a == nil || a.Name != "Infinitary" || a.Icon != "infinitary-color" {
		t.Fatalf("Infinitary's client entry = %+v", a)
	}
	if len(a.UA) != 0 {
		t.Errorf("Infinitary sends no User-Agent, but is matched by %q", a.UA)
	}
	if a.Bin != "" || a.Path != "" || len(a.Fields) != 0 {
		t.Errorf("Infinitary has agent configuration: %+v", a)
	}
	if a, _ := FindIn(All(), "infinitary"); a != nil {
		t.Error("Infinitary became an agent row")
	}
	if !usage.IsAgent("infinitary") || usage.AgentName("infinitary") != "Infinitary" || usage.AgentOf("infinitary") != "infinitary" {
		t.Errorf("the key's id isn't known: IsAgent %v, name %q, id %q", usage.IsAgent("infinitary"), usage.AgentName("infinitary"), usage.AgentOf("infinitary"))
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "infinitary-color.svg")); err != nil {
		t.Errorf("Infinitary has no icon file: %v", err)
	}
}
