package provider

import (
	"slices"
	"testing"
)

func TestOtherSpellings(t *testing.T) {
	vertex := Provider{ID: "gv", Preset: VertexPreset}
	relay := Provider{ID: "relay"}
	for _, c := range []struct {
		p     Provider
		model string
		want  []string
	}{
		{relay, "x", []string{"models/x", "x:latest"}},
		{relay, "models/x", []string{"x", "x:latest"}},
		{relay, "x:latest", []string{"x", "models/x"}},
		{relay, "/Models//x/:LATEST", []string{"x/:LATEST", "x", "models/x", "x:latest"}},
		{relay, "models/x:latest", []string{"x:latest", "x", "models/x"}},
		{relay, "google/x", []string{"models/google/x", "google/x:latest"}},
		{relay, "org/x:free", []string{"models/org/x:free"}},
		{relay, "org/x:7b:latest", []string{"org/x:7b", "models/org/x:7b"}},
		{relay, "", nil},
		{relay, " / ", nil},
		{relay, ":latest", nil},
		{vertex, "google/x", []string{"x", "models/x", "x:latest"}},
		{vertex, "x", []string{"models/x", "x:latest", "google/x"}},
		{vertex, "Google/models/x", []string{"x", "models/x", "x:latest", "google/x"}},
	} {
		if got := c.p.otherSpellings(c.model); !slices.Equal(got, c.want) {
			t.Errorf("%s of %s: %q, want %q", c.model, c.p.ID, got, c.want)
		}
	}
}

// At Vertex AI a Gemini goes as google/x and as x: off by one, off by both.
func TestDisabledVertexModelBySpelling(t *testing.T) {
	isolate(t)
	p := Provider{ID: "gv", Name: "Vertex", Preset: VertexPreset, Key: "k", Models: []string{"gem-1", "gem-2"}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if err := DisableModels("gv/gem-1"); err != nil {
		t.Fatal(err)
	}
	for model, want := range map[string]bool{"gem-1": true, "google/gem-1": true, "Google/GEM-1": true, "google/models/gem-1": true, "gem-2": false, "google/gem-2": false} {
		if _, off := ModelDisabled(&p, model); off != want {
			t.Errorf("%s: off %v, want %v", model, off, want)
		}
	}
	other := Provider{ID: "gw", Name: "Relay", Key: "k", Models: []string{"gem-1"}}
	if err := DisableModels("gw/gem-1"); err != nil {
		t.Fatal(err)
	}
	if _, off := ModelDisabled(&other, "google/gem-1"); off {
		t.Error("google/gem-1 is a model of its own at a provider that isn't Vertex AI")
	}
}
