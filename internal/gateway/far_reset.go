package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/provider"
)

// A 429 whose wait is hours away (every account at its usage cap in
// magpie, a plan's 5h or weekly window spent, a vendor's quota passed on
// with its Retry-After) is an allowance used up, not a moment's rate. An
// agent told it as a plain 429 waits it out: Codex reads a 429 it has no
// type for as RetryLimit and sleeps the whole Retry-After before asking
// again (codex-rs core responses_retry.rs, protocol error.rs), so a
// Retry-After of 221106 left it on "Thinking" for days with no error and
// nothing in flight (@canlee886 on X). Claude Code and the Anthropic and
// OpenAI SDKs honour a Retry-After up to weeks; Gemini CLI retries a 429
// that carries no RetryInfo.
//
// Such a refusal is told in the words each client stops on, the turn
// ending at once with magpie's message:
//   - every protocol: X-Should-Retry: false, which the Anthropic and
//     OpenAI SDKs (Claude Code among them) read before the status;
//   - Responses: error type usage_limit_reached with resets_at, which
//     Codex never retries (api_bridge.rs), and magpie's words in
//     x-codex-promo-message, which Codex shows as "You've hit your usage
//     limit. <words>, or try again at <time>"; code insufficient_quota
//     when none is named, which OpenCode stops on;
//   - Chat: code insufficient_quota when none is named;
//   - Gemini: a google.rpc.RetryInfo with the wait, which Gemini CLI
//     ends the turn on past 300s (googleQuotaErrors.ts).
//
// Retry-After itself goes out as it was: a magpie in front of this one
// rests the account by it (retryAfterSaid), and RetryAfterCap still
// bounds it when set. A wait of farWait or less is a rate limit and is
// left whole, body and all.

// farWait is the longest wait a 429 is a rate limit for: Gemini CLI's
// MAX_RETRYABLE_DELAY_SECONDS, past which it stops too.
const farWait = 5 * time.Minute

// farBodyMost is the most of a far 429's body read to be said again;
// a longer one goes out as it was.
const farBodyMost = 64 << 10

// promoMost is the most of magpie's words put in x-codex-promo-message.
const promoMost = 600

// farReset is how long h's Retry-After (or retry-after-ms) says to wait,
// when that is past farWait.
func farReset(h http.Header, now time.Time) (time.Duration, bool) {
	var wait time.Duration
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			wait = time.Duration(n * float64(time.Second))
		} else if t, err := http.ParseTime(v); err == nil {
			wait = t.Sub(now)
		}
	} else if v := strings.TrimSpace(h.Get("Retry-After-Ms")); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			wait = time.Duration(n * float64(time.Millisecond))
		}
	}
	return wait, wait > farWait
}

// endTurnSaid is a far 429's body b said again for proto, with the
// headers h gains, so the client ends the turn rather than wait. A body
// that isn't an error object is given back as it was.
func endTurnSaid(proto provider.Protocol, h http.Header, b []byte, wait time.Duration, now time.Time) []byte {
	h.Set("X-Should-Retry", "false")
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var top map[string]any
	if dec.Decode(&top) != nil {
		return b
	}
	e, ok := top["error"].(map[string]any)
	if !ok {
		return b
	}
	secs := int64(wait.Seconds())
	switch proto {
	case provider.Anthropic:
		return b
	case provider.Gemini:
		details, _ := e["details"].([]any)
		for _, d := range details {
			if m, ok := d.(map[string]any); ok && m["@type"] == geminiRetryInfo {
				return b
			}
		}
		e["details"] = append(details, map[string]any{"@type": geminiRetryInfo, "retryDelay": strconv.FormatInt(secs, 10) + "s"})
	case provider.Responses:
		t, _ := e["type"].(string)
		for _, o := range codexOutTypes {
			if t == o {
				return b // the ChatGPT backend's own, as it said it
			}
		}
		e["type"] = "usage_limit_reached"
		e["resets_at"] = now.Add(wait).Unix()
		e["resets_in_seconds"] = secs
		// Codex reads plan_type and code as strings, and the whole
		// error as RetryLimit when one is anything else
		if _, ok := e["plan_type"].(string); !ok {
			delete(e, "plan_type")
		}
		quotaCode(e)
		if msg, _ := e["message"].(string); msg != "" && !hasCodexHeader(h) {
			if p := promoWords(msg); p != "" {
				h.Set("X-Codex-Promo-Message", p)
			}
		}
	default:
		quotaCode(e)
	}
	out, err := json.Marshal(top)
	if err != nil {
		return b
	}
	return append(out, '\n')
}

const geminiRetryInfo = "type.googleapis.com/google.rpc.RetryInfo"

// quotaCode names e's code insufficient_quota when it names none.
func quotaCode(e map[string]any) {
	if c, ok := e["code"].(string); !ok || c == "" {
		e["code"] = "insufficient_quota"
	}
}

// hasCodexHeader: h carries the ChatGPT backend's own x-codex-* headers,
// whose words Codex shows instead.
func hasCodexHeader(h http.Header) bool {
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "x-codex-") {
			return true
		}
	}
	return false
}

// promoWords is msg as a header value Codex reads (visible ASCII only,
// http.HeaderValue::to_str) and puts before ", or try again at …":
// dashes and quotes made plain, anything else outside ASCII dropped, the
// end's punctuation trimmed.
func promoWords(msg string) string {
	var sb strings.Builder
	space := false
	for _, r := range msg {
		switch r {
		case '—', '–', '−':
			r = '-'
		case '‘', '’':
			r = '\''
		case '“', '”':
			r = '"'
		case '…':
			sb.WriteString("...")
			space = false
			continue
		}
		if unicode.IsSpace(r) {
			if !space && sb.Len() > 0 {
				sb.WriteByte(' ')
			}
			space = true
			continue
		}
		if r < 0x21 || r > 0x7e {
			continue
		}
		space = false
		sb.WriteRune(r)
	}
	s := sb.String()
	if len(s) > promoMost {
		s = s[:promoMost]
		if i := strings.LastIndexByte(s, ' '); i > promoMost/2 {
			s = s[:i]
		}
	}
	return strings.TrimRight(s, " .,;:")
}
