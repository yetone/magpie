package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestNamesVideoMatchesFieldsFunc(t *testing.T) {
	ref := func(id string) bool {
		words := strings.FieldsFunc(strings.ToLower(id), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') })
		return slices.ContainsFunc(words, func(w string) bool { return w == "video" || w == "t2v" || w == "i2v" })
	}
	cases := []string{
		"",
		"claude-sonnet-4-5",
		"gpt-5.4-mini",
		"wan2.1-t2v-14b",
		"kling-I2V-pro",
		"veo-3-VIDEO-fast",
		"myvideo-model",
		"video2-model",
		"provider/model_t2v",
		"video\u212a",
		"中文-video-模型",
		"中文video模型",
	}
	for _, id := range cases {
		if got, want := namesVideo(id), ref(id); got != want {
			t.Errorf("namesVideo(%q) = %v, want %v", id, got, want)
		}
	}
	if allocs := testenv.AllocsPerRun(50, func() {
		if namesVideo("claude-sonnet-4-5-20260929") {
			t.Fatal("unexpected true")
		}
	}); allocs != 0 {
		t.Errorf("namesVideo allocated %.1f times, want 0", allocs)
	}
}
