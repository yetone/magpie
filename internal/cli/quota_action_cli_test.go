package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// `magpie quota action` presses a button a plugin's card names: alone it
// lists the card's actions, with an id the plugin runs it, asking first
// when the plugin said to (y goes on, anything else does nothing, --yes
// doesn't ask), and an action or card not named runs nothing.
func TestQuotaActionCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	acts := []plugin.UsageAction{{ID: "use-reset", Label: "Use a banked reset", Confirm: "Spends one banked reset."}, {ID: "top-up", Label: "Top up"}}
	cards := []provider.SubscriptionQuota{
		{Provider: "fakeco", Name: "FakeCo", User: "a@fake", Actions: acts},
		{Provider: "fakeco", Name: "FakeCo", User: "b@fake", Actions: acts},
		{Provider: "fakeco", Name: "FakeCo", User: "c@fake"},
	}
	var ran []string
	wasCards, wasRun := quotaActionCards, quotaActionRun
	t.Cleanup(func() { quotaActionCards, quotaActionRun = wasCards, wasRun })
	quotaActionCards = func(context.Context) []provider.SubscriptionQuota { return cards }
	quotaActionRun = func(_ context.Context, p, user, id string) (plugin.ActionResult, error) {
		ran = append(ran, p+"/"+user+" "+id)
		if user == "b@fake" {
			return plugin.ActionResult{}, errors.New("FakeCo's resets are down")
		}
		return plugin.ActionResult{URL: "https://fake.example/top-up"}, nil
	}
	cmd := func(answer string, args ...string) (string, error) {
		t.Helper()
		in, err := os.CreateTemp(t.TempDir(), "in")
		if err != nil {
			t.Fatal(err)
		}
		in.WriteString(answer)
		in.Seek(0, 0)
		r, w, _ := os.Pipe()
		oldIn, oldOut := os.Stdin, os.Stdout
		os.Stdin, os.Stdout = in, w
		done := make(chan string)
		go func() { b, _ := io.ReadAll(r); done <- string(b) }()
		err = run(append([]string{"quota", "action"}, args...))
		w.Close()
		os.Stdin, os.Stdout = oldIn, oldOut
		in.Close()
		return <-done, err
	}

	out, err := cmd("", "fakeco/a@fake")
	if err != nil || !strings.Contains(out, "use-reset") || !strings.Contains(out, "Use a banked reset") || !strings.Contains(out, "top-up") {
		t.Fatalf("list: %v\n%s", err, out)
	}
	// two cards with actions: one is named
	if _, err = cmd("", "fakeco", "top-up"); err == nil || !strings.Contains(err.Error(), "name one") {
		t.Fatalf("two cards: %v", err)
	}
	// a card with none, an action it doesn't name, a flag it doesn't know
	for _, args := range [][]string{{"fakeco/c@fake"}, {"fakeco/a@fake", "fifth"}, {"fakeco/a@fake", "top-up", "--now"}, {}} {
		if _, err = cmd("", args...); err == nil {
			t.Fatalf("%q ran", args)
		}
	}
	if out, err = cmd("", "--help"); err != nil || !strings.Contains(out, "magpie quota action") {
		t.Fatalf("--help: %v\n%s", err, out)
	}
	if len(ran) != 0 {
		t.Fatalf("ran before a press: %q", ran)
	}

	if out, err = cmd("", "fakeco/a@fake", "top-up"); err != nil || !strings.Contains(out, "open https://fake.example/top-up") {
		t.Fatalf("top-up: %v\n%s", err, out)
	}
	// asked first: no is nothing done, y goes on, --yes doesn't ask
	if out, err = cmd("n\n", "fakeco/a@fake", "use-reset"); err == nil || !strings.Contains(out, "Spends one banked reset. [y/N]") {
		t.Fatalf("no: %v\n%s", err, out)
	}
	if out, err = cmd("y\n", "fakeco/a@fake", "use-reset"); err != nil || !strings.Contains(out, "Use a banked reset: done") {
		t.Fatalf("yes: %v\n%s", err, out)
	}
	if out, err = cmd("", "fakeco/A@fake", "use-reset", "--yes"); err != nil || strings.Contains(out, "[y/N]") {
		t.Fatalf("--yes: %v\n%s", err, out)
	}
	if _, err = cmd("", "fakeco/b@fake", "top-up"); err == nil || !strings.Contains(err.Error(), "FakeCo's resets are down") {
		t.Fatalf("a failed action: %v", err)
	}
	if got := strings.Join(ran, "|"); got != "fakeco/a@fake top-up|fakeco/a@fake use-reset|fakeco/a@fake use-reset|fakeco/b@fake top-up" {
		t.Fatalf("ran %q", got)
	}
}
