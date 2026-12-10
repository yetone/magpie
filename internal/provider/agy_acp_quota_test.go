package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// Lines agy 1.5.21's ACP server logged against a stand-in for Google that
// answered its quota refusal (probe of 12-01): the account it signed in
// as, a prompt, the turn's refusal, and the title it then failed to make.
const (
	agyProbeAuth   = "I1201 16:11:07.168665      15 server_oauth.go:221] applyAuthResult: email=a@probe.test, authMethod=consumer, quotaProject="
	agyProbePrompt = "I1201 16:11:07.411309     267 server.go:230] ACP Request received: session/prompt"
	agyProbeQuota  = "E1201 16:11:07.474350     253 errorreport.go:282] agent executor error: generating and executing: transport error (ResourceExhausted, HTTP 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 95h50m36s.: RESOURCE_EXHAUSTED (code 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 95h50m36s."
	agyProbeTitle  = "E1201 16:11:09.955069     251 errorreport.go:282] conversation title generation for fcccb912-f1ba-4a77-80eb-a5e0c7191378: transport error (ResourceExhausted, HTTP 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 95h50m36s.: RESOURCE_EXHAUSTED (code 429): Individual quota reached."
)

func TestAgyAcpLogRead(t *testing.T) {
	now := time.Date(2026, 12, 1, 16, 12, 0, 0, time.Local)
	at := time.Date(2026, 12, 1, 16, 11, 7, 474350000, time.Local)
	var l agyAcpLog
	l.read([]byte(strings.Join([]string{agyProbeAuth, agyProbePrompt, agyProbeQuota, agyProbeTitle}, "\n")), now)
	if l.as != "a@probe.test" || l.quotaA != "a@probe.test" || l.kind != "individual" || !l.quota.Equal(at) || l.turn {
		t.Fatalf("read %+v", l)
	}
	if want := at.Add(95*time.Hour + 50*time.Minute + 36*time.Second); !l.until.Equal(want) {
		t.Fatalf("until %v, want %v", l.until, want)
	}
	l.read([]byte(agyProbePrompt), now)
	if !l.turn {
		t.Fatal("a prompt after the refusal isn't a turn")
	}

	for name, line := range map[string]string{
		"the title alone": agyProbeTitle,
		"a bare refusal":  "E1201 16:11:07.474350     253 errorreport.go:282] agent executor error: generating and executing: transport error (ResourceExhausted, HTTP 429): Resource has been exhausted (e.g. check quota).",
		"no time":         "agent executor error: transport error (ResourceExhausted, HTTP 429): Individual quota reached.",
	} {
		var l agyAcpLog
		l.read([]byte(agyProbeAuth+"\n"+line), now)
		if !l.quota.IsZero() {
			t.Errorf("%s counted as a quota refusal: %+v", name, l)
		}
	}

	var tp agyAcpLog
	tp.read([]byte("E1201 16:11:07.474350     253 errorreport.go:282] agent executor error: generating and executing: transport error (ResourceExhausted, HTTP 429): Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 3h22m19s.: RESOURCE_EXHAUSTED (code 429)"), now)
	if tp.kind != "third-party" || !tp.until.Equal(at.Add(3*time.Hour+22*time.Minute+19*time.Second)) {
		t.Fatalf("third-party read %+v", tp)
	}

	// written on Dec 31, read on Jan 1
	if got, _ := agyGlogAt("E1231 23:59:59.000000 1 x.go:1] y", time.Date(2027, 1, 1, 0, 0, 5, 0, time.Local)); got.Year() != 2026 {
		t.Fatalf("a line of last year read as %v", got)
	}
}

func TestAgyQuotaPools(t *testing.T) {
	soon := time.Now().Add(time.Hour)
	q := SubscriptionQuota{Windows: []QuotaWindow{
		agyPoolWindow("Gemini Models", 40, soon), agyPoolWindow("Gemini 4 Argon", 90, soon), agyPoolWindow("Claude and GPT Models", 10, soon),
	}}
	if got := agyQuotaPools(q, "individual"); !slices.Equal(got, []string{"Gemini 4 Argon"}) {
		t.Fatalf("individual: %v", got)
	}
	if got := agyQuotaPools(q, "third-party"); !slices.Equal(got, []string{"Claude and GPT Models"}) {
		t.Fatalf("third-party: %v", got)
	}
	if got := agyQuotaPools(SubscriptionQuota{}, "individual"); got != nil {
		t.Fatalf("no pools: %v", got)
	}
}

// acpQuotaLog writes pid's ACP server log as agy writes it: signed in as
// as, a prompt, then each of lines, each line's time at ago.
func acpQuotaLog(t *testing.T, pid int, as string, ago time.Duration, lines ...string) {
	t.Helper()
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "log")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stamp := func(sev string, d time.Duration) string {
		return sev + time.Now().Add(-d).Format("0102 15:04:05.000000")
	}
	text := fmt.Sprintf("%s %7d server_oauth.go:221] applyAuthResult: email=%s, authMethod=consumer, quotaProject=\n", stamp("I", ago+time.Minute), 15, as)
	text += fmt.Sprintf("%s %7d server.go:230] ACP Request received: session/prompt\n", stamp("I", ago+time.Second), 267)
	for _, l := range lines {
		text += fmt.Sprintf("%s %7d errorreport.go:282] %s\n", stamp("E", ago), 253, l)
	}
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("acp-server-20261201_161324-%d.log", pid)), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

const agyQuotaWords = "agent executor error: generating and executing: transport error (ResourceExhausted, HTTP 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 95h50m36s.: RESOURCE_EXHAUSTED (code 429): Individual quota reached."

// Orca's agy refused a turn on the account's quota, which the reading of
// its usage doesn't show yet: magpie switched only at the next look that
// read it spent, after its quiet window (#8384, #8429). The refusal is
// the account spent, and the turn over: the ACP server is ended, and agy
// switched, at once.
func TestAgySwitchesOnAcpQuotaRefusal(t *testing.T) {
	for _, c := range []struct {
		name     string
		as       string
		line     string
		prompted bool // a prompt since the refusal
		switched bool // a switch since the refusal
		want     string
		waiting  bool
	}{
		{name: "refused", as: "a@x.com", line: agyQuotaWords, want: "b@x.com"},
		{name: "prompted since", as: "a@x.com", line: agyQuotaWords, prompted: true, waiting: true},
		{name: "before the last switch", as: "a@x.com", line: agyQuotaWords, switched: true},
		{name: "another account", as: "c@x.com", line: agyQuotaWords},
		{name: "a bare refusal", as: "a@x.com", line: "agent executor error: generating and executing: transport error (ResourceExhausted, HTTP 429): Resource has been exhausted (e.g. check quota)."},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := agyWorld(t, true)
			if err := SetAutoSwitch(agyCLIID, true); err != nil {
				t.Fatal(err)
			}
			soon := time.Now().Add(time.Hour)
			agyUsage(t, map[string]SubscriptionQuota{
				"a@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini Models", 10, soon)}},
				"b@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini Models", 0, soon)}},
			})
			o := orca(t, proc.Kin{PID: 4100, PPID: 900, Args: orcaAcp})
			acpQuotaLog(t, 4100, c.as, 3*time.Second, c.line)
			acpTurn(t, time.Now().Add(-2*time.Second)) // the refused turn
			if c.prompted {
				home, _ := os.UserHomeDir()
				f, err := os.OpenFile(filepath.Join(home, ".gemini", "antigravity-cli", "log", "acp-server-20261201_161324-4100.log"), os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(f, "I%s %7d server.go:230] ACP Request received: session/prompt\n", time.Now().Format("0102 15:04:05.000000"), 300)
				f.Close()
				acpTurn(t, time.Now())
			}
			if c.switched {
				if err := writePrivateQuiet(agySwitchedPath(), []byte(time.Now().UTC().Format(time.RFC3339Nano))); err != nil {
					t.Fatal(err)
				}
			}
			to, waiting, err := SwitchAgyWhenSpent(context.Background())
			if err != nil || to != c.want || waiting != c.waiting {
				t.Fatalf("SwitchAgyWhenSpent = %q, %v, %v; want %q, %v", to, waiting, err, c.want, c.waiting)
			}
			if c.want != "" {
				if got := o.endedPIDs(); !slices.Equal(got, []int{4100}) || agyFirst(t) != c.want || len(w.kr.writes) == 0 {
					t.Fatalf("ended %v, first %q, %d writes", got, agyFirst(t), len(w.kr.writes))
				}
			} else if got := o.endedPIDs(); len(got) > 0 || len(w.kr.writes) > 0 {
				t.Fatalf("ended %v, %d writes", got, len(w.kr.writes))
			}
		})
	}
}

// The gateway's loop looks at agy's ACP logs every agyWaitEvery: a
// refusal logged between two full looks brings the switch then, not
// loginSwitchEvery later.
func TestAgyLoopSwitchesOnAcpQuotaRefusal(t *testing.T) {
	agyWorld(t, true)
	if err := SetAutoSwitch(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Hour)
	asked := agyUsage(t, map[string]SubscriptionQuota{
		"a@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini Models", 10, soon)}},
		"b@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini Models", 0, soon)}},
	})
	o := orca(t, proc.Kin{PID: 4100, PPID: 900, Args: orcaAcp})
	acpLog(t, 4100)
	oldFirst, oldWait := firstSignInLook, agyWaitEvery
	firstSignInLook, agyWaitEvery = time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { firstSignInLook, agyWaitEvery = oldFirst, oldWait })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); KeepAgyOnAnAccountWithRoom(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	// the first full look, with room: no switch
	for deadline := time.Now().Add(10 * time.Second); asked.count() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the loop made no first look")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if agyFirst(t) != "a@x.com" {
		t.Fatalf("switched with room left: first %q", agyFirst(t))
	}
	acpQuotaLog(t, 4100, "a@x.com", 0, agyQuotaWords)
	for deadline := time.Now().Add(10 * time.Second); agyFirst(t) != "b@x.com"; {
		if time.Now().After(deadline) {
			t.Fatalf("no switch after the refusal: first %q, ended %v", agyFirst(t), o.endedPIDs())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
