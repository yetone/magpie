package gateway

import (
	"encoding/json"
	"testing"
)

// TestViewRawShared: a viewRaw is the decoded body's own bytes in every
// mode, capped so an append can't write over the body, where a
// json.RawMessage beside it is a copy; encoding/json, which a decode it
// can't do leaves to it, copies it as it does a json.RawMessage.
func TestViewRawShared(t *testing.T) {
	type msg struct {
		View viewRaw         `json:"view"`
		Raw  json.RawMessage `json:"raw"`
	}
	body := []byte(`{"view":[{"type":"text","text":"hi"}],"raw":[{"type":"text","text":"ho"}]}`)
	for name, decode := range map[string]func([]byte, any) error{"decodeJSON": decodeJSON, "decodeJSONView": decodeJSONView, "decodeJSONFacts": decodeJSONFacts} {
		var m msg
		if err := decode(body, &m); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(m.View) != `[{"type":"text","text":"hi"}]` {
			t.Fatalf("%s: view %s", name, m.View)
		}
		if !sharesBody(m.View, body) {
			t.Errorf("%s: the view was copied", name)
		}
		if cap(m.View) != len(m.View) {
			t.Errorf("%s: the view has room %d past its %d bytes, over the body", name, cap(m.View), len(m.View))
		}
		if name == "decodeJSON" && sharesBody(m.Raw, body) {
			t.Error("decodeJSON: a json.RawMessage of a body nobody holds was shared")
		}
	}
	var m msg
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	if string(m.View) != `[{"type":"text","text":"hi"}]` || sharesBody(m.View, body) {
		t.Errorf("encoding/json: view %s, shared %v", m.View, sharesBody(m.View, body))
	}
}

// TestReadAnthropicContentNotCopied: the full parse reads each message's
// content where it lies in the body. It copied every message's content
// first and read the copy into its blocks, so a long conversation was
// copied whole once more before what is kept of it was.
func TestReadAnthropicContentNotCopied(t *testing.T) {
	body := readToolTurnsBody(200)
	if _, err := readAnthropicOpts(body, true, false, false, true, true); err != nil {
		t.Fatal(err)
	}
	if raceOn {
		return
	}
	n := allocBytes(func() {
		if _, err := readAnthropicOpts(body, true, false, false, true, true); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("%d bytes allocated reading a %d-byte body whole (%.2f a byte)", n, len(body), float64(n)/float64(len(body)))
	if float64(n) > float64(len(body))*9.8 {
		t.Errorf("%d bytes allocated reading a %d-byte body whole, want at most %.2f a byte", n, len(body), 9.8)
	}
}
