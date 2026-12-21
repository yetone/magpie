package proc

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

// A real tool answers through Ask as through Output; its hold on a
// tool that doesn't end is tested in bare.
func TestAskRunsTheTool(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, err := Ask(context.Background(), sh, "-c", "echo hi")
	if err != nil || strings.TrimSpace(string(out)) != "hi" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := Ask(context.Background(), sh, "-c", "exit 1"); err == nil {
		t.Fatal("a tool that failed didn't say so")
	}
}
