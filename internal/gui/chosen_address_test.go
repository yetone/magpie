package gui

import (
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// An app whose address and key are typed into it gets both on its row, with
// the words that say where. While something has to be put right first, the
// row says that and gives neither.
func TestChosenInGivesTheAddressToType(t *testing.T) {
	got := chosenInOf("/f.json", agent.Chosen{Where: "W", Address: "https://localhost:1", Key: "k", Say: "paste"})
	if want := (chosenInJSON{Where: "W", Address: "https://localhost:1", Key: "k", Say: "paste"}); *got != want {
		t.Errorf("ready to type: %+v, want %+v", *got, want)
	}
	got = chosenInOf("/f.json", agent.Chosen{Where: "W", Key: "k", Say: "turn on HTTPS"})
	if want := (chosenInJSON{Where: "W", Say: "turn on HTTPS", Mark: "wait"}); *got != want {
		t.Errorf("something to put right: %+v, want %+v", *got, want)
	}
	got = chosenInOf("/f.json", agent.Chosen{Where: "W", Key: "k"})
	if want := (chosenInJSON{Where: "W", Path: "/f.json", Key: "k"}); *got != want {
		t.Errorf("a file to choose: %+v, want %+v", *got, want)
	}
}
