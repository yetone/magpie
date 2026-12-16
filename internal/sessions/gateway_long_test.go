package sessions

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Dreamkaka3 on X: a long gateway conversation (>128 turns and >400K chars)
// keeps all turns without dropping older ones, paginates via Tail/after, finds
// late turns via SearchGateway and GatewayTranscriptAt, counts all turns via
// GatewayCounted, and exports the complete Markdown via
// WriteGatewaySessionMarkdownKept without truncating at transcriptMax.
func TestGatewayLongConversationPaginationSearchAndExport(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-2 * time.Hour)
	const totalTurns = 160
	pad := strings.Repeat("a", 3000)
	for i := range totalTurns {
		turn := GatewayTurn{
			Agent:   "claude",
			Session: "long-gw",
			Time:    at.Add(time.Duration(i) * time.Second),
			Input:   []Part{{Role: "user", Kind: "text", Text: fmt.Sprintf("prompt-%03d %s", i, pad)}},
			Output:  []Part{{Role: "assistant", Kind: "text", Text: fmt.Sprintf("reply-%03d", i)}},
		}
		if err := SaveGatewayTurn(turn); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
	}

	first, err := GatewayTranscript("claude", "long-gw")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Tail || !first.Cut || first.Next() == 0 {
		t.Fatalf("first page should stop at transcriptMax with Tail=true: tail=%v cut=%v next=%d len=%d", first.Tail, first.Cut, first.Next(), len(first.Parts))
	}
	if !strings.HasPrefix(first.Parts[0].Text, "prompt-000 ") {
		t.Fatalf("oldest turn dropped: first part = %.40q", first.Parts[0].Text)
	}
	counted, err := GatewayCounted("claude", "long-gw", first)
	if err != nil || counted.Turns != totalTurns || counted.TurnsBefore != 0 {
		t.Fatalf("GatewayCounted = %d / before %d, err=%v; want %d / 0", counted.Turns, counted.TurnsBefore, err, totalTurns)
	}

	// Paginate to the very end
	all := append([]Part(nil), first.Parts...)
	for next := first.Next(); next > 0; {
		page, err := GatewayTranscriptAfter("claude", "long-gw", next)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, page.Parts...)
		if !page.Tail && page.Cut {
			t.Fatalf("final complete page should not report Cut when no part was clipped: %+v", page)
		}
		next = page.Next()
	}
	if len(all) != totalTurns*2 {
		t.Fatalf("paginated %d parts, want %d", len(all), totalTurns*2)
	}
	if got := all[len(all)-1].Text; got != fmt.Sprintf("reply-%03d", totalTurns-1) {
		t.Fatalf("last paginated part = %q", got)
	}

	// SearchGateway & GatewayTranscriptAt find text past 400K and past 128 turns
	needle := fmt.Sprintf("prompt-%03d", totalTurns-1)
	if hit, ok, err := SearchGateway(context.Background(), "claude", "long-gw", needle); err != nil || !ok || !strings.Contains(hit.Match, needle) {
		t.Fatalf("SearchGateway late turn: hit=%+v ok=%v err=%v", hit, ok, err)
	}
	atLate, err := GatewayTranscriptAt("claude", "long-gw", needle)
	if err != nil || atLate.From == 0 || atLate.Parts[len(atLate.Parts)-1].Text != fmt.Sprintf("reply-%03d", totalTurns-1) {
		t.Fatalf("GatewayTranscriptAt late turn: from=%d len=%d err=%v", atLate.From, len(atLate.Parts), err)
	}

	// Full Markdown export includes both the very first and very last turns
	var md bytes.Buffer
	s := Session{Agent: "claude", ID: "long-gw", Title: "Long gateway session", Start: at, Last: at.Add(time.Hour)}
	if err := WriteGatewaySessionMarkdownKept(&md, s, "Claude Code", KeepAll); err != nil {
		t.Fatal(err)
	}
	got := md.String()
	if !strings.Contains(got, "prompt-000 ") || !strings.Contains(got, needle) || !strings.Contains(got, fmt.Sprintf("reply-%03d", totalTurns-1)) {
		t.Fatalf("Markdown export missing start or end of long conversation (len=%d)", len(got))
	}
	if strings.Contains(got, "Not all of this session was kept") {
		t.Fatal("complete session export should not warn of missing turns")
	}
}

// Raising GatewayKeepMB above the 256 MiB default (or setting -1 unlimited)
// lets a single session's day file grow and be read past 256 MiB.
func TestGatewayKeepAllowsSessionPastDefaultCap(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	dir := filepath.Join(gatewayDir(), now.Format(time.DateOnly), gatewayIdentity("pi", "big"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Default 256 MiB still refuses a write past 256 MiB
	path := filepath.Join(dir, "turns.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(gatewaySessionMax - 16); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("\n"), gatewaySessionMax-17); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	turn := GatewayTurn{Agent: "pi", Session: "big", Time: now, Input: []Part{{Role: "user", Kind: "text", Text: "past 256m"}}}
	if err := SaveGatewayTurn(turn); err == nil {
		t.Fatal("default 256 MiB limit should still reject writes past 256 MiB")
	}
	// Raising storage cap to 1024 MiB allows saving past 256 MiB
	gatewayKeep(t, 0, 1024)
	if err := SaveGatewayTurn(turn); err != nil {
		t.Fatalf("with 1024 MiB cap, write past 256 MiB failed: %v", err)
	}
	// Unlimited (-1) also allows saving past 256 MiB
	gatewayKeep(t, 0, -1)
	if err := SaveGatewayTurn(turn); err != nil {
		t.Fatalf("with unlimited cap, write past 256 MiB failed: %v", err)
	}
}
