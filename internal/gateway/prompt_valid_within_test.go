package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// longTurns is a request of many turns, each message's content well
// under 1/heldShareMost of the body but over validMemoMin: the size at
// which each content was checked byte by byte again.
func longTurns(t *testing.T, from provider.Protocol) []byte {
	t.Helper()
	text := strings.Repeat("the quick brown fox reads the file again. ", 1000) // ~42 KB
	var msgs []any
	for i := range 8 {
		id := fmt.Sprintf("call_%d", i)
		if from == provider.Anthropic {
			msgs = append(msgs,
				map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}}},
				map[string]any{"role": "assistant", "content": []any{
					map[string]any{"type": "text", "text": text},
					map[string]any{"type": "tool_use", "id": id, "name": "Read", "input": map[string]any{"file_path": "/x/" + id}},
				}},
				map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id,
					"content": []any{map[string]any{"type": "text", "text": text}}}}},
			)
			continue
		}
		msgs = append(msgs,
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}},
		)
	}
	body, err := json.Marshal(map[string]any{"model": "m", "max_tokens": 10, "messages": msgs})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// A request's prompt is read off a body already checked whole: each
// message's content is not checked again, byte by byte, for being JSON.
// Each was, those under 1/heldShareMost of the body (every one but the
// longest): a second pass over the conversation on every request, ~5%
// of a Claude Code request's CPU.
func TestPromptReadsAHeldBodysContentUnchecked(t *testing.T) {
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Chat} {
		t.Run(string(from), func(t *testing.T) {
			body := longTurns(t, from)
			want := promptOf(from, bytes.Clone(body))
			if want == nil {
				t.Fatal("no prompt")
			}
			rel := holdBodyScoped(body, nil)
			if rel == nil {
				t.Fatal("not held")
			}
			defer rel()
			if !jsonValid(body) {
				t.Fatal("body not valid")
			}
			var parts, whole int
			f := func(data []byte) {
				if len(data) == len(body) {
					whole++
				} else {
					parts++
				}
			}
			validScanned.Store(&f)
			defer validScanned.Store(nil)
			got := promptOf(from, body)
			if parts != 0 || whole != 0 {
				t.Fatalf("a %d-byte body checked whole: then %d of its contents and the body %d times checked again", len(body), parts, whole)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("read off the held body:\n%+v\nwant\n%+v", got, want)
			}
		})
	}
}

// Only a body found valid whole vouches for what lies in it: a held body
// not checked yet, or found invalid, leaves each part to its own check.
func TestValidWithinOnlyAValidBody(t *testing.T) {
	body := longTurns(t, provider.Anthropic)
	part := body[bytes.Index(body, []byte(`[{"text":"`)):]
	part = part[:bytes.IndexByte(part, ']')+1]
	if len(part)*heldShareMost >= len(body) {
		t.Fatalf("a %d-byte part of %d is not small", len(part), len(body))
	}
	rel := holdBodyScoped(body, nil)
	if rel == nil {
		t.Fatal("not held")
	}
	if validWithin(part) {
		t.Fatal("a part of a body not checked yet counted as valid")
	}
	if !jsonValid(body) || !validWithin(part) {
		t.Fatal("a part of a body found valid not counted as valid")
	}
	rel()
	if validWithin(part) {
		t.Fatal("a part of a body let go counted as valid")
	}

	bad := append(bytes.Clone(body[:len(body)-1]), ',')
	brel := holdBodyScoped(bad, nil)
	if brel == nil {
		t.Fatal("broken body not held")
	}
	defer brel()
	if jsonValid(bad) {
		t.Fatal("a broken body valid")
	}
	at := bytes.Index(bad, []byte(`[{"text":"`))
	if validWithin(bad[at : at+len(part)]) {
		t.Fatal("a part of a body found invalid counted as valid")
	}
}
