package catalog

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// What a model takes, by bare id, is what most providers list it with, so
// a model a list gives bare (Vertex AI's, a relay's) is said to take audio
// when models.dev's providers say so. Nothing listed is nothing known.
func TestInputsOf(t *testing.T) {
	writeCatalog(t, `{
	  "google-vertex": {"models": {
	    "gemini-3.5-flash": {"id":"gemini-3.5-flash","modalities":{"input":["text","image","video","audio","pdf"],"output":["text"]}},
	    "openai/gpt-oss-120b-maas": {"id":"openai/gpt-oss-120b-maas","modalities":{"input":["text"],"output":["text"]}}
	  }},
	  "google": {"models": {"gemini-3.5-flash": {"id":"gemini-3.5-flash","modalities":{"input":["text","image","audio","video","pdf"],"output":["text"]}}}},
	  "relay": {"models": {"google/gemini-3.5-flash": {"id":"google/gemini-3.5-flash","modalities":{"input":["text","image"],"output":["text"]}}}},
	  "bare": {"models": {"plain": {"id":"plain"}}}
	}`)
	for id, want := range map[string][]string{
		"gemini-3.5-flash":         {"text", "image", "audio", "video", "pdf"},
		"google/gemini-3.5-flash":  {"text", "image", "audio", "video", "pdf"},
		"openai/gpt-oss-120b-maas": {"text"},
		"plain":                    nil,
		"unknown":                  nil,
	} {
		if got := InputsOf(id); !slices.Equal(got, want) {
			t.Errorf("InputsOf(%q) = %v, want %v", id, got, want)
		}
	}
}

// The audio and video a model's maker lists it taking (the lab file) stay
// when most of the providers serving it leave them out: relays copy its
// kinds in part (ZtqLoXBN9yuE on X). The cases are models.dev's on 12-15:
// OpenAI's GPT-6.3 Astra Healthcare against Eden AI's "text", Microsoft's
// Phi-4-multimodal against nano-gpt's, and ByteDance's Seed 2.0 Lite whose
// relays dropped its audio. What the lab doesn't list isn't taken away
// (Ministral 3B's image), and a pdf the lab lists isn't added.
func TestLabMediaOutlastsTheVote(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Cleanup(Reset)
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(CachePath(), `{
	  "openai": {"models": {"gpt-6.3-astra-healthcare": {"id":"gpt-6.3-astra-healthcare","modalities":{"input":["text","image","pdf","audio"],"output":["text"]}}}},
	  "edenai": {"models": {
	    "gpt-6.3-astra-healthcare": {"id":"gpt-6.3-astra-healthcare","modalities":{"input":["text"],"output":["text"]}},
	    "gpt-5.3-codex-spark": {"id":"gpt-5.3-codex-spark","modalities":{"input":["text"],"output":["text"]}}
	  }},
	  "nano-gpt": {"models": {
	    "phi-4-multimodal-instruct": {"id":"phi-4-multimodal-instruct","modalities":{"input":["text"],"output":["text"]}},
	    "bytedance-seed/seed-2.0-lite": {"id":"bytedance-seed/seed-2.0-lite","modalities":{"input":["text","image","video"],"output":["text"]}},
	    "ministral-3b": {"id":"ministral-3b","modalities":{"input":["text","image"],"output":["text"]}}
	  }},
	  "openrouter": {"models": {"bytedance-seed/seed-2.0-lite": {"id":"bytedance-seed/seed-2.0-lite","modalities":{"input":["text","image","video"],"output":["text"]}}}},
	  "aimlapi": {"models": {"bytedance-seed/seed-2.0-lite": {"id":"bytedance-seed/seed-2.0-lite","modalities":{"input":["text","image","audio","video"],"output":["text"]}}}}
	}`)
	write(LabsPath(), `{
	  "openai/gpt-6.3-astra-healthcare": {"id":"gpt-6.3-astra-healthcare","modalities":{"input":["text","image","pdf","audio"],"output":["text"]}},
	  "openai/gpt-5.3-codex-spark": {"id":"gpt-5.3-codex-spark","modalities":{"input":["text","image","pdf"],"output":["text"]}},
	  "microsoft/phi-4-multimodal-instruct": {"id":"phi-4-multimodal-instruct","modalities":{"input":["text","image","audio"],"output":["text"]}},
	  "bytedance-seed/seed-2.0-lite": {"id":"seed-2.0-lite","modalities":{"input":["text","image","audio","video"],"output":["text"]}},
	  "mistral/ministral-3b": {"id":"ministral-3b","modalities":{"input":["text"],"output":["text"]}}
	}`)
	Reset()
	for id, want := range map[string][]string{
		"gpt-6.3-astra-healthcare":            {"text", "audio"},
		"openai/gpt-6.3-astra-healthcare":     {"text", "audio"},
		"phi-4-multimodal-instruct":           {"text", "audio"},
		"bytedance-seed/seed-2.0-lite":        {"text", "image", "audio", "video"},
		"ministral-3b":                        {"text", "image"},
		"gpt-5.3-codex-spark":                 {"text"},
		"microsoft/phi-4-multimodal-instruct": {"text", "audio"},
	} {
		if got := InputsOf(id); !slices.Equal(got, want) {
			t.Errorf("InputsOf(%q) = %v, want %v", id, got, want)
		}
	}
}
