package gateway

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// maskedHistory is chatHistory(turns) with a placeholder first met in a
// tool's output late in the conversation, where a value masking finds
// halfway through a task lies.
func maskedHistory(turns int) []byte {
	body := chatHistory(turns)
	at := bytes.LastIndex(body, []byte(`"role":"tool"`))
	at += bytes.Index(body[at:], []byte(`line é`))
	return bytes.Join([][]byte{body[:at], []byte(`{{HOSTNAME_abcdefgh}} `), body[at:]}, nil)
}

// The note is spliced into a long masked conversation with one copy of
// it: the body is read where it lies, not copied whole to be looked at
// (three copies before, 11.8 GB in 2.5 h of a user's gateway).
func TestPlaceholderNoteCopiesTheBodyOnce(t *testing.T) {
	body := maskedHistory(200)
	out := withPlaceholderNote(provider.Chat, body)
	if len(out) <= len(body) || !bytes.Contains(out, []byte(placeholderNote)) {
		t.Fatalf("no note in a %d-byte masked body", len(body))
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const runs = 5
	for range runs {
		withPlaceholderNote(provider.Chat, body)
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / runs; per > uint64(len(body))*3/2 {
		t.Fatalf("a note on a %d-byte body allocated %d bytes", len(body), per)
	}
}

func BenchmarkPlaceholderNoteChat(b *testing.B) {
	body := maskedHistory(200)
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		withPlaceholderNote(provider.Chat, body)
	}
}
