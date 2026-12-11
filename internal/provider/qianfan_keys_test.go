package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// qianfanAccountsFake is Baidu Cloud's console for several accounts: each
// account's session cookie answers its own plan, at its own credits used
// (used), and any other is sent to the sign-in page. asked counts the
// plan reads by cookie.
func qianfanAccountsFake(t *testing.T, used map[string]float64) func() map[string]int {
	t.Helper()
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != qianfanResourcePath && r.URL.Path != qianfanPackPath {
			http.NotFound(w, r)
			return
		}
		c := r.Header.Get("Cookie")
		n, ok := used[c]
		if !ok {
			http.Redirect(w, r, "https://login.bce.baidu.com/?redirect=x", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == qianfanPackPath {
			w.Write([]byte(`{"success":true,"status":200,"result":{"items":[]}}`))
			return
		}
		mu.Lock()
		asked[c]++
		mu.Unlock()
		fmt.Fprintf(w, `{"success":true,"status":200,"result":{"items":[{"resourceId":"tp","planType":"pro","resourceStatus":"Running","billingMode":"credit","usedCredits":%g,"totalCredits":45000,"expiresAt":"2026-12-01T00:00:00Z","autoRenew":true}]}}`, n)
	}))
	t.Cleanup(srv.Close)
	old, oldNow := qianfanConsole, qianfanNow
	qianfanConsole = srv.URL
	qianfanNow = func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { qianfanConsole, qianfanNow = old, oldNow })
	forgetPlanQuotas()
	t.Cleanup(forgetPlanQuotas)
	return func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]int{}
		for k, v := range asked {
			out[k] = v
		}
		return out
	}
}

const qianfanBase = "https://qianfan.baidubce.com/v2/tokenplan/personal"

// One Qianfan provider with the keys of three Baidu accounts (enocxzlw on
// X): Alice's and Bob's keys carry their own accounts' console sign-ins,
// and Carol's goes by the provider's, as every key did before. Each
// account's Token Plan is read with its own sign-in and shown on a card of
// its own, named for its key; Dave's key, of Alice's account, shares her
// card. A provider whose keys all go by the provider's sign-in has the one
// card it always had. On the old code the provider's one sign-in was
// read, once, on one card.
func TestQianfanPlanQuotasPerAccount(t *testing.T) {
	probeSandbox(t)
	const cA, cB, cP, cOld = "BDUSS=alice", "BDUSS=bob", "BDUSS=provider", "BDUSS=old"
	asked := qianfanAccountsFake(t, map[string]float64{cA: 4500, cB: 9000, cP: 13500, cOld: 18000})
	ctx := context.Background()
	for _, p := range []Provider{
		{ID: "baidu-qianfan", Name: "Baidu Qianfan", Chat: qianfanBase, Key: "bce-v3/alice", KeyName: "Alice",
			Keys: []KeyAccount{{Name: "Bob", Key: "bce-v3/bob"}, {Name: "Carol", Key: "bce-v3/carol"}, {Name: "Dave", Key: "bce-v3/dave"}}},
		// an old setup: two keys, the provider's one sign-in
		{ID: "qf-old", Name: "Qianfan old", Chat: qianfanBase, Key: "bce-v3/old-1", Keys: []KeyAccount{{Name: "Two", Key: "bce-v3/old-2"}}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []struct{ id, ref, cookie string }{
		{"baidu-qianfan", "", cP},
		{"baidu-qianfan", KeyID("bce-v3/alice"), cA},
		{"baidu-qianfan", KeyID("bce-v3/bob"), cB},
		{"baidu-qianfan", KeyID("bce-v3/dave"), cA},
		{"qf-old", "", cOld},
	} {
		var err error
		if s.ref == "" {
			err = SaveQianfanPaste(ctx, s.id, s.cookie)
		} else {
			err = SaveQianfanKeyPaste(ctx, s.id, s.ref, s.cookie)
		}
		if err != nil {
			t.Fatalf("%s %s: %v", s.id, s.ref, err)
		}
	}
	saved := asked() // each paste was asked once to check it
	got := map[string]SubscriptionQuota{}
	for _, q := range PlanQuotas(ctx) {
		if q.Provider == "baidu-qianfan" || q.Provider == "qf-old" {
			got[q.Provider+"/"+q.User] = q
		}
	}
	for card, want := range map[string]struct {
		amount float64
		key    string
	}{
		"baidu-qianfan/Alice": {4500, KeyID("bce-v3/alice")},
		"baidu-qianfan/Bob":   {9000, KeyID("bce-v3/bob")},
		"baidu-qianfan/Carol": {13500, KeyID("bce-v3/carol")},
		"qf-old/":             {18000, ""},
	} {
		q, ok := got[card]
		if !ok {
			t.Errorf("no card %s: %v", card, cardNames(got))
			continue
		}
		if q.Error != "" || q.Plan != "Token Plan Pro" || len(q.Windows) == 0 || q.Windows[0].Amount != want.amount || q.Key != want.key {
			t.Errorf("%s: %+v", card, q)
		}
	}
	if len(got) != 4 {
		t.Errorf("cards %v", cardNames(got))
	}
	a := asked()
	for c, n := range map[string]int{cA: 1, cB: 1, cP: 1, cOld: 1} {
		if a[c]-saved[c] != n {
			t.Errorf("%s asked %d times, want %d (%v then %v)", c, a[c]-saved[c], n, saved, a)
		}
	}

	// routing reads a key's plan with its account's sign-in as its card
	// does, and keeps it on that card
	p, _ := Find("baidu-qianfan")
	// Alice's and Dave's sign-ins are one session: one account, kept by
	// the first of their entries
	alice := min(qianfanKeyEntry(p.ID, KeyID("bce-v3/alice")), qianfanKeyEntry(p.ID, KeyID("bce-v3/dave")))
	for key, entry := range map[string]string{
		"bce-v3/alice": alice,
		"bce-v3/bob":   qianfanKeyEntry(p.ID, KeyID("bce-v3/bob")),
		"bce-v3/carol": p.ID,
		"bce-v3/dave":  alice,
	} {
		q := *p
		q.Key = key
		if accountPlanOf(q) != "qianfan" {
			t.Errorf("%s: not read as a Qianfan plan", key)
		}
		if tag := keyCardTag(q); tag != keyTag("qianfan", entry) {
			t.Errorf("%s kept on %q, want %q", key, tag, keyTag("qianfan", entry))
		}
		r, err := accountPlanWindows(ctx, q)
		if err != nil || len(r.ws) == 0 {
			t.Errorf("%s: %+v %v", key, r, err)
			continue
		}
		if want := map[string]float64{"bce-v3/alice": 4500, "bce-v3/bob": 9000, "bce-v3/carol": 13500, "bce-v3/dave": 4500}[key]; r.ws[0].Amount != want {
			t.Errorf("%s read %v, want %v", key, r.ws[0].Amount, want)
		}
	}
	// the console renews Alice's session: Dave's, the same, goes with it,
	// so the two stay one account
	noteQianfan(alice, cA, false, []*http.Cookie{{Name: "bce-session", Value: "s-2"}})
	all := loadQianfan()
	if a, d := all[qianfanKeyEntry(p.ID, KeyID("bce-v3/alice"))], all[qianfanKeyEntry(p.ID, KeyID("bce-v3/dave"))]; a.Cookie == cA || a != d {
		t.Errorf("renewed apart: %+v %+v", a, d)
	}
	if all[p.ID].Cookie != cP || all[qianfanKeyEntry(p.ID, KeyID("bce-v3/bob"))].Cookie != cB {
		t.Errorf("another account's session moved: %+v", all)
	}

	// the provider's card keeps the tag it had before keys had their own
	if keyCardTag(Provider{ID: "qf-old", Chat: qianfanBase, Key: "bce-v3/old-2"}) != keyTag("qianfan", "qf-old") {
		t.Error("an old provider's card moved")
	}
}

// A key with a sign-in of its own is read with it where the provider has
// none: it has its card, unnamed as the only one, and the keys with none
// have none.
func TestQianfanPlanQuotasKeyOwnOnly(t *testing.T) {
	probeSandbox(t)
	asked := qianfanAccountsFake(t, map[string]float64{"BDUSS=bob": 9000})
	ctx := context.Background()
	if err := Save(Provider{ID: "baidu-qianfan", Name: "Baidu Qianfan", Chat: qianfanBase, Key: "bce-v3/alice",
		Keys: []KeyAccount{{Name: "Bob", Key: "bce-v3/bob"}}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveQianfanKeyPaste(ctx, "baidu-qianfan", KeyID("bce-v3/bob"), "BDUSS=bob"); err != nil {
		t.Fatal(err)
	}
	if QianfanSignedIn("baidu-qianfan") {
		t.Fatal("a key's sign-in was kept as the provider's")
	}
	var cards []SubscriptionQuota
	for _, q := range PlanQuotas(ctx) {
		if q.Provider == "baidu-qianfan" {
			cards = append(cards, q)
		}
	}
	if len(cards) != 1 || cards[0].User != "" || cards[0].Key != "" || cards[0].Error != "" || cards[0].Windows[0].Amount != 9000 {
		t.Fatalf("cards %+v", cards)
	}
	if a := asked(); a["BDUSS=bob"] != 2 { // the paste, then the card
		t.Errorf("asked %v", a)
	}
	p, _ := Find("baidu-qianfan")
	if r, err := accountPlanWindows(ctx, *p); err != nil || len(r.ws) != 0 {
		t.Errorf("Alice's key, with no sign-in, read as a plan's: %+v %v", r, err)
	}
}

// A key's own sign-in goes where its key goes: its row tells it (never
// the cookie), a refused paste or a key the provider hasn't keeps nothing,
// Baidu ending it marks that key's alone; it moves to the key's new value
// when the key is replaced and with the provider's id, goes away with the
// key and with the provider, and signing the provider out leaves it.
func TestQianfanKeySignInFollowsItsKey(t *testing.T) {
	probeSandbox(t)
	used := map[string]float64{"BDUSS=p": 1, "BDUSS=b": 2, "BDUSS=c": 3}
	qianfanAccountsFake(t, used)
	ctx := context.Background()
	if err := Save(Provider{ID: "baidu-qianfan", Name: "Baidu Qianfan", Chat: qianfanBase, Key: "bce-v3/a",
		Keys: []KeyAccount{{Name: "B", Key: "bce-v3/b"}, {Name: "C", Key: "bce-v3/c"}}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example.com/v1", Key: "sk-a"}); err != nil {
		t.Fatal(err)
	}
	b, c := KeyID("bce-v3/b"), KeyID("bce-v3/c")
	if err := SaveQianfanPaste(ctx, "baidu-qianfan", "BDUSS=p"); err != nil {
		t.Fatal(err)
	}
	if err := SaveQianfanKeyPaste(ctx, "baidu-qianfan", b, "BDUSS=gone"); err == nil || !strings.Contains(err.Error(), "developer tools") {
		t.Fatalf("a refused paste: %v", err)
	}
	if err := SaveQianfanKeyPaste(ctx, "baidu-qianfan", "nobody", "BDUSS=b"); err == nil {
		t.Fatal("a key the provider hasn't")
	}
	if err := SaveQianfanKeyPaste(ctx, "relay", KeyID("sk-a"), "BDUSS=b"); err == nil {
		t.Fatal("a provider not on the Token Plan took a sign-in")
	}
	for _, ref := range []string{b, strings.ToUpper(c)} {
		cookie := map[string]string{b: "BDUSS=b", strings.ToUpper(c): "BDUSS=c"}[ref]
		if err := SaveQianfanKeyPaste(ctx, "baidu-qianfan", ref, cookie); err != nil {
			t.Fatal(err)
		}
	}
	rows := func() map[string]*KeySignInInfo {
		p, _ := Find("baidu-qianfan")
		out := map[string]*KeySignInInfo{}
		for _, k := range p.KeyList() {
			out[k.ID] = k.Qianfan
		}
		return out
	}
	if r := rows(); r[KeyID("bce-v3/a")] != nil || r[b] == nil || r[c] == nil || r[b].Ended {
		t.Fatalf("rows %+v", r)
	}
	if p, _ := Find("relay"); p.KeyList()[0].Qianfan != nil {
		t.Fatal("a relay's key told a sign-in")
	}

	// Baidu ends B's: B's row says so, the provider's stays
	delete(used, "BDUSS=b")
	p, _ := Find("baidu-qianfan")
	q := *p
	q.setFirst(KeyAccount{Name: "B", Key: "bce-v3/b"})
	if got := qianfanPlanQuota(ctx, q); got.Error != errQianfanSession.Error() {
		t.Fatalf("ended: %+v", got)
	}
	if r := rows(); !r[b].Ended || r[c].Ended || QianfanEnded("baidu-qianfan") {
		t.Fatalf("ended rows %+v", r)
	}

	// signing the provider out leaves its keys' own
	if err := SignOutQianfan("baidu-qianfan"); err != nil || QianfanSignedIn("baidu-qianfan") || rows()[b] == nil {
		t.Fatalf("provider signed out: %v %+v", err, rows())
	}
	if err := SaveQianfanPaste(ctx, "baidu-qianfan", "BDUSS=p"); err != nil {
		t.Fatal(err)
	}

	// replaced: the sign-in goes to the key's new value
	if _, _, err := ReplaceKey("baidu-qianfan", b, "bce-v3/b2"); err != nil {
		t.Fatal(err)
	}
	b2 := KeyID("bce-v3/b2")
	if r := rows(); r[b2] == nil || !r[b2].Ended {
		t.Fatalf("after replace %+v", r)
	}
	if _, ok := loadQianfan()[qianfanKeyEntry("baidu-qianfan", b)]; ok {
		t.Fatal("the old key's entry stayed")
	}

	// a key's own signed out: the provider's is read for it again
	if err := SignOutQianfanKey("baidu-qianfan", b2); err != nil || rows()[b2] != nil || !QianfanSignedIn("baidu-qianfan") {
		t.Fatalf("key signed out: %v %+v", err, rows())
	}

	// renamed: the provider's and its keys' go with it
	if err := Rename("baidu-qianfan", "qf2"); err != nil {
		t.Fatal(err)
	}
	all := loadQianfan()
	if _, ok := all["qf2"]; !ok {
		t.Fatalf("renamed: %v", all)
	}
	if _, ok := all[qianfanKeyEntry("qf2", c)]; !ok || len(all) != 2 {
		t.Fatalf("renamed keys: %v", all)
	}

	// removed with its key, and with the provider
	if err := SaveQianfanKeyPaste(ctx, "qf2", b2, "BDUSS=c"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveKey("qf2", c); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadQianfan()[qianfanKeyEntry("qf2", c)]; ok {
		t.Fatal("a removed key's sign-in stayed")
	}
	if _, err := RemoveKeys("qf2", []string{b2}); err != nil {
		t.Fatal(err)
	}
	if all := loadQianfan(); len(all) != 1 {
		t.Fatalf("removed keys left %v", all)
	}
	if err := SaveQianfanKeyPaste(ctx, "qf2", KeyID("bce-v3/a"), "BDUSS=c"); err != nil {
		t.Fatal(err)
	}
	if err := Delete("qf2"); err != nil {
		t.Fatal(err)
	}
	if all := loadQianfan(); len(all) != 0 {
		t.Fatalf("a removed provider left %v", all)
	}
}
