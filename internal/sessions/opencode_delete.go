package sessions

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// OpenCode keeps its sessions in its SQLite database (opencode.db), which
// OpenCode's background service may hold open. Rather than deleting rows from
// that database behind OpenCode's back, magpie asks OpenCode's own CLI
// (`opencode session delete <id>`) to remove the session and its child
// sessions (chen1plus94 on X). Because the CLI deletes rows in place,
// OpenCode deletion is permanent (not moved to magpie's trash); call numbers
// are still saved in kept-calls first so Usage keeps what the session spent.

var (
	openCodeDeleteTimeout = 30 * time.Second
	findOpenCodeBin       = func() string { return proc.FindTool("opencode") }
	runOpenCodeDelete     = execOpenCodeDelete
)

func execOpenCodeDelete(ctx context.Context, bin, id string) error {
	cmd := proc.CommandContext(ctx, bin, "session", "delete", id)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return fmt.Errorf("opencode session delete: %w", err)
	}
	return fmt.Errorf("opencode session delete: %s", msg)
}

// deleteOpenCode deletes an OpenCode session and its child sessions via
// `opencode session delete <id>`, preserving Usage call counts and hiding
// gateway records. Called from DeleteSeen under storeMu and mu.
func deleteOpenCode(id string, fs []file, s Session, seen func(key string) bool) (Trashed, error) {
	now := time.Now()
	if !s.Last.IsZero() && now.Sub(s.Last) < ActiveWindow {
		return Trashed{}, ErrActive
	}
	for _, f := range fs {
		if mt := f.mod.Time(); !mt.IsZero() && now.Sub(mt) < ActiveWindow {
			return Trashed{}, ErrActive
		}
	}
	bin := findOpenCodeBin()
	if bin == "" {
		return Trashed{}, errors.New("opencode is not installed")
	}
	paths := make([]string, 0, len(fs))
	for _, f := range fs {
		paths = append(paths, f.path)
	}
	keepKey := "opencode/" + now.UTC().Format("20060102T150405.000000000") + "-" + id
	kept, err := keepCallsIn(paths, keepKey)
	if err != nil {
		unkeepTrash(keepKey, kept)
		return Trashed{}, fmt.Errorf("keeping what its calls spent: %w", err)
	}
	// Release magpie's read-only SQLite handles before asking the OpenCode CLI
	// to write to opencode.db.
	closeDBs()
	resetOCCalls()

	ctx, cancel := context.WithTimeout(context.Background(), openCodeDeleteTimeout)
	defer cancel()
	if err := runOpenCodeDelete(ctx, bin, id); err != nil {
		unkeepTrash(keepKey, kept)
		return Trashed{}, err
	}
	keys := GatewayKeys(s)
	if seen != nil {
		keys = slices.DeleteFunc(keys, func(k string) bool { return !seen(k) })
	}
	if _, err := hideGateway(keys, now); err != nil {
		log.Printf("sessions: deleting opencode/%s: its gateway record stays listed: %v", id, err)
	}
	for _, f := range fs {
		delete(cache, f.path)
	}
	saveCache()
	forgetSessionListings(paths)
	resetOCCalls()
	return Trashed{
		Agent:     "opencode",
		ID:        id,
		Title:     s.Title,
		Cwd:       s.Cwd,
		Last:      s.Last,
		Deleted:   now,
		KeptCalls: kept,
	}, nil
}
