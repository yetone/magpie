package provider

import (
	"strings"
	"time"
)

// ImageLane is the name of a ChatGPT account's image window (QuotaWindow.Lane).
// Drawing with gpt-image-2 counts against an allowance of its own, apart from
// Codex's 5-hour and weekly windows (#6160). /wham/usage has no image window
// (additional_rate_limits is null), but each reply of the images API tells
// it, a 200's too: x-codex-active-limit names the image limit and its
// window's headers say when it renews (#6412), which the gateway keeps
// (ImageHeard). A refusal, usage_limit_reached, rests the image model until
// the time it names, or that window's renewal (ImageRest). So the row says
// that time, never a share, as the share the headers tell stayed 0 on an
// account that had drawn. Before either tells it (no drawing on the account
// since magpie started) nothing can: Codex reads the same two, /wham/usage
// and the replies' headers (codex-rs backend-client
// rate_limit_snapshots_from_payload, codex-api parse_all_rate_limits). The
// card then has no image row at all, as a row that always said "Unknown"
// was noise (Yi_timeL on X).
const ImageLane = "images"

// ImageRest is, set by the gateway, when the image model of the ChatGPT
// account user (as its usage is read, Account.UsageAgent) is back, while the
// vendor's refusal keeps it resting; false when it is not.
var ImageRest func(agent, user string, now time.Time) (time.Time, bool)

// ImageHeard is, set by the gateway, the image window the ChatGPT account
// user's last reply of the images API told, while it has not renewed;
// false when none told one.
var ImageHeard func(agent, user string, now time.Time) (CodexLimit, bool)

// WithImageLane is qs with a row for the image allowance added to each
// ChatGPT account's card that was read, once a refusal or a reply's headers
// told it (ImageRest, ImageHeard): Text and Aside, so no share is told and
// routing never reads it, with ResetsAt the time it comes back. With
// nothing told the card has no image row. A card of another magpie is as
// it came; qs and its windows, which the caches share, are left as they
// were.
func WithImageLane(qs []SubscriptionQuota, now time.Time) []SubscriptionQuota {
	out := make([]SubscriptionQuota, len(qs))
	for i, q := range qs {
		out[i] = q
		if q.Provider != "codex" || q.From != "" || q.Error != "" || q.User == "" {
			continue
		}
		ws := make([]QuotaWindow, 0, len(q.Windows)+1)
		for _, w := range q.Windows {
			if w.Lane != ImageLane {
				ws = append(ws, w)
			}
		}
		w := QuotaWindow{Name: "Image generation", Lane: ImageLane, Text: true, Aside: true}
		if ImageHeard != nil {
			// the window the last drawing's reply told: its renewal, and
			// used up when it said so; "Available" while it was not
			if l, ok := ImageHeard("codex", strings.ToLower(q.User), now); ok {
				until := l.Resets
				w.Display, w.ResetsAt, w.ResetSecs = "Available", &until, int64(until.Sub(now)/time.Second)
				if l.Used >= 100 {
					w.Display = "Used up"
				}
			}
		}
		if ImageRest != nil {
			if until, ok := ImageRest("codex", strings.ToLower(q.User), now); ok {
				w.Display, w.ResetsAt, w.ResetSecs = "Used up", &until, int64(until.Sub(now)/time.Second)
			}
		}
		if w.Display != "" {
			ws = append(ws, w)
		}
		out[i].Windows = ws
	}
	return out
}
