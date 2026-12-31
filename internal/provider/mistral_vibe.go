package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// A Vibe key's request is billed to the organization's vibe_budget only
// when it says it is Vibe's: Mistral's own Vibe CLI sends every
// completion with a top-level "metadata" whose call_source is "vibe_code"
// (mistralai/mistral-vibe: vibe/core/telemetry/types.py
// TelemetryRequestMetadata, ridden by the harness's
// vibe/adapters/mistral.py as chat.complete's metadata). Without it
// Mistral bills a Pro plan's Vibe key against the small api_budget, and
// once that is spent answers 402 "API budget exhausted."
// (billing_api_budget_exhausted, 2303) with the Vibe month unused (Fei on
// Discord, from 2026-11-25). A Studio key's requests go as they came: its
// spending is api_budget's.
const (
	mistralCallSource = "vibe_code"
	// mistralKindWait is how long a request waits for whoami to tell a
	// key's kind the first time it is used; mistralKindRetry how long a
	// key whoami couldn't place goes as it came before it is asked again.
	mistralKindWait  = 5 * time.Second
	mistralKindRetry = 10 * time.Minute
)

// mistralAsking: the whoami asks out by key hash, which every request of
// that key waits for, and when one failed.
var mistralAsking struct {
	sync.Mutex
	out    map[[32]byte]chan struct{}
	failed map[[32]byte]time.Time
}

// VibeAttributed is body as it goes to url with a Mistral Vibe key: a
// Chat completion's top-level metadata carries call_source "vibe_code",
// as Mistral's Vibe CLI sends it, beside whatever metadata the client or
// the user's extra body put there; a call_source already there is theirs
// and stays. Any other key, provider, path or body goes as it came, and
// so does a key whose kind whoami hasn't told: which budget a key spends
// is the key's, and a Studio key's request isn't made Vibe's on a guess.
func (p *Provider) VibeAttributed(ctx context.Context, url string, body []byte) []byte {
	if p.Account != nil || p.IsPlugin() || p.Key == "" || !(p.Preset == "mistral" || p.Host() == "api.mistral.ai") {
		return body
	}
	path, _, _ := strings.Cut(url, "?")
	if !strings.HasSuffix(path, "/chat/completions") {
		return body
	}
	// whoami is asked only for a key that goes to Mistral itself; a
	// Mistral provider at another address (a relay) is told by a kind
	// already known
	if !mistralVibeKey(ctx, p.Key, HostOf(url) == "api.mistral.ai") {
		return body
	}
	return withVibeSource(body)
}

// mistralVibeKey says whoami told key's kind as a Vibe key's ("chat"),
// asked as mistralKindOf asks it.
func mistralVibeKey(ctx context.Context, key string, ask bool) bool {
	return mistralKindOf(ctx, key, ask) == mistralChatKey
}

// mistralKindOf is the kind whoami told of key, "" while it is unknown. A
// kind not known yet is asked of whoami when ask is set, once for every
// request of the key that waits on it, for no longer than
// mistralKindWait or ctx; a failed ask is unknown, not a kind, and isn't
// asked again for mistralKindRetry.
func mistralKindOf(ctx context.Context, key string, ask bool) string {
	h := sha256.Sum256([]byte(key))
	known := func() string {
		if k, ok := mistralKeyKinds.Load(h); ok {
			return k.(string)
		}
		return ""
	}
	if _, ok := mistralKeyKinds.Load(h); ok || !ask {
		return known()
	}
	mistralAsking.Lock()
	if t, ok := mistralAsking.failed[h]; ok && time.Since(t) < mistralKindRetry {
		mistralAsking.Unlock()
		return ""
	}
	ch, ok := mistralAsking.out[h]
	if !ok {
		if mistralAsking.out == nil {
			mistralAsking.out = map[[32]byte]chan struct{}{}
			mistralAsking.failed = map[[32]byte]time.Time{}
		}
		ch = make(chan struct{})
		mistralAsking.out[h] = ch
		// the ask is the key's, not this request's: a request that goes
		// on without it leaves it to the next
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mistralKindWait)
		go func() {
			defer cancel()
			_, err := mistralKeyKind(actx, key)
			mistralAsking.Lock()
			delete(mistralAsking.out, h)
			if err != nil {
				mistralAsking.failed[h] = time.Now()
			} else {
				delete(mistralAsking.failed, h)
			}
			mistralAsking.Unlock()
			close(ch)
		}()
	}
	mistralAsking.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
	}
	return known()
}

// withVibeSource is a JSON object body with call_source "vibe_code" in
// its top-level metadata: a metadata object without one gets it written
// in ahead of its first member, a body without metadata (or with null)
// gets {"call_source":"vibe_code"}, and the rest of the body goes byte for
// byte. A call_source already there, a metadata that isn't an object, and
// a body that isn't a JSON object go as they came.
func withVibeSource(body []byte) []byte {
	if !jsonread.ValidBytes(body) {
		return body
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() {
		return body
	}
	const member = `"call_source":"` + mistralCallSource + `"`
	md := root.Get("metadata")
	switch {
	case !md.Exists():
		i := bytes.IndexByte(body, '{')
		return insertAfter(body, i, `"metadata":{`+member+`}`)
	case md.Type == gjson.Null && md.Index > 0:
		out := make([]byte, 0, len(body)+len(member)+2)
		out = append(out, body[:md.Index]...)
		out = append(out, "{"+member+"}"...)
		return append(out, body[md.Index+len(md.Raw):]...)
	case md.IsObject() && md.Index > 0:
		if md.Get("call_source").Exists() {
			return body
		}
		return insertAfter(body, md.Index, member)
	}
	return body
}

// insertAfter writes member into the object whose "{" is at body[i],
// ahead of its first member, with the comma it needs.
func insertAfter(body []byte, i int, member string) []byte {
	if i < 0 || i >= len(body) || body[i] != '{' {
		return body
	}
	rest := bytes.TrimLeft(body[i+1:], " \t\r\n")
	sep := ","
	if len(rest) == 0 || rest[0] == '}' {
		sep = ""
	}
	out := make([]byte, 0, len(body)+len(member)+1)
	out = append(out, body[:i+1]...)
	out = append(out, member+sep...)
	return append(out, body[i+1:]...)
}

// MistralKeyKindForTest has whoami's answer for key known as kind ("chat",
// "api"), and forgets it when restore is called.
func MistralKeyKindForTest(key, kind string) (restore func()) {
	h := sha256.Sum256([]byte(key))
	mistralKeyKinds.Store(h, kind)
	return func() { mistralKeyKinds.Delete(h) }
}
