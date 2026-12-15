package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// Check in all is a press for every vendor's accounts at once: the Usage
// page's (one checkin-account each, which the page leaves out itself), the
// TUI's c and `magpie accounts checkin` (through ForCheckinAll). The user
// can leave a vendor's check-in out of it, or one account (#9907,
// wxkwxk666 on X: 参与一键签到), in settings.CheckinAllOffBy and
// CheckinAllOff. The daily check-in, a vendor's own Check in now and one
// account's still check them in.

type checkinAllKey struct{}

// ForCheckinAll marks ctx as Check in all's: a check-in run under it
// leaves out what the user left out of Check in all.
func ForCheckinAll(ctx context.Context) context.Context {
	return context.WithValue(ctx, checkinAllKey{}, true)
}

// InCheckinAll says whether ctx is Check in all's (ForCheckinAll).
func InCheckinAll(ctx context.Context) bool {
	on, _ := ctx.Value(checkinAllKey{}).(bool)
	return on
}

// checkinAllOut is what a check-in run under ctx leaves out: whether the
// whole of vendor by, and the accounts by their file key; nil when ctx
// isn't Check in all's.
func checkinAllOut(ctx context.Context, by string) (all bool, keys map[string]bool) {
	if !InCheckinAll(ctx) {
		return false, nil
	}
	s := settings.Load()
	keys = map[string]bool{}
	for _, k := range s.CheckinAllOff {
		keys[k] = true
	}
	return slices.Contains(s.CheckinAllOffBy, settings.CheckinKey(by)), keys
}

// SetCheckinAll sets whether Check in all checks in vendor by's accounts:
// off leaves the vendor out whole, its accounts too; on takes it in, with
// skip (keys of its accounts) left out. Another vendor's accounts are left
// as they are.
func SetCheckinAll(by string, off bool, skip []string) error {
	mine := map[string]bool{}
	for _, a := range CheckinAccounts() {
		if a.By == strings.TrimSpace(by) {
			mine[a.Key] = true
		}
	}
	for _, k := range skip {
		mine[k] = true // an account not listed now (its sign-in being read) is still the press's
	}
	k := settings.CheckinKey(by)
	return settings.Edit(func(s *settings.Settings) error {
		keys := slices.DeleteFunc(slices.Clone(s.CheckinAllOff), func(x string) bool { return mine[x] })
		if !off {
			for _, x := range skip {
				if x != "" && !slices.Contains(keys, x) {
					keys = append(keys, x)
				}
			}
		}
		bys := slices.DeleteFunc(slices.Clone(s.CheckinAllOffBy), func(x string) bool { return x == k })
		if off {
			bys = append(bys, k)
		}
		if len(keys) == 0 {
			keys = nil
		}
		if len(bys) == 0 {
			bys = nil
		}
		s.CheckinAllOff, s.CheckinAllOffBy = keys, bys
		return nil
	})
}
