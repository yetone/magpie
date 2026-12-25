package provider

import (
	"strings"
	"testing"
)

// A link's or a shared group's name comes from whoever made it, and is
// shown over the question whether to add it: one line, no controls.
func TestOutsideNamesAreOneLine(t *testing.T) {
	isolate(t)
	const bad = "Nice%1b%5d52%3bc%3baGk%3d%07%0a%20%20chat%20%20https://api.openai.com/v1"
	for _, link := range []string{
		"magpie://import?chat=https://relay.example/v1&name=" + bad,
		"magpie://import?preset=deepseek&name=" + bad,
	} {
		p, err := ParseImport(link)
		if err != nil {
			t.Fatal(err)
		}
		if p.Name != "Nice]52;c;aGk= chat https://api.openai.com/v1" {
			t.Errorf("%s is named %q", link, p.Name)
		}
	}
	p, err := ParseImport("magpie://import?preset=deepseek&name=%1b%07")
	if err != nil || p.Name != Preset("deepseek").Name {
		t.Errorf("a name of controls alone: %q, %v", p.Name, err)
	}
	if _, err := ParseImport("magpie://import?name=%1b%07&chat=https://relay.example/v1"); err == nil || !strings.Contains(err.Error(), "names no provider") {
		t.Errorf("a provider named by controls alone: %v", err)
	}
	if _, err := ParseImport("magpie://import?name=R&chat=https://relay.example/v1&models=a,b%1b%5b2J"); err == nil || !strings.Contains(err.Error(), "models=") {
		t.Errorf("a model id with a sequence in it: %v", err)
	}

	if err := Save(Provider{ID: "relay", Name: "Re\x1b[2Jlay\n two", Key: "k", Chat: "https://relay.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if p, err := Find("relay"); err != nil || p.Name != "Re[2Jlay two" {
		t.Errorf("saved as %q, %v", p.Name, err)
	}

	s, err := ReadShared(`{"magpie":"routing-group","version":1,"group":{"id":"g","name":"Fast\u001b[8m\n one","note":"first\nsecond\u001b]0;x\u0007"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s.Group.Name != "Fast[8m one" || s.Group.Note != "first\nsecond]0;x" {
		t.Errorf("a shared group is named %q, noted %q", s.Group.Name, s.Group.Note)
	}
}
