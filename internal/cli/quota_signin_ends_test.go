package cli

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// `magpie quota` says a Claude account's sign-in end on its title, within
// a week of it or past it, as the app's row does (DIYgod on X).
func TestQuotaTitleSaysSignInEnds(t *testing.T) {
	at := func(d time.Duration) *time.Time { t := time.Now().Add(d); return &t }
	for _, c := range []struct {
		q    provider.Quota
		want string
	}{
		{provider.Quota{Provider: "claude", User: "a@x", SignInEnds: at(6*24*time.Hour + time.Hour)}, "claude · sign-in ends in 7 days · a@x"},
		{provider.Quota{Provider: "claude", User: "a@x", SignInEnds: at(time.Hour)}, "claude · sign-in ends in 1 day · a@x"},
		{provider.Quota{Provider: "claude", User: "a@x", SignInEnds: at(-time.Hour)}, "claude · sign-in ran out · a@x"},
		{provider.Quota{Provider: "claude", User: "a@x"}, "claude · a@x"},
		{provider.Quota{Provider: "claude", User: "a@x", Error: "signed out", SignInEnds: at(-time.Hour)}, "claude · a@x"},
	} {
		if got := quotaTitle(c.q); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
