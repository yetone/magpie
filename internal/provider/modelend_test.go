package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// Every day of openAIEnds is one, and what may take a model's place before
// it stays longer.
func TestOpenAIEndsAreDays(t *testing.T) {
	p := Provider{ID: "openai", Name: "OpenAI", Key: "key", Chat: "https://api.openai.com/v1"}
	for id, e := range openAIEnds {
		if _, err := time.Parse(time.DateOnly, e.on); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if e.next != "" && (p.ModelNext(id) != e.next || p.ModelEnds(e.next) != "") {
			t.Errorf("%s goes over to %s, which ends on %q", id, e.next, p.ModelEnds(e.next))
		}
	}
	if got := p.ModelEnds("TTS-1"); got != SpeechEndsOn {
		t.Errorf("a name in capitals: %q", got)
	}
	if got := p.ModelEnds("gpt-6"); got != "" {
		t.Errorf("a model that goes on: %q", got)
	}
}

// A model its vendor said is retired is taken back by a list read after
// that still has it, and not by an older list, or one without it; said
// again after such a list, it counts again.
func TestARetiredModelComesBackWithTheList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	list := `{"data":[{"id":"chat-1"},{"id":"voice-1"}]}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(list)) }))
	t.Cleanup(up.Close)
	p := Provider{ID: "v", Name: "V", Key: "key", Chat: up.URL + "/v1"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	read := func() {
		t.Helper()
		if _, err := p.Fetch(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if p.ModelEnded("voice-1") {
		t.Fatal("ended out of nothing")
	}
	Retire("v", "voice-1")
	if !p.ModelEnded("voice-1") {
		t.Fatal("the list read before the answer took it back")
	}
	read()
	if p.ModelEnded("voice-1") {
		t.Fatal("still ended, though the list read since has it")
	}
	Retire("v", "voice-1")
	if !p.ModelEnded("voice-1") {
		t.Fatal("retired again, and not ended")
	}
	list = `{"data":[{"id":"chat-1"}]}`
	read()
	if catalog.LiveListedSince("v", "voice-1", time.Time{}) || !p.ModelEnded("voice-1") {
		t.Fatal("a list without it took it back")
	}
	Unretire("v", "voice-1")
	if p.ModelEnded("voice-1") {
		t.Fatal("ended, though it answered since")
	}
}
