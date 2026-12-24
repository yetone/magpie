package gateway

import (
	"fmt"
	"strings"
	"time"

	skybridge "github.com/yetone/magpie/internal/skydive/bridge"
	"github.com/yetone/magpie/internal/skydive/record"
)

// SkydiveRecord is what became of the sessions the gateway opened, for a
// report of a problem: package record says what is never in it. The account a
// session was on isn't either, only which of how many was asked.
var SkydiveRecord record.Log

// skydiveTried records how the n-th of all accounts answered an offer: a
// refusal only by its code, as its words may name the account.
func skydiveTried(n, all, status int, took time.Duration, err error) {
	if err != nil {
		SkydiveRecord.Add("gateway: account %d of %d gave no session after %d ms, HTTP %d", n, all, took.Milliseconds(), status)
		return
	}
	SkydiveRecord.Add("gateway: account %d of %d gave a session after %d ms", n, all, took.Milliseconds())
}

// skydiveRecorded records a session with by that is over, and what it did.
func skydiveRecorded(by string, proxied bool, st skybridge.Stats, did string) {
	s := fmt.Sprintf("gateway: a session with %s ended after %.1f s: %s", by, st.For.Seconds(), record.Plain(st.Why))
	if st.Opened > 0 {
		s += fmt.Sprintf("; open after %d ms", st.Opened.Milliseconds())
	}
	if !st.Client {
		s += "; its client sent nothing"
	} else {
		s += fmt.Sprintf("; %d KB out, %d KB of them sound and pictures; %d KB in, %d KB of them sound", st.Out>>10, st.MediaOut>>10, st.In>>10, st.MediaIn>>10)
	}
	if kind, at, ok := strings.Cut(st.Via, " "); ok {
		s += " over " + kind
		if i := strings.LastIndexByte(at, ':'); i >= 0 {
			s += ", port " + at[i+1:]
		}
		if proxied && kind == "tcp" {
			s += ", through a proxy"
		}
	}
	if st.FarError != "" {
		s += "; the last way that failed: " + record.Plain(st.FarError)
	}
	if did != "" && st.Client {
		s += "; " + did
	}
	SkydiveRecord.Add("%s", s)
}
