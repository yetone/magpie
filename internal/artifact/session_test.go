package artifact

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// A reply too long to keep is cut between characters.
func TestSessionUpdateCutsBetweenCharacters(t *testing.T) {
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Chat</title><p>chat</p>")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Delete(a.ID) })
	m, err := SessionAppend(a.ID, SessionMessage{Role: "assistant"})
	if err != nil {
		t.Fatal(err)
	}
	whole := strings.Repeat("a", MaxSessionMsgBytes-1)
	if err := SessionUpdate(a.ID, m.ID, func(m *SessionMessage) { m.Text = whole + "是" }); err != nil {
		t.Fatal(err)
	}
	got, err := SessionMessages(a.ID, "")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %d messages", err, len(got))
	}
	if got[0].Text != whole {
		t.Errorf("the cut text ends in %q", got[0].Text[len(got[0].Text)-4:])
	}
}

// A reply still being written when its page is deleted doesn't bring the
// page's folder back.
func TestSessionUpdateLeavesADeletedPageGone(t *testing.T) {
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Chat</title><p>chat</p>")})
	if err != nil {
		t.Fatal(err)
	}
	m, err := SessionAppend(a.ID, SessionMessage{Role: "assistant", Status: "streaming"})
	if err != nil {
		t.Fatal(err)
	}
	err = SessionUpdate(a.ID, m.ID, func(m *SessionMessage) {
		m.Text = "secret"
		if err := Delete(a.ID); err != nil {
			t.Fatal(err)
		}
	})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("the write said %v", err)
	}
	if _, err := os.Stat(folder(a.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the page's folder is back: %v", err)
	}
}
