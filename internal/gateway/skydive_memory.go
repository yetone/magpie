package gateway

// What a Skydive session leaves for the next one (internal/skydive/memory).
// ChatGPT has the client keep it, and works as in its own app only for one
// that does: it ends a task, and stops asking for the picture, once what
// the task left is said to be kept. The gateway keeps it in the client's
// place, so that every client has it and every other model can too.

import (
	"encoding/json"
	"errors"
	"iter"
	"log"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive/memory"
)

// SkydiveRemembers says what a session leaves is kept for the next one:
// unless the user turned that off, or has magpie keep no request's words.
// It is asked as a session begins and again each time there is something
// to keep, since either may be turned off while one goes on.
func SkydiveRemembers() bool {
	return !settings.Shared().SkydivePrefs.NoMemory && !HidesRequestText()
}

// remember gives ChatGPT, in offer, what the last session left. A client
// that keeps that itself says so in its offer, and does it.
func (t *skydiveTry) remember(offer []byte) ([]byte, error) {
	if gjson.GetBytes(offer, "session.history").Exists() || gjson.GetBytes(offer, "session.state_snapshot").Exists() {
		return offer, nil
	}
	// one that is to leave nothing has a memory all the same, its own
	store, masking := memory.Open(""), "plain"
	var mask *memory.Mask
	if t.mask != nil {
		// what is sealed in it is as it was sent. Not "masked", as the
		// first releases with a memory (v0.1.7282 on) had it: a file of
		// that name may have a value where nothing is masked anew
		masking = "masked anew"
		mask = &memory.Mask{Mask: t.maskAll, Restore: func(s string) string { return t.mask.Restore(s, true) }}
	}
	if SkydiveRemembers() {
		store = t.s.book.Store(t.c.who(), skydiveWhose(t.r), masking)
	}
	m, err := store.Begin(time.Now(), mask)
	if err != nil {
		log.Printf("skydive: a session begins without what the last one left: %v", err)
		if m, err = memory.Open("").Begin(time.Now(), mask); err != nil {
			return nil, err
		}
	}
	t.memory = m
	return skydiveMember(offer, "session", func(v []byte) ([]byte, error) {
		ms := bodyMembers(v)
		history, snapshot := m.Offer()
		return objectOf(append(ms, bodyMember{[]byte(`"history"`), history}, bodyMember{[]byte(`"state_snapshot"`), snapshot})), nil
	})
}

// maskAll is said with each masked.
func (t *skydiveTry) maskAll(said []string) ([]string, error) {
	type text struct {
		Text string `json:"text"`
	}
	l := make([]text, len(said))
	for i, s := range said {
		l[i].Text = s
	}
	b, err := json.Marshal(map[string]any{"content": l})
	if err != nil {
		return nil, err
	}
	b, _, err = maskJSONHits(t.mctx, t.mask, b)
	if err != nil {
		return nil, err
	}
	var got struct{ Content []text }
	if err := json.Unmarshal(b, &got); err != nil || len(got.Content) != len(said) {
		return nil, errors.New("magpie couldn't mask what was said in an earlier session")
	}
	out := make([]string, len(said))
	for i, v := range got.Content {
		out[i] = v.Text
	}
	return out, nil
}

// remembered takes msg, ChatGPT's, when it is about the memory: what it is
// told, and whether that was all there was to msg.
func (t *skydiveTry) remembered(msg []byte, stream func(iter.Seq[[]byte])) (back []byte, ok bool) {
	if t.memory == nil {
		return nil, false
	}
	if gjson.GetBytes(msg, "type").Str == "memory.update" && !SkydiveRemembers() {
		t.memory.Quit()
	}
	back, pages, ok := t.memory.Take(msg)
	if pages != nil {
		stream(pages)
	}
	return back, ok
}
