package catalog

import (
	"slices"
	"strings"
)

// Chats is whether models.dev knows the model of this id, however it is
// spelt, as one to talk with: most of the providers it lists serving the
// model say it takes text and answers in text, whatever else it hears or
// speaks (gpt-audio, qwen3.8-omni-flash, voxtral-small). False for one it
// doesn't list, and for one whose id names an API of its own: models.dev
// says gpt-4o-transcribe takes text too, which is only the prompt beside
// its recording, and gpt-realtime-2 answers on the Realtime API alone.
func Chats(id string) bool {
	if !chatsByName(bareID(id)) {
		return false
	}
	c := load()
	chats, _ := lookupBy(c, bareID(id), c.chats, true, true)
	return chats
}

func chatsByName(b string) bool {
	return ServesOf(b) == "" && !strings.Contains(b, "realtime") && !strings.Contains(b, "-live")
}

// chats is Chats for a bare id as models.dev writes it, and whether it
// lists the model at all.
func (c *loadedCatalog) chats(b string) (chats, listed bool) {
	if !c.listed[b] && !c.canonical[b] {
		return false, false
	}
	return !c.mute[b] && chatsByName(b), true
}

// talks is whether a models.dev row says the model takes text and gives
// text. One that says nothing of what it takes or gives is a chat model,
// which is what the list is of (textModel).
func talks(m *mdModel) bool {
	says := func(kinds []string) bool { return len(kinds) == 0 || slices.Contains(kinds, "text") }
	return says(m.Modalities.Input) && says(m.Modalities.Output)
}
