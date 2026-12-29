package gateway

import "testing"

type countedText struct {
	streamEncoder
	text int
}

func (c *countedText) event(ev Event) { c.text += len(ev.Text) }

// A model that begins its JSON with blanks, and goes on with them, is looked
// at once for each: every event read all the blanks before it again.
func TestBlankStartOfAReplyIsReadOnce(t *testing.T) {
	const many = 400_000
	inOneGo(t, "a reply of blanks", func() {
		to := &countedText{}
		e := &fenceEncoder{streamEncoder: to}
		for range many {
			e.event(Event{Kind: KText, Text: "\n"})
		}
		e.event(Event{Kind: KText, Text: "```json\n{}\n```"})
		e.event(Event{Kind: KStop, Stop: "stop"})
		if to.text != len("{}") {
			t.Fatalf("%d bytes handed on, not the JSON alone", to.text)
		}
	})
}
