package usage

import (
	"os"
	"testing"
	"testing/synctest"
	"time"
)

// A reader waiting for the next row is woken once it is in the log, from
// Append, AppendWith and IngestReported alike.
func TestAppendedWakesOnceWritten(t *testing.T) {
	extraHome(t)
	holdClock(t, time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local))
	for name, write := range map[string]func(){
		"Append": func() { Append(Record{Agent: "codex", Provider: "openai", Model: "m", Input: 1, Status: 200}) },
		"AppendWith": func() {
			AppendWith(Record{Agent: "codex", Provider: "openai", Model: "m", Status: 200}, Extra{UsageUnknown: true})
		},
		"IngestReported": func() {
			if _, err := IngestReported([]Record{{RequestID: "r-" + time.Now().String(), Agent: "x", Provider: "openai", Model: "m", Input: 1}}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		c := Appended()
		info, _ := os.Stat(Path())
		write()
		select {
		case <-c:
		default:
			t.Fatalf("%s wrote and woke nobody", name)
		}
		after, err := os.Stat(Path())
		if err != nil || info != nil && after.Size() <= info.Size() {
			t.Fatalf("%s woke before its line was written", name)
		}
		select {
		case <-Appended():
			t.Fatalf("after %s, the next wait is woken already", name)
		default:
		}
	}
}

// A row written from inside a test's synctest bubble (the gateway's
// TestSameAPIErrorKeptAsSent writes its call's row there) leaves no
// channel of the bubble behind: the next row, written outside it, used to
// close that channel and kill the whole test binary ("close of synctest
// channel from outside bubble"). A reader outside is still woken.
func TestAppendedFromABubble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { appended() })
	appended()
	c := Appended()
	synctest.Test(t, func(t *testing.T) { appended() })
	select {
	case <-c:
	default:
		t.Fatal("a row written in a bubble woke nobody waiting outside it")
	}
	appended()
}
