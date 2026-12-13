package redact

import (
	"strings"
	"testing"
	"unsafe"
)

// A body that isn't JSON (a cut one) with nothing to take out is given
// back as it came, not joined and copied again; one with a key still
// has it taken out, line by line.
func TestScrubJSONTextUnchangedIsTheBody(t *testing.T) {
	body := []byte(`{"choices":[{"delta":{"content":"` + strings.Repeat("plain words ", 2000) + "\nmore\n")
	out := ScrubJSON(body)
	if string(out) != string(body) || unsafe.SliceData(out) != unsafe.SliceData(body) {
		t.Fatalf("an unchanged text body was copied (%d bytes, same memory %v)", len(out), unsafe.SliceData(out) == unsafe.SliceData(body))
	}
	const key = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	secret := []byte("first line\nAuthorization: Bearer " + key + "\n{\"cut")
	got := string(ScrubJSON(secret))
	if strings.Contains(got, key) || !strings.HasPrefix(got, "first line\n") || !strings.HasSuffix(got, "\n{\"cut") {
		t.Fatalf("a key in a text body: %q", got)
	}
}
