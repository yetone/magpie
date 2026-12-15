package codexcat

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Codex knows "audio" as an input kind from 0.145.0 (AudioFrom); a version
// before it, a pre-release of 0.145.0, and one magpie can't read do not.
func TestTakesAudio(t *testing.T) {
	for v, want := range map[string]bool{
		"0.145.0": true, "0.177.3": true, "0.177.0-alpha.2.1": true, "v0.150.1": true, "1.0.0": true,
		"0.144.6": false, "0.145.0-alpha.3": false, "0.99.0": false, "": false, "codex": false, "0.145": false,
	} {
		if got := TakesAudio(v); got != want {
			t.Errorf("TakesAudio(%q) = %v, want %v", v, got, want)
		}
	}
}

// inputsOf is each model's input_modalities in the catalog b, by slug.
func inputsOf(t *testing.T, b []byte) map[string][]string {
	t.Helper()
	var got struct {
		Models []struct {
			Slug       string   `json:"slug"`
			Modalities []string `json:"input_modalities"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, m := range got.Models {
		out[m.Slug] = m.Modalities
	}
	return out
}

// A model whose source says it takes audio (models.dev's gpt-6.3-astra:
// text, image, audio, pdf) is said to take audio to a Codex that knows the
// word, and to one before 0.145.0 only text and image. pdf and video are
// never said: Codex 0.177.3 fails its whole config on "pdf" (慕慕珍珍 on
// Discord). A routing group says the kinds its members take, as it does
// images, and a vendor's own Codex entry keeps none Codex doesn't know.
func TestCodexCatalogAudio(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	astra := []string{"text", "image", "audio", "pdf"}
	ms := []catalog.Model{
		{ID: "relay/astra-6.3", Name: "Astra", Images: true, InputModalities: astra},
		{ID: "group/listen", Name: "listen", Images: true, InputModalities: astra},
		{ID: "vid/watch", Name: "watch", InputModalities: []string{"text", "video", "audio"}},
		{ID: "a/text", Name: "text", InputModalities: []string{"text", "pdf"}},
		{ID: "vendor/hear", Name: "hear", Images: true, InputModalities: astra,
			Codex: json.RawMessage(`{"slug":"hear","display_name":"Hear","input_modalities":["text","image","pdf","video"]}`)},
	}
	for _, c := range []struct {
		audio bool
		want  map[string][]string
	}{
		{true, map[string][]string{
			"relay/astra-6.3": {"text", "image", "audio"}, "group/listen": {"text", "image", "audio"},
			"vid/watch": {"text", "audio"}, "a/text": {"text"}, "vendor/hear": {"text", "image", "audio"},
		}},
		{false, map[string][]string{
			"relay/astra-6.3": {"text", "image"}, "group/listen": {"text", "image"},
			"vid/watch": {"text"}, "a/text": {"text"}, "vendor/hear": {"text", "image"},
		}},
	} {
		got := inputsOf(t, CatalogUsedAudio(ms, "", nil, c.audio))
		for slug, want := range c.want {
			if !slices.Equal(got[slug], want) {
				t.Errorf("audio %v: %s input_modalities %q, want %q", c.audio, slug, got[slug], want)
			}
		}
		for slug, in := range got {
			for _, k := range in {
				if k != "text" && k != "image" && k != "audio" {
					t.Errorf("audio %v: %s says %q, which no Codex reads: %q", c.audio, slug, k, in)
				}
			}
		}
	}
}

// Catalog, Entries and EntriesAt say audio only when every Codex that reads
// this machine's catalogs knows the word (ReadersTakeAudio), and none when
// that isn't known.
func TestCodexCatalogAudioFollowsReaders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	was := ReadersTakeAudio
	t.Cleanup(func() { ReadersTakeAudio = was })
	ms := []catalog.Model{{ID: "relay/astra-6.3", Name: "Astra", Images: true, InputModalities: []string{"text", "image", "audio", "pdf"}}}
	for _, c := range []struct {
		readers func() bool
		want    []string
	}{
		{nil, []string{"text", "image"}},
		{func() bool { return false }, []string{"text", "image"}},
		{func() bool { return true }, []string{"text", "image", "audio"}},
	} {
		ReadersTakeAudio = c.readers
		if got := inputsOf(t, Catalog(ms))["relay/astra-6.3"]; !slices.Equal(got, c.want) {
			t.Errorf("Catalog: %q, want %q", got, c.want)
		}
		for name, es := range map[string][]any{"Entries": Entries(ms, 0), "EntriesAt": EntriesAt(ms, 0, "")} {
			b, _ := json.Marshal(map[string]any{"models": es})
			if got := inputsOf(t, b)["relay/astra-6.3"]; !slices.Equal(got, c.want) {
				t.Errorf("%s: %q, want %q", name, got, c.want)
			}
		}
	}
}
