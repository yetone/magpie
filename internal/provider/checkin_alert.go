package provider

// Check-in alerts (Jhon xin on X): a notification when an account's daily
// check-in keeps failing. magpie checks in by itself, so a failure showed
// only on the Usage page, seen by opening it. It is told once magpie's own
// tries haven't helped, and once until a check-in of that account has
// worked; what was told is kept in a file, so a restart doesn't tell it
// again.
//
// The check-ins are made by whichever magpie serves the gateway and the
// notifications by the app, so the app looks at the check-in files, as it
// looks at the accounts for the sign-in alerts (WatchSignIns).

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// CheckinAlert is an account whose check-in the user is told of.
type CheckinAlert struct {
	Provider string // the provider's id, whose card a click opens
	Name     string // the provider as its card names it
	User     string // the account as its card is kept by, "" for a card with none; never in a text
	Account  string // the account as a text names it (checkinAccount), "" for a provider's only one
	Outcome  string // CheckinFailed, CheckinCaptcha, CheckinOwnApp or CheckinActionRequired
	Plugin   bool   // a plugin's check-in, whose reason says what to do
	Reason   string // the vendor's words, fit to leave this computer (checkinReason); "" for none
	num      string // a WorkBuddy account's sign-in number (workBuddyNumber), for the log alone
}

// logged is the alert as magpie's log says it: the provider, and a WorkBuddy
// account by its sign-in number, never by a name, which can be the user's
// phone number (SignInAlert.logged).
func (a CheckinAlert) logged() string {
	who := ""
	if a.num != "" {
		who = " sign-in " + a.num
	}
	return "check-in alert: " + a.Outcome + " " + a.Name + who
}

// checkinTellAfter is how many of magpie's own asks in a row have to be
// answered with a failure before it is told: the first and the two tries
// after it, about an hour (wbCheckinRetry). One failure is often gone by the
// next try.
const checkinTellAfter = 3

// failsAfter is r's Fails, r coming after prev. An answer no try of
// magpie's changes counts as all of them at once: one the user has to act
// on, and a failure its plugin holds past the day's end (heldUntil). One
// that never reached the vendor adds nothing, nor does a press (soon),
// which showed its answer to the user who made it.
func (r WorkBuddyCheckin) failsAfter(prev WorkBuddyCheckin, soon bool) int {
	last := false
	switch r.Outcome {
	case CheckinCaptcha, CheckinOwnApp, CheckinActionRequired:
		last = true
	case CheckinFailed:
		h := r.heldUntil()
		last = !h.IsZero() && wbCheckinDay(h) > r.Day
	default:
		return 0
	}
	switch {
	case soon || r.Offline:
		return prev.Fails
	case last:
		return max(prev.Fails+1, checkinTellAfter)
	}
	return prev.Fails + 1
}

// checkinStale is how old an answer can be and still be told: an older one
// waits for the next ask, as on a computer that was off for days.
const checkinStale = checkinHoldMax

// toTell says whether r is a check-in to tell the user of at now.
func (r WorkBuddyCheckin) toTell(now time.Time) bool {
	switch r.Outcome {
	case CheckinFailed, CheckinCaptcha, CheckinOwnApp, CheckinActionRequired:
		return r.Fails >= checkinTellAfter && !r.Offline && now.Sub(r.At) < checkinStale
	}
	return false
}

// workedSince says whether magpie claimed the account's credits after at. A
// done isn't one: it can be the user's own check-in in the vendor's app,
// and who does that every day would be told every day.
func (r WorkBuddyCheckin) workedSince(at time.Time) bool {
	if r.Claimed.After(at) || r.Outcome == CheckinClaimed && r.At.After(at) {
		return true
	}
	// on a day since, with the app not running: a day ends on its last
	// answer, and the one told was a failure
	day := wbCheckinDay(at)
	for _, p := range r.Past {
		if p.Outcome == CheckinClaimed && p.Day >= day {
			return true
		}
	}
	return false
}

// checkinRecords is what every check-in file keeps, by checkinMark, and the
// files that can't be read now, by path: unknown, not empty.
func checkinRecords() (recs map[string]WorkBuddyCheckin, unread map[string]bool) {
	recs, unread = map[string]WorkBuddyCheckin{}, map[string]bool{}
	for _, path := range []string{wbCheckinPath(), traeCheckinPath(), miniMaxCheckinPath(), qoderCheckinPath(), pluginCheckinPath(), relayCheckinPath()} {
		st, err := readCheckins(path)
		if err != nil {
			unread[path] = true
			continue
		}
		for k, r := range st {
			recs[checkinMark(path, k)] = r
		}
	}
	return recs, unread
}

// checkinMark is the mark of the account at key in the check-in file path.
func checkinMark(path, key string) string { return filepath.Base(path) + "|" + key }

func checkinAlertPath() string { return filepath.Join(filepath.Dir(Path()), "checkin-alerts.json") }

// readCheckinMarks is what was told, kept at path; false when that is
// unknown (the file can't be read or parsed), which is not nothing told.
func readCheckinMarks(path string) (map[string]alertMark, bool) {
	marks := map[string]alertMark{}
	b, err := os.ReadFile(path)
	if err != nil {
		return marks, os.IsNotExist(err)
	}
	return marks, json.Unmarshal(b, &marks) == nil && marks != nil
}

// settleCheckinMarks takes out of marks the accounts whose check-in has
// worked since they were told of, and those no file has had for alertKeep.
func settleCheckinMarks(marks map[string]alertMark, recs map[string]WorkBuddyCheckin, unread map[string]bool, now time.Time) {
	for k, m := range marks {
		r, ok := recs[k]
		file, _, _ := strings.Cut(k, "|")
		switch {
		case ok && r.workedSince(m.At):
			delete(marks, k)
		case !ok && !unread[filepath.Join(filepath.Dir(wbCheckinPath()), file)] && now.Sub(m.At) > alertKeep:
			delete(marks, k)
		}
	}
}

// checkinToTell is an alert due, with the mark it is told under.
type checkinToTell struct {
	mark string
	CheckinAlert
}

// checkinsToTell are the accounts of due, records by checkinMark, that
// magpie still checks in by itself: not one whose vendor's check-in or own
// is off, whose provider is switched off or removed, or that is signed out
// (WatchSignIns tells of that).
func checkinsToTell(due map[string]WorkBuddyCheckin) []checkinToTell {
	defer Hold()()
	s := settings.Load()
	off := checkinOff()
	var out []checkinToTell
	cs, names := namedCheckiners()
	for i, c := range cs {
		if !checkinSwitchedOn(s, c.by) {
			continue
		}
		accts := c.accounts()
		// each provider's accounts, one signed in twice once
		all := map[string]map[string]bool{}
		for _, a := range accts {
			if a.key == "" {
				continue
			}
			if all[a.provider] == nil {
				all[a.provider] = map[string]bool{}
			}
			all[a.provider][a.key] = true
		}
		seen := map[string]bool{}
		for _, a := range accts {
			r, ok := due[checkinMark(c.path, a.key)]
			if !ok || a.key == "" || !a.On || off[a.key] || seen[a.key] || leftAlone(a.provider) {
				continue
			}
			seen[a.key] = true
			t := checkinToTell{checkinMark(c.path, a.key), CheckinAlert{Provider: a.provider, Name: checkinProvider(a.provider, names[i]), User: a.User,
				Outcome: r.Outcome, Plugin: strings.HasPrefix(c.by, "plugin:"), Reason: checkinReason(r.Msg)}}
			if len(all[a.provider]) > 1 {
				t.Account = checkinAccount(c.by, a.provider, a.User)
			}
			if a.provider == "workbuddy" || a.provider == WorkBuddyAIID {
				t.num = workBuddyLoginNumber(a.provider, a.User)
			}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	gone := map[string]bool{}
	for _, st := range signInStates() {
		if st.Gone {
			gone[st.Provider+"|"+strings.ToLower(st.User)] = true
		}
	}
	kept := out[:0]
	for _, t := range out {
		if !gone[t.Provider+"|"+strings.ToLower(t.User)] {
			kept = append(kept, t)
		}
	}
	return kept
}

// checkinSwitchedOn says whether the vendor by (WorkBuddyCheckin.By) is
// checked in every day.
func checkinSwitchedOn(s settings.Settings, by string) bool {
	switch by {
	case "":
		return s.WorkBuddyCheckin
	case "trae":
		return s.TraeCheckin
	case "minimax":
		return s.MiniMaxCheckin
	case "qoder":
		return s.QoderCheckin
	}
	if id, ok := strings.CutPrefix(by, "plugin:"); ok {
		return PluginCheckinOn(s, id)
	}
	if id, ok := strings.CutPrefix(by, "relay:"); ok {
		return RelayCheckinOn(s, id)
	}
	return false
}

// checkinProvider is the provider id as its card names it (OffCheckins),
// name being its check-in's own for it.
func checkinProvider(id, name string) string {
	if pp, ok := PluginOf(id); ok {
		if n, _ := pluginCard(pp); n != "" {
			return n
		}
	}
	if p := lookIn(sharedAll(), id); p != nil && p.Name != "" {
		return p.Name
	}
	if name != "" {
		return name
	}
	return id
}

// checkinAlerts is the app's look at the check-ins, between its rounds.
type checkinAlerts struct {
	held  map[string]bool // due and not told yet
	since time.Time       // when the first of them was
}

// checkinGather is the longest an account due is held for others of the
// same round, which one after another take a while to answer.
const checkinGather = 10 * time.Minute

// look is the alerts to tell at now, all those of a round together: they
// wait until a look finds none new, at most checkinGather.
func (w *checkinAlerts) look(now time.Time) []CheckinAlert {
	// settings that can't be read don't say whether the user turned it off
	if s, err := settings.SharedChecked(); err != nil || s.CheckinAlertOff {
		w.held = nil
		return nil
	}
	path := checkinAlertPath()
	recs, unread := checkinRecords()
	marks, known := readCheckinMarks(path)
	if !known {
		// a mark lost would tell every failure again
		return nil
	}
	n := len(marks)
	settleCheckinMarks(marks, recs, unread, now)
	settled := len(marks) != n
	due := map[string]WorkBuddyCheckin{}
	for k, r := range recs {
		if _, told := marks[k]; !told && r.toTell(now) {
			due[k] = r
		}
	}
	var tell []checkinToTell
	if len(due) > 0 {
		tell = checkinsToTell(due)
	}
	if !w.gathered(tell, now) {
		tell = nil
	}
	if len(tell) == 0 && !settled {
		return nil
	}
	return tellCheckins(path, tell, recs, unread, now)
}

// gathered says whether tell can be told now: nothing in it is new since
// the look before, or the first of it has waited checkinGather.
func (w *checkinAlerts) gathered(tell []checkinToTell, now time.Time) bool {
	was := w.held
	w.held = map[string]bool{}
	fresh := false
	for _, t := range tell {
		w.held[t.mark] = true
		fresh = fresh || !was[t.mark]
	}
	if len(was) == 0 {
		w.since = now
	}
	if len(tell) == 0 || fresh && now.Sub(w.since) < checkinGather {
		return false
	}
	w.held = nil
	return true
}

// tellCheckins is tell without what was told of already, marking the rest
// at path as told. The read, the change and the write are one at a time
// across magpies (checkSignIns).
func tellCheckins(path string, tell []checkinToTell, recs map[string]WorkBuddyCheckin, unread map[string]bool, now time.Time) []CheckinAlert {
	signInAlertMu.Lock()
	defer signInAlertMu.Unlock()
	os.MkdirAll(filepath.Dir(path), 0o755)
	unlock, _ := filelock.Lock(path+".lock", filelock.Wait)
	defer unlock()
	marks, known := readCheckinMarks(path)
	if !known {
		return nil
	}
	before, _ := json.Marshal(marks)
	settleCheckinMarks(marks, recs, unread, now)
	var out []CheckinAlert
	for _, t := range tell {
		if _, told := marks[t.mark]; told {
			continue
		}
		marks[t.mark] = alertMark{At: now}
		out = append(out, t.CheckinAlert)
	}
	if after, _ := json.Marshal(marks); string(after) != string(before) {
		if err := writePrivate(path, append(after, '\n')); err != nil {
			// told but not kept, it would be told at every look
			log.Printf("check-in alert: %v", err)
			return nil
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || out[i].Name == out[j].Name && out[i].Account < out[j].Account
	})
	return out
}

// WatchCheckins hands send the check-in alerts due, those of one round
// together, a minute after it starts and every signInAlertEvery after,
// until ctx ends. It reads magpie's own files, asking no vendor.
func WatchCheckins(ctx context.Context, send func([]CheckinAlert)) {
	var w checkinAlerts
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if as := w.look(time.Now()); len(as) > 0 {
			for _, a := range as {
				log.Print(a.logged())
			}
			send(as)
		}
		t.Reset(signInAlertEvery)
	}
}

// checkinAccount is how a check-in alert names the account user of the
// provider id, checked in by by: by the name the user gave it, a phone
// number cut as every alert cuts it (AccountAlerted) or as its vendor
// masks it, else as its vendor names it with an e-mail address shortened
// (shortPersonal), since the text can go to an outside service. "" for a
// WorkBuddy account with neither. A relay's goes by its key's name, and by
// nothing for a key without one: its mask is part of the key.
func checkinAccount(by, id, user string) string {
	if n := AccountNameOf(id, user); n != "" {
		return n
	}
	if strings.HasPrefix(by, "relay:") {
		if keyMask.MatchString(user) {
			return ""
		}
		return user
	}
	shown := AccountShownOf(id, user)
	if _, _, ok := phoneNamed(shown); ok || maskedPhone.MatchString(shown) {
		return AccountAlerted(id, user)
	}
	if id == "workbuddy" || id == WorkBuddyAIID {
		return ""
	}
	return shortPersonal(shown)
}

// maskedPhone is a phone number its vendor masked: 138****5678.
var maskedPhone = lazyre.New(`^\d{3}[*•]{2,}\d{2,4}(\s|$)`)

// keyMask is what Mask makes of a key.
var keyMask = lazyre.New(`^(•+|.{4}….{4})$`)

var (
	emailIn = lazyre.New(`[^\s@<>()\[\]"'“”‘’（）【】，。；：、！？,;:=]+@([A-Za-z0-9-]+\.)+[A-Za-z]{2,}`)
	// a phone number as it is written: masked by its vendor, with its
	// country's code, in groups, or as a run of digits (long enough that a
	// status, a date or a count isn't one)
	phoneIn  = lazyre.New(`\d{3}[*•]{2,}\d{2,4}|\+\d[\d() .-]{6,18}\d|1[3-9]\d[ -]\d{4}[ -]\d{4}|\(?\d{3}\)?[ .-]\d{3}[ .-]\d{4}|\d{10,}`)
	notDigit = lazyre.New(`\D+`)
)

// shortPersonal is s with each e-mail address in it cut to its first
// letter and domain, and each phone number to its first three digits and
// last two.
func shortPersonal(s string) string {
	s = emailIn.ReplaceAllStringFunc(s, func(m string) string {
		name, domain, _ := strings.Cut(m, "@")
		return string([]rune(name)[:1]) + "…@" + domain
	})
	return phoneIn.ReplaceAllStringFunc(s, func(m string) string {
		d := notDigit.ReplaceAllString(m, "")
		if len(d) == 13 && strings.HasPrefix(d, "86") {
			d = d[2:]
		}
		if len(d) < 5 {
			return "…"
		}
		return d[:3] + "…" + d[len(d)-2:]
	})
}

var (
	// a reply quoted as it came: JSON, or a page
	replyIn = lazyre.New(`[{\[]\s*(["'{\[\]}\\]|\w+\s*:|$)|<[!/?A-Za-z]`)
	urlIn   = lazyre.New(`["'“‘(（<]?[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>“”‘’（）()，。；：、！？]*["'”’)）>]?`)
	// an address without its scheme: a path with a query, an IP, a host
	queryIn = lazyre.New(`[^\s"'“”‘’（）()，。；：、！？]*\?[\w.-]+=[^\s"'“”‘’（）()，。；：、！？]*`)
	ipIn    = lazyre.New(`(\d{1,3}\.){3}\d{1,3}(:\d+)?(/[^\s，。；：、！？]*)?|\[[0-9A-Fa-f]*:[0-9A-Fa-f:.]*\](:\d+)?`)
	hostIn  = lazyre.New(`@?\b([A-Za-z0-9-]+\.)+[A-Za-z]{2,}(:\d+|/[^\s，。；：、！？]*)+|@?\b([a-z0-9-]+\.)+(com|cn|net|org|io|ai|dev|app|xyz|top|cc|me|co|tech|cloud|vip|pro|site|online|info|hk|tw|jp|sg|uk|eu|de|kr)\b`)
	cutOut  = lazyre.New(`\[REDACTED:[^\]]*\]`)
	loose   = lazyre.New(`\s+([:,;.，。；：、)）])`)
	saysAny = lazyre.New(`[\p{L}\p{N}]`)
)

// checkinReasonMost is the longest reason a notification has, in letters.
const checkinReasonMost = 100

// checkinReason is msg, a failed check-in's, as a notification says it: its
// first line, without a reply quoted in it, an address, a key, or an
// e-mail address or phone number in full, then cut to checkinReasonMost. A
// notification is pushed to the services the user set too (Bark, Telegram
// …). It is cut last: a key cut in two is one no pattern knows.
func checkinReason(msg string) string {
	s, _, _ := strings.Cut(strings.TrimSpace(strings.ReplaceAll(msg, "\r", "\n")), "\n")
	if at := replyIn.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	s = urlIn.ReplaceAllString(s, "")
	s = cutOut.ReplaceAllString(redact.Scrub(s), "…")
	s = queryIn.ReplaceAllString(s, "")
	s = shortPersonal(ipIn.ReplaceAllString(s, ""))
	s = hostIn.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "@") {
			return m // an e-mail address's, shortened above
		}
		return ""
	})
	s = loose.ReplaceAllString(strings.Join(strings.Fields(s), " "), "$1")
	s = strings.TrimRight(s, " :,;-–—(（[：，；、")
	if !saysAny.MatchString(s) {
		return ""
	}
	if r := []rune(s); len(r) > checkinReasonMost {
		s = strings.TrimSpace(string(r[:checkinReasonMost-1])) + "…"
	}
	return s
}
