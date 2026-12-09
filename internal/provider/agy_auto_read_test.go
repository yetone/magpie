package provider

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// agyAutoWorld is agyAskedWorldWho with agy 1.5.22 installed and an
// agy-cli that reads with `agy usage` (0.1.204): magpie reads the account
// agy is on by itself.
func agyAutoWorld(t *testing.T) (ctx context.Context, on, other string, reads, asked func() []string) {
	t.Helper()
	ctx, on, other, reads, asked = agyAskedWorldWho(t)
	agyPluginVersion = func(plugin.Provider) string { return agyCLIUsageCmdMin }
	setAgyVersion(t, agyUsageCmdMin)
	return
}

func setAgyVersion(t *testing.T, v string) {
	t.Helper()
	old := AgyVersion
	AgyVersion = func() string { return v }
	t.Cleanup(func() { AgyVersion = old })
}

// agyAutoAge moves every reading kept and every read magpie tried by
// itself d into the past, as if d went by.
func agyAutoAge(d time.Duration) {
	lastQuotas.Lock()
	for k, e := range lastQuotas.m {
		e.At = e.At.Add(-d)
		lastQuotas.m[k] = e
	}
	lastQuotas.Unlock()
	agyAuto.Lock()
	for k, at := range agyAuto.tried {
		agyAuto.tried[k] = at.Add(-d)
	}
	agyAuto.Unlock()
	subscriptionUsageCache.Lock()
	subscriptionUsageCache.data = nil
	subscriptionUsageCache.Unlock()
}

// agyCardOf is agy-cli's card of user among what fetchSubscriptionUsage
// answers.
func agyCardOf(t *testing.T, ctx context.Context, user string) SubscriptionQuota {
	t.Helper()
	var shown []SubscriptionQuota
	for _, q := range fetchSubscriptionUsage(ctx) {
		if q.Provider == PluginID(agyCLIID) && strings.EqualFold(q.User, user) {
			shown = append(shown, q)
		}
	}
	if len(shown) != 1 {
		t.Fatalf("agy-cli's card of %s: %+v", user, shown)
	}
	return shown[0]
}

// With agy 1.5.22's `agy usage` there, agy-cli's card reads the account
// agy is on by itself: once, as printOnly (agy's own /usage alone) and
// not as asked (agy renews no sign-in for it), and again only once
// agyAutoReadEvery has gone by. The other account, the account rows and
// a refresh of every card read nothing.
func TestAgyAutoReadsTheAccountAgyIsOn(t *testing.T) {
	ctx, on, other, reads, asked := agyAutoWorld(t)

	q := agyCardOf(t, ctx, on)
	if got := reads(); !slices.Equal(got, []string{on}) {
		t.Fatalf("the Usage page's look read %q, want one printOnly read of %s", got, on)
	}
	if got := asked(); !slices.Equal(got, []string{""}) {
		t.Fatalf("magpie's own read was asked as the user's: %q", got)
	}
	if q.Error != "" || q.Plan != "Antigravity Pro" || len(q.Windows) != 1 || q.ReadAt == nil {
		t.Fatalf("the card of the account agy is on: %+v", q)
	}

	for range 3 {
		agyCardOf(t, ctx, on)
		LoginUsageShown(ctx, agyCLIID)
		RefreshEach(ctx, []SubscriptionQuota{{Provider: PluginID(agyCLIID)}})
	}
	endReadsOut(t, "after the looks")
	if got := reads(); len(got) != 1 {
		t.Fatalf("read again within %s: %q", agyAutoReadEvery, got)
	}
	kept := agyCardOf(t, ctx, on)
	if kept.Error != "" || kept.AsOf == nil || len(kept.Windows) != 1 || kept.Windows[0].Used != 40 {
		t.Fatalf("between reads the card shows %+v, want the reading kept", kept)
	}
	if row := LoginUsageShown(ctx, agyCLIID)[on]; row.AsOf == nil || len(row.Windows) != 1 {
		t.Fatalf("the account row between reads: %+v", row)
	}
	if row := LoginUsageShown(ctx, agyCLIID)[other]; len(row.Windows) != 0 || row.Error != errAgyNotAsked.Error() {
		t.Fatalf("the account agy isn't on: %+v, want that it is read when refreshed (#8908)", row)
	}

	agyAutoAge(agyAutoReadEvery - time.Minute)
	agyCardOf(t, ctx, on)
	if got := reads(); len(got) != 1 {
		t.Fatalf("read again %s after: %q", agyAutoReadEvery-time.Minute, got)
	}
	agyAutoAge(time.Minute)
	if q := agyCardOf(t, ctx, on); q.ReadAt == nil || q.AsOf != nil {
		t.Fatalf("the reading %s after: %+v", agyAutoReadEvery, q)
	}
	if got := reads(); !slices.Equal(got, []string{on, on}) {
		t.Fatalf("%s after, read %q; want a second read of %s alone", agyAutoReadEvery, got, on)
	}
	if got := asked(); slices.ContainsFunc(got, func(s string) bool { return s != "" }) {
		t.Fatalf("magpie's own reads asked as the user's: %q", got)
	}
}

// Where `agy usage` isn't there, or agy-cli wouldn't read with it, or the
// user has allowances read only when asked, nothing reads agy's usage by
// itself, as before: an agy older than 1.5.22 or of no known version, an
// agy-cli older than 0.1.204, the Antigravity app's gateway on (agy-cli
// reads with `agy -p /usage --gemini_dir` there) or its file unreadable.
func TestAgyAutoReadOnlyWithUsageCmd(t *testing.T) {
	ctx, on, _, reads, _ := agyAutoWorld(t)
	home, _ := os.UserHomeDir()
	gw := filepath.Join(home, ".gemini", "config", "config.json")
	cases := []struct {
		name  string
		setup func(t *testing.T)
	}{
		{"agy 1.5.21", func(t *testing.T) { setAgyVersion(t, "1.5.21") }},
		{"agy's version unknown", func(t *testing.T) { setAgyVersion(t, "") }},
		{"agy's version unreadable", func(t *testing.T) { setAgyVersion(t, "agy") }},
		{"no agy version hook", func(t *testing.T) {
			old := AgyVersion
			AgyVersion = nil
			t.Cleanup(func() { AgyVersion = old })
		}},
		{"agy-cli 0.1.203", func(t *testing.T) {
			agyPluginVersion = func(plugin.Provider) string { return "0.1.203" }
			t.Cleanup(func() { agyPluginVersion = func(plugin.Provider) string { return agyCLIUsageCmdMin } })
		}},
		{"the app's gateway on", func(t *testing.T) { writeGW(t, gw, `{"gateway":{"enabled":true,"url":"http://x"}}`) }},
		{"the app's config unreadable", func(t *testing.T) { writeGW(t, gw, `{"gateway":`) }},
		{"allowances read when asked", func(t *testing.T) {
			setQuotaReads(t, "asked")
			t.Cleanup(func() { setQuotaReads(t, "") })
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.setup(t)
			q := agyCardOf(t, ctx, on)
			if got := reads(); len(got) != 0 {
				t.Fatalf("read %q", got)
			}
			if q.Error != errAgyNotAsked.Error() {
				t.Fatalf("the card: %+v, want it saying it is read when asked", q)
			}
		})
	}
	writeGW(t, gw, `{"gateway":{"enabled":false}}`)
	agyCardOf(t, ctx, on)
	if got := reads(); !slices.Equal(got, []string{on}) {
		t.Fatalf("with the app's gateway off, read %q", got)
	}
	if agyReadsItself(ctx, agyCLIPluginOrFail(t), Login{User: on, Lapsed: "refused"}) {
		t.Fatal("a sign-in Google refused is read by magpie itself: only the user's refresh can renew it")
	}
}

func writeGW(t *testing.T, path, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
}

// A read of magpie's own that fails is unknown, never an empty quota:
// with a reading kept, it stands, as of when it was read, with why this
// one failed; with none, the card says the failure. Either is shown till
// the next read is due, which isn't made sooner. A refresh the user asks
// for counts as the last read.
func TestAgyAutoReadFailureIsUnknown(t *testing.T) {
	ctx, on, _, reads, _ := agyAutoWorld(t)
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })

	// agy-cli couldn't read agy's answer
	agyFakeReply.Store(func(w http.ResponseWriter) {
		w.Write([]byte(`{"error":"agy's usage answer couldn't be read"}`))
	})
	q := agyCardOf(t, ctx, on)
	if q.Error == "" || len(q.Windows) != 0 {
		t.Fatalf("a failed first read: %+v, want its error", q)
	}
	again := agyCardOf(t, ctx, on)
	if got := reads(); len(got) != 1 {
		t.Fatalf("a failed read was made again at once: %q", got)
	}
	if again.Error != q.Error {
		t.Fatalf("the card after a failed read: %+v, want its error %q", again, q.Error)
	}

	agyFakeReply.Store((func(http.ResponseWriter))(nil))
	agyAutoAge(agyAutoReadEvery)
	if q := agyCardOf(t, ctx, on); q.Error != "" || len(q.Windows) != 1 {
		t.Fatalf("the read after: %+v", q)
	}

	// agy-cli's reason for no reading (its parse or read failed), in
	// passing: the kept reading stands
	agyFakeReply.Store(func(w http.ResponseWriter) {
		w.Write([]byte(`{"error":"agy's own usage read didn't finish in 20s: timed out"}`))
	})
	agyAutoAge(agyAutoReadEvery)
	for i := range 2 {
		q := agyCardOf(t, ctx, on)
		if q.Error != "" || q.AsOf == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 || !strings.Contains(q.ReadError, "timed out") {
			t.Fatalf("look %d after a read that failed in passing: %+v, want the reading kept with why", i, q)
		}
	}
	if got := reads(); len(got) != 3 {
		t.Fatalf("reads %q, want three", got)
	}
	if row := LoginUsageShown(ctx, agyCLIID)[on]; !strings.Contains(row.ReadError, "timed out") || len(row.Windows) != 1 {
		t.Fatalf("the account row after a read that failed: %+v", row)
	}

	// the user's refresh is the last read: magpie's own waits after it
	agyFakeReply.Store((func(http.ResponseWriter))(nil))
	agyAutoAge(agyAutoReadEvery)
	RefreshUsage(ctx, PluginID(agyCLIID), "")
	if got := reads(); len(got) != 4 {
		t.Fatalf("the refresh read %q", got)
	}
	subscriptionUsageCache.Lock()
	subscriptionUsageCache.data = nil
	subscriptionUsageCache.Unlock()
	if q := agyCardOf(t, ctx, on); q.ReadError != "" || len(q.Windows) != 1 {
		t.Fatalf("after the refresh: %+v", q)
	}
	if got := reads(); len(got) != 4 {
		t.Fatalf("magpie read again right after the user's refresh: %q", got)
	}

	// Google refused the sign-in: only the user's refresh, which lets agy
	// renew it, reads it again
	agyFakeReply.Store(func(w http.ResponseWriter) { w.WriteHeader(http.StatusUnauthorized) })
	agyAutoAge(agyAutoReadEvery)
	if q := agyCardOf(t, ctx, on); q.Error == "" && q.ReadError == "" {
		t.Fatalf("a read refused: %+v", q)
	}
	agyAutoAge(agyAutoReadEvery)
	agyCardOf(t, ctx, on)
	if got := reads(); len(got) != 5 {
		t.Fatalf("an account whose sign-in was refused was read again by magpie itself: %q", got)
	}
}

// A `magpie quota` run anew, with nothing read in its own process yet,
// that stops waiting while agy-cli's read of the account agy is on is
// still under way shows the reading kept, saying it is still being read.
// It had every account's card gone, and the CLI then called agy-cli a key
// with no balance endpoint (#9061, shrekcg: one account flipped between
// four windows and none on calls two seconds apart).
func TestQuotaReportKeepsCardsWhileStillReading(t *testing.T) {
	ctx, on, _, reads, _ := agyAutoWorld(t)
	if q := agyCardOf(t, ctx, on); len(q.Windows) != 1 || q.Error != "" {
		t.Fatalf("the first read: %+v", q)
	}
	endReadsOut(t, "after the first read")

	// agy's next read doesn't answer till the test lets it
	entered, release := make(chan struct{}), make(chan struct{})
	var in, out sync.Once
	letGo := func() { out.Do(func() { close(release) }) }
	t.Cleanup(func() {
		letGo()
		endReadsOut(t, "after agy answered")
		agyFakeReply.Store((func(http.ResponseWriter))(nil))
	})
	agyFakeReply.Store(func(w http.ResponseWriter) {
		in.Do(func() { close(entered) })
		<-release
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	// a process that has read nothing yet, its read of agy due
	agyAutoAge(agyAutoReadEvery + time.Minute)
	subscriptionUsageCache.Lock()
	subscriptionUsageCache.at = time.Time{}
	subscriptionUsageCache.Unlock()

	asked, stop := context.WithCancel(Asked(ctx))
	defer stop()
	go func() {
		select {
		case <-entered:
		case <-asked.Done():
		}
		stop() // the caller's wait runs out while agy reads
	}()
	var card []Quota
	for _, q := range QuotaReport(asked, time.Now()) {
		if q.Provider == PluginID(agyCLIID) && strings.EqualFold(q.User, on) {
			card = append(card, q)
		}
	}
	select {
	case <-entered:
	default:
		t.Fatal("agy's usage wasn't being read when the caller stopped waiting")
	}
	if len(card) != 1 {
		t.Fatalf("agy-cli's card while agy is still read: %+v, want the reading kept", card)
	}
	q := card[0]
	if q.Kind != "subscription" || q.AsOf == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 || q.ReadError != errStillReading {
		t.Fatalf("agy-cli's card while agy is still read: %+v, want the reading kept, saying so", q)
	}
	if got := reads(); len(got) != 2 {
		t.Fatalf("reads %q, want the first and the one still under way", got)
	}
	// what the status line and other magpies are given, nothing read yet
	// in this process, keeps it too
	card = nil
	for _, q := range KeptQuotaReport(time.Now()) {
		if q.Provider == PluginID(agyCLIID) && strings.EqualFold(q.User, on) {
			card = append(card, q)
		}
	}
	if len(card) != 1 || card[0].Kind != "subscription" || len(card[0].Windows) != 1 || card[0].Windows[0].Used != 40 {
		t.Fatalf("agy-cli's card kept while agy is still read: %+v", card)
	}
}

// An agy-cli that declares usageCmdOnly checks the agy it actually runs
// (its own copy in magpie-agy-cli, off PATH, included), so magpie asks it
// by itself even when AgyVersion is unknown, as in the Docker image
// (#9577): printOnly and usageCmdOnly, not asked. The Antigravity app's
// gateway on still keeps magpie from asking.
func TestAgyAutoReadPluginJudgesUsageCmd(t *testing.T) {
	t.Setenv("FAKE_USAGE_CMD_ONLY", "1")
	ctx, on, _, reads, asked, usageCmdOnly := agyAskedWorldHow(t)
	agyPluginVersion = func(plugin.Provider) string { return agyCLIUsageCmdMin }
	setAgyVersion(t, "")
	// the host carries the auth hook's declaration to the provider
	if !agyPluginJudgesUsage(agyCLIPluginOrFail(t)) {
		t.Fatal("agy-cli's usageCmdOnly declaration didn't reach the provider")
	}

	home, _ := os.UserHomeDir()
	gw := filepath.Join(home, ".gemini", "config", "config.json")
	writeGW(t, gw, `{"gateway":{"enabled":true,"url":"http://127.0.0.1:3425"}}`)
	if q := agyCardOf(t, ctx, on); q.Error != errAgyNotAsked.Error() || len(reads()) != 0 {
		t.Fatalf("with the app's gateway on: card %+v, reads %q", q, reads())
	}
	os.Remove(gw)

	q := agyCardOf(t, ctx, on)
	if q.Error != "" || q.Plan != "Antigravity Pro" || len(q.Windows) != 1 || q.ReadAt == nil {
		t.Fatalf("card with AgyVersion empty: %+v", q)
	}
	if !slices.Equal(reads(), []string{on}) || !slices.Equal(usageCmdOnly(), []string{on}) || !slices.Equal(asked(), []string{""}) {
		t.Fatalf("options sent: printOnly=%q usageCmdOnly=%q asked=%q", reads(), usageCmdOnly(), asked())
	}

	// Nil AgyVersion hook too.
	old := AgyVersion
	AgyVersion = nil
	t.Cleanup(func() { AgyVersion = old })
	agyAutoAge(agyAutoReadEvery)
	if q := agyCardOf(t, ctx, on); q.Error != "" || q.ReadAt == nil {
		t.Fatalf("card with AgyVersion nil: %+v", q)
	}
	if !slices.Equal(usageCmdOnly(), []string{on, on}) || !slices.Equal(asked(), []string{"", ""}) {
		t.Fatalf("second auto-read options: usageCmdOnly=%q asked=%q", usageCmdOnly(), asked())
	}
}

// When agy-cli answers NotRead (the agy it runs has no `agy usage`, or none
// is installed), magpie keeps whatever reading was saved before (quotas.json
// untouched), shows neither Error nor ReadError on it, waits
// agyAutoReadEvery before asking again by itself, and leaves manual refresh
// free to read at once.
func TestAgyAutoReadPluginNotReadKeepsReadingAndWaits(t *testing.T) {
	t.Setenv("FAKE_USAGE_CMD_ONLY", "1")
	ctx, on, _, reads, asked, usageCmdOnly := agyAskedWorldHow(t)
	agyPluginVersion = func(plugin.Provider) string { return agyCLIUsageCmdMin }
	setAgyVersion(t, "")
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })

	// 1. Fresh account with no saved reading yet: NotRead leaves no
	// quotas.json and shows errAgyNotAsked, waiting 10m before trying again.
	agyFakeReply.Store(func(w http.ResponseWriter) {
		w.Write([]byte(`{"notRead":true,"windows":[]}`))
	})
	q0 := agyCardOf(t, ctx, on)
	if q0.Error != errAgyNotAsked.Error() || q0.ReadError != "" {
		t.Fatalf("fresh account NotRead card: %+v, want errAgyNotAsked", q0)
	}
	if _, err := os.Stat(lastQuotasPath()); !os.IsNotExist(err) {
		t.Fatalf("NotRead wrote quotas.json: %v", err)
	}
	if !slices.Equal(usageCmdOnly(), []string{on}) {
		t.Fatalf("first auto-read usageCmdOnly=%q", usageCmdOnly())
	}
	agyAutoAge(agyAutoReadEvery - time.Minute)
	agyCardOf(t, ctx, on)
	LoginUsageShown(ctx, agyCLIID)
	if len(usageCmdOnly()) != 1 {
		t.Fatalf("asked again before %s: usageCmdOnly=%q", agyAutoReadEvery, usageCmdOnly())
	}

	// 2. Account has a saved reading (40%): NotRead keeps quotas.json
	// byte-for-byte, shows neither Error nor ReadError, and waits 10m.
	agyFakeReply.Store((func(http.ResponseWriter))(nil))
	agyAutoAge(time.Minute)
	if q := agyCardOf(t, ctx, on); q.Error != "" || len(q.Windows) != 1 || q.Windows[0].Used != 40 {
		t.Fatalf("saved reading: %+v", q)
	}
	keptBytes, err := os.ReadFile(lastQuotasPath())
	if err != nil || len(keptBytes) == 0 {
		t.Fatalf("read quotas.json: %v", err)
	}

	cacheKey := "plugin:" + agyCLIID + "/" + strings.ToLower(on)
	loginUsageCache.Lock()
	if loginUsageCache.m == nil {
		loginUsageCache.m = map[string]loginUsageEntry{}
	}
	loginUsageCache.m[cacheKey] = loginUsageEntry{at: time.Now()}
	loginUsageCache.Unlock()

	agyFakeReply.Store(func(w http.ResponseWriter) {
		w.Write([]byte(`{"notRead":true,"windows":[]}`))
	})
	agyAutoAge(agyAutoReadEvery)
	q := agyCardOf(t, ctx, on)
	if q.Error != "" || q.ReadError != "" || q.AsOf == nil || len(q.Windows) != 1 || q.Windows[0].Used != 40 {
		t.Fatalf("card after NotRead over saved reading: %+v", q)
	}
	loginUsageCache.Lock()
	cachedAt := loginUsageCache.m[cacheKey].at
	loginUsageCache.Unlock()
	if cachedAt.IsZero() {
		t.Fatal("NotRead cleared loginUsageCache entry")
	}
	afterBytes, err := os.ReadFile(lastQuotasPath())
	if err != nil || string(afterBytes) != string(keptBytes) {
		t.Fatalf("NotRead modified quotas.json:\ngot:  %s\nwant: %s", afterBytes, keptBytes)
	}
	if got := usageCmdOnly(); len(got) != 3 {
		t.Fatalf("usageCmdOnly calls so far = %q, want 3", got)
	}

	// Within 9 minutes, looking at the card and account rows triggers no auto-read.
	agyAutoAge(agyAutoReadEvery - time.Minute)
	for range 3 {
		if look := agyCardOf(t, ctx, on); look.Error != "" || look.ReadError != "" || len(look.Windows) != 1 || look.Windows[0].Used != 40 {
			t.Fatalf("card between tries: %+v", look)
		}
		if row := LoginUsageShown(ctx, agyCLIID)[on]; row.Error != "" || row.ReadError != "" || len(row.Windows) != 1 || row.Windows[0].Used != 40 {
			t.Fatalf("row between tries: %+v", row)
		}
	}
	if got := usageCmdOnly(); len(got) != 3 {
		t.Fatalf("auto-read fired within 9m: usageCmdOnly=%q", got)
	}

	// After the 10th minute, auto-read tries again with usageCmdOnly.
	agyAutoAge(time.Minute)
	if look := agyCardOf(t, ctx, on); look.Error != "" || look.ReadError != "" || len(look.Windows) != 1 || look.Windows[0].Used != 40 {
		t.Fatalf("card at 10m retry: %+v", look)
	}
	if got := usageCmdOnly(); len(got) != 4 || got[3] != on {
		t.Fatalf("10m retry usageCmdOnly=%q, want 4th call for %s", got, on)
	}
	if len(reads()) != 4 || slices.ContainsFunc(asked(), func(s string) bool { return s != "" }) {
		t.Fatalf("auto-reads had unexpected asked=%q reads=%q", asked(), reads())
	}

	// Manual refresh right after NotRead runs at once with printOnly + asked
	// and no usageCmdOnly.
	agyFakeReply.Store((func(http.ResponseWriter))(nil))
	RefreshUsage(ctx, PluginID(agyCLIID), "")
	if len(reads()) != 5 || reads()[4] != on || asked()[4] != on || usageCmdOnly()[4] != "" {
		t.Fatalf("manual refresh after NotRead: printOnly=%q asked=%q usageCmdOnly=%q", reads(), asked(), usageCmdOnly())
	}
}

// An agy-cli that doesn't declare usageCmdOnly, of any version, still
// goes by AgyVersion: nothing is asked when AgyVersion is unknown, and
// when AgyVersion is 1.5.22 or later the read goes out with printOnly
// alone (no usageCmdOnly). Such an agy-cli would take a usageCmdOnly read
// for a printOnly one and run `agy -p /usage` on an agy before 1.5.22.
func TestAgyAutoReadUndeclaredPluginStillUsesAgyVersion(t *testing.T) {
	ctx, on, _, reads, asked, usageCmdOnly := agyAskedWorldHow(t)
	agyPluginVersion = func(plugin.Provider) string { return "0.1.999" }
	if agyPluginJudgesUsage(agyCLIPluginOrFail(t)) {
		t.Fatal("an agy-cli that doesn't declare usageCmdOnly counts as judging")
	}

	setAgyVersion(t, "")
	if q := agyCardOf(t, ctx, on); q.Error != errAgyNotAsked.Error() || len(reads()) != 0 {
		t.Fatalf("old agy-cli with unknown AgyVersion: card %+v, reads %q", q, reads())
	}

	setAgyVersion(t, "1.5.27")
	q := agyCardOf(t, ctx, on)
	if q.Error != "" || len(q.Windows) != 1 {
		t.Fatalf("old agy-cli with AgyVersion 1.5.27: %+v", q)
	}
	if !slices.Equal(reads(), []string{on}) || !slices.Equal(asked(), []string{""}) || !slices.Equal(usageCmdOnly(), []string{""}) {
		t.Fatalf("old agy-cli options: printOnly=%q asked=%q usageCmdOnly=%q", reads(), asked(), usageCmdOnly())
	}
}

// Neither Switch automatically nor a refresh the user asked for sends
// usageCmdOnly, even to an agy-cli that declares it.
func TestAgySwitchAndManualRefreshOmitUsageCmdOnly(t *testing.T) {
	t.Setenv("FAKE_USAGE_CMD_ONLY", "1")
	ctx, on, other, reads, asked, usageCmdOnly := agyAskedWorldHow(t)
	agyPluginVersion = func(plugin.Provider) string { return agyCLIUsageCmdMin }
	setAgyVersion(t, "")

	// Switch automatically: printOnly, neither asked nor usageCmdOnly.
	u := someLoginUsage(agySwitchReading(ctx), agyCLIID, on, other)
	for _, user := range []string{on, other} {
		if q := u[user]; q.Error != "" || len(q.Windows) != 1 {
			t.Fatalf("Switch automatically %s: %+v", user, q)
		}
	}
	if len(reads()) != 2 || slices.Contains(reads(), "") || !slices.Equal(asked(), []string{"", ""}) || !slices.Equal(usageCmdOnly(), []string{"", ""}) {
		t.Fatalf("Switch automatically options: printOnly=%q asked=%q usageCmdOnly=%q", reads(), asked(), usageCmdOnly())
	}

	// User's card refresh and CLI refresh: printOnly + asked, no usageCmdOnly.
	RefreshUsage(ctx, PluginID(agyCLIID), "")
	RefreshReport(ctx, PluginID(agyCLIID), "", time.Now())
	if len(reads()) != 4 || !slices.Equal(asked()[2:], []string{on, on}) || !slices.Equal(usageCmdOnly()[2:], []string{"", ""}) {
		t.Fatalf("manual refresh options: printOnly=%q asked=%q usageCmdOnly=%q", reads(), asked(), usageCmdOnly())
	}
}
