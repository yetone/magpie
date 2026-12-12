package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fresh(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	was := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { Dir = was })
	return dir
}

func post(t *testing.T, ch, text string) Message {
	t.Helper()
	m, err := Post(ch, Message{Text: text, Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func texts(ms []Message) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Text)
	}
	return strings.Join(out, ",")
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"build": "build", " #Build ": "build", "a_b-1": "a_b-1"} {
		if got, err := Name(in); err != nil || got != want {
			t.Errorf("Name(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "#", "-x", "a b", "../x", "a/b", "a.b", "con", "NUL", "com1", "lpt9", strings.Repeat("a", NameMost+1), "über"} {
		if got, err := Name(bad); err == nil {
			t.Errorf("Name(%q) = %q, no error", bad, got)
		}
	}
	if _, err := Name("compile"); err != nil {
		t.Error("compile is not a device")
	}
}

// Ids rise one by one; a read from a cursor gives what came after it, and
// with no cursor the channel's last messages.
func TestCursors(t *testing.T) {
	fresh(t)
	for i, s := range []string{"a", "b", "c", "d"} {
		if m := post(t, "build", s); m.ID != int64(i+1) || m.At.IsZero() {
			t.Fatalf("post %s: %+v", s, m)
		}
	}
	p, err := Read("build", 1, 2)
	if err != nil || texts(p.Messages) != "b,c" || p.Next != 3 || !p.More {
		t.Fatalf("since 1 limit 2: %+v %v", p, err)
	}
	p, _ = Read("build", p.Next, 10)
	if texts(p.Messages) != "d" || p.Next != 4 || p.More {
		t.Fatalf("since 3: %+v", p)
	}
	p, _ = Read("build", p.Next, 10)
	if len(p.Messages) != 0 || p.Next != 4 {
		t.Fatalf("since 4: %+v", p)
	}
	p, _ = Read("build", -1, 2)
	if texts(p.Messages) != "c,d" || p.Next != 4 {
		t.Fatalf("latest: %+v", p)
	}
	if _, err := Read("nobody", -1, 0); !errors.Is(err, ErrNoChannel) {
		t.Fatalf("a channel never posted in: %v", err)
	}
	if _, err := Post("build", Message{Text: "x", ReplyTo: 9}); err == nil {
		t.Fatal("a reply to a message that isn't there")
	}
	if m, err := Post("build", Message{Text: "re", ReplyTo: 2}); err != nil || m.ReplyTo != 2 {
		t.Fatalf("reply: %+v %v", m, err)
	}
}

// A channel keeps its last KeptMost messages and ids go on rising; a
// reader behind is told how many it missed.
func TestBounds(t *testing.T) {
	dir := fresh(t)
	for i := range KeptMost + 5 {
		post(t, "big", string(rune('a'+i%26)))
	}
	p, _ := Read("big", 0, ReadMost)
	if p.Dropped != 5 || p.Messages[0].ID != 6 || len(p.Messages) != ReadMost || !p.More {
		t.Fatalf("from 0: dropped %d first %d n %d", p.Dropped, p.Messages[0].ID, len(p.Messages))
	}
	cs, _ := List()
	if len(cs) != 1 || cs[0].Messages != KeptMost || cs[0].LastID != KeptMost+5 {
		t.Fatalf("list: %+v", cs)
	}
	// the text's bound, and the file's
	if _, err := Post("big", Message{Text: strings.Repeat("x", TextMost+1)}); err == nil {
		t.Fatal("text over the bound was taken")
	}
	for range 80 {
		post(t, "wide", strings.Repeat("y", TextMost))
	}
	if fi, err := os.Stat(filepath.Join(dir, "wide.json")); err != nil || fi.Size() > ChannelBytesMost {
		t.Fatalf("wide.json: %v %v", fi.Size(), err)
	}
	p, _ = Read("wide", 0, ReadMost)
	if n := len(p.Messages); n == 0 || n*TextMost > ReadBytesMost || !p.More || p.Dropped == 0 || p.Next != p.Messages[n-1].ID {
		t.Fatalf("a read past its bytes: n %d next %d dropped %d more %v", n, p.Next, p.Dropped, p.More)
	}
	if _, err := Post("x", Message{Text: "y", As: "a\nb"}); err == nil {
		t.Fatal("a name of two lines")
	}
	if _, err := Post("x", Message{Text: "  "}); err == nil {
		t.Fatal("an empty message")
	}
}

// At ChannelsMost a new channel takes the place of one quiet for IdleFor,
// and is refused while none is.
func TestChannelsBound(t *testing.T) {
	dir := fresh(t)
	was := now
	t.Cleanup(func() { now = was })
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	now = func() time.Time { return start }
	post(t, "old", "first")
	now = func() time.Time { return start.Add(IdleFor - time.Hour) }
	for i := 1; i < ChannelsMost; i++ {
		post(t, "c"+string(rune('a'+i/26))+string(rune('a'+i%26)), "x")
	}
	if _, err := Post("one-more", Message{Text: "x"}); err == nil {
		t.Fatal("a channel past the bound while none is quiet")
	}
	now = func() time.Time { return start.Add(IdleFor + time.Hour) }
	post(t, "one-more", "x")
	if _, err := os.Stat(filepath.Join(dir, "old.json")); !os.IsNotExist(err) {
		t.Fatalf("the quiet channel is still there: %v", err)
	}
	if cs, _ := List(); len(cs) != ChannelsMost || cs[0].Name != "one-more" {
		t.Fatalf("list: %d first %+v", len(cs), cs[0])
	}
	// a cursor past a channel begun again reads it from the start (in
	// the room of another quiet one)
	now = func() time.Time { return start.Add(2 * IdleFor) }
	post(t, "old", "again")
	if p, _ := Read("old", 5, 10); !p.Restarted || texts(p.Messages) != "again" {
		t.Fatalf("restarted: %+v", p)
	}
}

// A channel that can't be read is an error, and a post doesn't write
// over it.
func TestUnreadable(t *testing.T) {
	dir := fresh(t)
	bad := filepath.Join(dir, "x.json")
	os.WriteFile(bad, []byte(`{"seq":3,"messages":[`), 0o600)
	if _, err := Read("x", -1, 0); err == nil {
		t.Fatal("read a half file")
	}
	if _, err := Post("x", Message{Text: "y"}); err == nil {
		t.Fatal("posted over a half file")
	}
	if b, _ := os.ReadFile(bad); string(b) != `{"seq":3,"messages":[` {
		t.Fatalf("written over: %s", b)
	}
	if _, err := List(); err == nil {
		t.Fatal("listed past a half file")
	}
}

// A wait gives a message posted while it waits, gives one already there
// at once, and comes back empty at its timeout.
func TestWait(t *testing.T) {
	fresh(t)
	// only a post here wakes a wait, never the look for another process's
	was := pollEvery
	pollEvery = time.Hour
	t.Cleanup(func() { pollEvery = was })
	post(t, "w", "there")
	start := time.Now()
	p, err := Wait(context.Background(), "w", 0, 10, time.Minute)
	if err != nil || texts(p.Messages) != "there" || time.Since(start) > 5*time.Second {
		t.Fatalf("one there: %+v %v", p, err)
	}
	// with no cursor, a wait is for the next message: none came
	if p, err := Wait(context.Background(), "w", -1, 10, 10*time.Millisecond); err != nil || len(p.Messages) != 0 || p.Next != 1 {
		t.Fatalf("no cursor: %+v %v", p, err)
	}
	waiting := make(chan Page)
	go func() {
		p, _ := Wait(context.Background(), "w", 1, 10, time.Minute)
		waiting <- p
	}()
	// posted before the waiter reads or while it waits, the message is
	// after its cursor
	post(t, "w", "new")
	select {
	case p := <-waiting:
		if texts(p.Messages) != "new" || p.Next != 2 {
			t.Fatalf("woken: %+v", p)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("a post didn't wake the wait")
	}
	p, err = Wait(context.Background(), "w", 2, 10, 50*time.Millisecond)
	if err != nil || len(p.Messages) != 0 || p.Next != 2 {
		t.Fatalf("timed out: %+v %v", p, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Wait(ctx, "w", 2, 10, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
	// a channel no one posted in yet is waited on for its first message
	if p, err := Wait(context.Background(), "later", -1, 10, 10*time.Millisecond); err != nil || len(p.Messages) != 0 {
		t.Fatalf("not yet there: %+v %v", p, err)
	}
}

// Posts from many goroutines each get an id of their own, and none is lost.
func TestConcurrentPosts(t *testing.T) {
	fresh(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Post("c", Message{Text: string(rune('a' + i))})
		}()
	}
	wg.Wait()
	p, _ := Read("c", 0, 100)
	seen := map[int64]bool{}
	for _, m := range p.Messages {
		seen[m.ID] = true
	}
	if len(p.Messages) != 20 || len(seen) != 20 || p.Next != 20 {
		t.Fatalf("%d messages, %d ids, next %d", len(p.Messages), len(seen), p.Next)
	}
	b, _ := os.ReadFile(filepath.Join(Dir(), "c.json"))
	var f file
	if json.Unmarshal(b, &f) != nil || f.Seq != 20 {
		t.Fatalf("file: %s", b)
	}
}
