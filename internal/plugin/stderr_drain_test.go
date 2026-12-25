package plugin

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The test binary stands in for a plugin's child when MAGPIE_STDERR_CHILD is
// set: 8 MiB to stderr with no newline, then a marker line, then it exits.
func init() {
	if os.Getenv("MAGPIE_STDERR_CHILD") == "1" {
		chunk := strings.Repeat("x", 64<<10)
		for range 128 {
			os.Stderr.WriteString(chunk)
		}
		os.Stderr.WriteString("\nMARKER\n")
		os.Exit(0)
	}
}

// A plugin's console.log of one line over 4 MiB stopped the drain, and nothing
// read the child's stderr after that, so the child blocked on its next write.
// The drain goes on past it, logging the line's start and every line after.
func TestDrainStderrKeepsTheChildGoing(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })

	cmd := exec.Command(os.Args[0], "-test.run=^TestDrainStderrKeepsTheChildGoing$")
	cmd.Env = append(os.Environ(), "MAGPIE_STDERR_CHILD=1")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	drained := make(chan struct{})
	go func() {
		drainStderr(stderr)
		close(drained)
	}()
	// Wait closes the pipe once the child has ended, with what is still in it
	// unread, so it comes after the drain, which ends when the child does
	select {
	case <-drained:
	case <-time.After(15 * time.Second):
		cmd.Process.Kill()
		<-drained
		cmd.Wait()
		t.Fatal("the child is still blocked writing stderr after a line over 4 MiB")
	}
	// a drain that gave up leaves the child writing to nobody: with this end
	// closed it is told so, instead of holding Wait for ever
	stderr.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the drain ended before the child: %v", err)
	}
	if !strings.Contains(logs.String(), "plugin: MARKER\n") {
		t.Fatalf("the line after the overlong one isn't logged:\n%.300s", logs.String())
	}
	if logs.Len() > 2*logLineCap {
		t.Fatalf("the log holds %d bytes of an 8 MiB line", logs.Len())
	}
	if want := fmt.Sprintf("… (%d more bytes)\n", 8<<20-logLineCap); !strings.Contains(logs.String(), want) {
		t.Fatalf("the log doesn't say how much of the line is left out (%q)", want)
	}
}

// Every line comes out as it was written, up to logLineCap and whole
// characters, whether or not the last one ends.
func TestDrainStderrLines(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })

	full := strings.Repeat("a", logLineCap-1)
	var got []string
	in := "one\n\ntwo\r\n" + full + "\n" + full + "é tail\n" + strings.Repeat("b", 3*logLineCap) + "\nlast"
	drainStderrTo(strings.NewReader(in), func(s string) { got = append(got, s) })
	want := []string{"one", "", "two", full, full + "… (7 more bytes)",
		strings.Repeat("b", logLineCap) + fmt.Sprintf("… (%d more bytes)", 2*logLineCap), "last"}
	if len(got) != len(want) {
		t.Fatalf("%d lines, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d is %d bytes, …%q, want %d, …%q", i, len(got[i]), got[i][max(0, len(got[i])-30):], len(want[i]), want[i][max(0, len(want[i])-30):])
		}
	}
	if n := strings.Count(logs.String(), "plugin: "); n != len(want) {
		t.Errorf("%d lines logged, want %d", n, len(want))
	}
}

// A message a plugin sends to magpie's log or as a toast is held to the
// same length: either could fill the log as a line of stderr could.
func TestPluginMessagesInTheLogAreShort(t *testing.T) {
	long := strings.Repeat("界", 1<<20)
	if got := cutLog(long); len(got) > logLineCap+40 || !utf8.ValidString(got) || !strings.HasSuffix(got, " more bytes)") {
		t.Errorf("%d bytes of a %d-byte message kept, ending %q", len(got), len(long), got[len(got)-30:])
	}
	if got := cutLog("as it was"); got != "as it was" {
		t.Errorf("a short message came out %q", got)
	}
	src, err := os.ReadFile("host.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(src), "\n") {
		if strings.Contains(line, "log.Print") && strings.Contains(line, "m.Message") && !strings.Contains(line, "cutLog(") {
			t.Errorf("a plugin's message is logged whole: %s", strings.TrimSpace(line))
		}
	}
}
