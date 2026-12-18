package provider

import (
	"context"
	"strings"
	"testing"
)

const (
	qwenBase    = "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1"
	bailianBase = "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
)

// qwenCards is PlanQuotas' cards of the providers ids, by provider and
// user.
func qwenCards(t *testing.T, ids ...string) map[string]SubscriptionQuota {
	t.Helper()
	got := map[string]SubscriptionQuota{}
	for _, q := range PlanQuotas(context.Background()) {
		for _, id := range ids {
			if q.Provider == id {
				got[q.Provider+"/"+q.User] = q
			}
		}
	}
	return got
}

// Alibaba Cloud Bailian's Token Plan in Beijing is the Qwen AI platform's
// under another host: one sk-sp- key works at both, and Alibaba's support
// says they are one service (cxzlw on Discord). A Bailian provider with no
// AccessKey ID and Secret is read with a sign-in to the platform, as Qwen
// Token Plan is, and its card says it can take either; one with the access
// key is read with that as before, and asks for no sign-in. On the old
// code a Bailian provider with no access key had only a card asking for
// one, and no sign-in to give.
func TestQianwenReadsBailianPlan(t *testing.T) {
	qianwenHome(t)
	f := newFakeQianwen(t)
	f.mints["acc1"] = "cli1"
	f.usage["cli1"] = qianwenUsageReply(0.4)

	if !QianwenPlan(Provider{Anthropic: "https://token-plan.cn-beijing.maas.aliyuncs.com/apps/anthropic"}) {
		t.Fatal("Bailian's Beijing plan isn't the platform's")
	}
	if QianwenPlan(Provider{Chat: "https://token-plan.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1"}) {
		t.Fatal("Singapore's plan is read with the platform's sign-in")
	}
	pre, err := FromPreset("bailian-token-plan")
	if err != nil || !QianwenPlan(pre) {
		t.Fatalf("the preset isn't the platform's plan: %v %+v", err, pre)
	}
	pre.Key = "sk-sp-x"
	if accountPlanOf(pre) != "qianwen" {
		t.Errorf("no access key: accountPlanOf %q", accountPlanOf(pre))
	}
	pre.AccessKeyID, pre.SecretAccessKey = "AK", "SK"
	if accountPlanOf(pre) != "alibaba" || !QianwenByAccessKey(pre) {
		t.Errorf("with an access key: accountPlanOf %q", accountPlanOf(pre))
	}

	for _, p := range []Provider{
		{ID: "bailian-token-plan", Name: "Bailian Token Plan", Chat: bailianBase, Key: "sk-sp-key"},
		{ID: "bailian-two", Name: "Bailian Two", Chat: bailianBase, Key: "sk-sp-key2"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	saveQianwenSession(t, "bailian-token-plan", qianwenSession{Access: "acc1", Email: "a@example.com", User: "u1"})
	got := qwenCards(t, "bailian-token-plan", "bailian-two")
	if len(got) != 2 {
		t.Fatalf("cards %v", cardNames(got))
	}
	q := got["bailian-token-plan/a@example.com"]
	if q.Error != "" || len(q.Windows) != 1 || q.Windows[0].Used != 40 || q.Plan != aliPlanName {
		t.Fatalf("signed in: %+v", q)
	}
	q = got["bailian-two/"]
	if !q.NeedsAccessKey || !strings.HasPrefix(q.Error, "this plan's usage is told only to a sign-in on the Qwen AI platform") ||
		!strings.Contains(q.Error, "AccessKey ID and Secret") || !strings.Contains(q.Error, "Bailian Two") {
		t.Errorf("not signed in: %+v", q)
	}

	// another Beijing provider with the account's access key: its card is
	// the account's (aliPlanQuotas), and the one with nothing says nothing
	if err := Save(Provider{ID: "bailian-keyed", Name: "Bailian keyed", Chat: bailianBase, Key: "sk-sp-key3", AccessKeyID: "AK1", SecretAccessKey: "SK1"}); err != nil {
		t.Fatal(err)
	}
	got = map[string]SubscriptionQuota{}
	for _, q := range qianwenPlanQuotas(context.Background()) {
		got[q.Provider+"/"+q.User] = q
	}
	if _, ok := got["bailian-token-plan/a@example.com"]; !ok || len(got) != 1 {
		t.Errorf("beside an access key: %v", cardNames(got))
	}
}

// One Qwen Token Plan provider with the keys of two platform accounts
// (cxzlw on Discord, as Qianfan's in d3e028bec7): Bob's key carries its
// own account's sign-in, Alice's and Carol's go by the provider's, and
// Dave's own sign-in is Alice's account again. Each account is read with
// its own sign-in, once, on a card of its own named for its first key;
// a provider whose keys all go by its own sign-in has the one card it
// always had. On the old code the provider's one sign-in was read, once,
// on one card.
func TestQianwenPlanQuotasPerAccount(t *testing.T) {
	qianwenHome(t)
	f := newFakeQianwen(t)
	f.mints["acc-p"], f.mints["acc-b"], f.mints["acc-d"], f.mints["acc-old"] = "cli-p", "cli-b", "cli-d", "cli-old"
	f.usage["cli-p"], f.usage["cli-b"], f.usage["cli-d"], f.usage["cli-old"] = qianwenUsageReply(0.1), qianwenUsageReply(0.5), qianwenUsageReply(0.1), qianwenUsageReply(0.9)
	ctx := context.Background()
	for _, p := range []Provider{
		{ID: "qwen-token-plan", Name: "Qwen Token Plan", Chat: qwenBase, Key: "sk-sp-alice", KeyName: "Alice",
			Keys: []KeyAccount{{Name: "Bob", Key: "sk-sp-bob"}, {Name: "Carol", Key: "sk-sp-carol"}, {Name: "Dave", Key: "sk-sp-dave"}}},
		{ID: "qwen-old", Name: "Qwen old", Chat: qwenBase, Key: "sk-sp-old1", Keys: []KeyAccount{{Name: "Two", Key: "sk-sp-old2"}}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	id := "qwen-token-plan"
	bob, dave := qianwenKeyEntry(id, KeyID("sk-sp-bob")), qianwenKeyEntry(id, KeyID("sk-sp-dave"))
	saveQianwenSession(t, id, qianwenSession{Access: "acc-p", Email: "alice@example.com", User: "ua"})
	saveQianwenSession(t, bob, qianwenSession{Access: "acc-b", Email: "bob@example.com", User: "ub"})
	saveQianwenSession(t, dave, qianwenSession{Access: "acc-d", Email: "alice@example.com", User: "ua"})
	saveQianwenSession(t, "qwen-old", qianwenSession{Access: "acc-old", Email: "old@example.com"})

	got := qwenCards(t, id, "qwen-old")
	for card, want := range map[string]struct {
		used      float64
		key, sign string
	}{
		"qwen-token-plan/Alice":    {10, KeyID("sk-sp-alice"), ""},
		"qwen-token-plan/Bob":      {50, KeyID("sk-sp-bob"), KeyID("sk-sp-bob")},
		"qwen-old/old@example.com": {90, "", ""},
	} {
		q, ok := got[card]
		if !ok {
			t.Errorf("no card %s: %v", card, cardNames(got))
			continue
		}
		if q.Error != "" || len(q.Windows) != 1 || q.Windows[0].Used != want.used || q.Key != want.key || q.SignInKey != want.sign {
			t.Errorf("%s: %+v", card, q)
		}
	}
	if len(got) != 3 {
		t.Errorf("cards %v", cardNames(got))
	}
	f.mu.Lock()
	if f.reads != 3 {
		t.Errorf("read %d times, want once an account", f.reads)
	}
	f.mu.Unlock()

	// routing reads each key's plan with its account's sign-in as its card
	// does, and keeps it on that card
	p, _ := Find(id)
	for key, want := range map[string]struct {
		account string
		used    float64
	}{
		"sk-sp-alice": {id, 10}, "sk-sp-bob": {bob, 50}, "sk-sp-carol": {id, 10}, "sk-sp-dave": {id, 10},
	} {
		q := *p
		q.Key = key
		if accountPlanOf(q) != "qianwen" {
			t.Errorf("%s: not read as a Qwen plan", key)
		}
		if tag := keyCardTag(q); tag != qianwenCardTag(want.account) {
			t.Errorf("%s kept on %q, want %q", key, tag, qianwenCardTag(want.account))
		}
		r, err := accountPlanWindows(ctx, q)
		if err != nil || len(r.ws) != 1 || r.ws[0].Used != want.used {
			t.Errorf("%s: %+v %v", key, r, err)
		}
	}
	// the provider's card keeps the tag it had before keys had their own
	if keyCardTag(Provider{ID: "qwen-old", Chat: qwenBase, Key: "sk-sp-old2"}) != keyTag("qianwen", "qwen-old") {
		t.Error("an old provider's card moved")
	}
}

// A key's own sign-in goes where its key goes: its row tells who (never
// the token); it moves to the key's new value when the key is replaced
// and with the provider's id, goes away with the key and with the
// provider, and signing the provider out leaves it.
func TestQianwenKeySignInFollowsItsKey(t *testing.T) {
	qianwenHome(t)
	if err := Save(Provider{ID: "qwen-token-plan", Name: "Qwen Token Plan", Chat: qwenBase, Key: "sk-sp-a",
		Keys: []KeyAccount{{Name: "B", Key: "sk-sp-b"}, {Name: "C", Key: "sk-sp-c"}}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example.com/v1", Key: "sk-a"}); err != nil {
		t.Fatal(err)
	}
	b, c := KeyID("sk-sp-b"), KeyID("sk-sp-c")
	if _, err := QianwenKeyEntry("qwen-token-plan", "nobody"); err == nil {
		t.Fatal("a key the provider hasn't")
	}
	eb, err := QianwenKeyEntry("qwen-token-plan", strings.ToUpper(b))
	if err != nil || eb != qianwenKeyEntry("qwen-token-plan", b) {
		t.Fatalf("%q %v", eb, err)
	}
	saveQianwenSession(t, "qwen-token-plan", qianwenSession{Access: "acc-p"})
	saveQianwenSession(t, eb, qianwenSession{Access: "acc-b", Email: "b@example.com"})
	saveQianwenSession(t, qianwenKeyEntry("qwen-token-plan", c), qianwenSession{Access: "acc-c"})
	rows := func(id string) map[string]*KeySignInInfo {
		p, _ := Find(id)
		out := map[string]*KeySignInInfo{}
		for _, k := range p.KeyList() {
			out[k.ID] = k.Qianwen
		}
		return out
	}
	if r := rows("qwen-token-plan"); r[KeyID("sk-sp-a")] != nil || r[b] == nil || r[b].Who != "b@example.com" || r[c] == nil {
		t.Fatalf("rows %+v", r)
	}
	if rows("relay")[KeyID("sk-a")] != nil {
		t.Fatal("a relay's key told a sign-in")
	}

	// signing the provider out leaves its keys' own
	if err := SignOutQianwen("qwen-token-plan"); err != nil || QianwenSignedIn("qwen-token-plan") || rows("qwen-token-plan")[b] == nil {
		t.Fatalf("provider signed out: %v %+v", err, rows("qwen-token-plan"))
	}

	// replaced: the sign-in goes to the key's new value
	if _, _, err := ReplaceKey("qwen-token-plan", b, "sk-sp-b2"); err != nil {
		t.Fatal(err)
	}
	b2 := KeyID("sk-sp-b2")
	if r := rows("qwen-token-plan"); r[b2] == nil || r[b2].Who != "b@example.com" {
		t.Fatalf("after replace %+v", r)
	}
	if _, ok := loadQianwen()[eb]; ok {
		t.Fatal("the old key's entry stayed")
	}

	// a key's own signed out: nothing else goes
	if err := SignOutQianwen(qianwenKeyEntry("qwen-token-plan", b2)); err != nil || rows("qwen-token-plan")[b2] != nil || rows("qwen-token-plan")[c] == nil {
		t.Fatalf("key signed out: %v %+v", err, rows("qwen-token-plan"))
	}
	saveQianwenSession(t, "qwen-token-plan", qianwenSession{Access: "acc-p"})
	saveQianwenSession(t, qianwenKeyEntry("qwen-token-plan", b2), qianwenSession{Access: "acc-b"})

	// renamed: the provider's and its keys' go with it
	if err := Rename("qwen-token-plan", "qw2"); err != nil {
		t.Fatal(err)
	}
	all := loadQianwen()
	for _, e := range []string{"qw2", qianwenKeyEntry("qw2", b2), qianwenKeyEntry("qw2", c)} {
		if _, ok := all[e]; !ok {
			t.Fatalf("renamed: %v", all)
		}
	}
	if len(all) != 3 {
		t.Fatalf("renamed left %v", all)
	}

	// removed with its key, and with the provider
	if err := RemoveKey("qw2", c); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadQianwen()[qianwenKeyEntry("qw2", c)]; ok {
		t.Fatal("a removed key's sign-in stayed")
	}
	if _, err := RemoveKeys("qw2", []string{b2}); err != nil {
		t.Fatal(err)
	}
	if all := loadQianwen(); len(all) != 1 {
		t.Fatalf("removed keys left %v", all)
	}
	saveQianwenSession(t, qianwenKeyEntry("qw2", KeyID("sk-sp-a")), qianwenSession{Access: "acc-a"})
	if err := Delete("qw2"); err != nil {
		t.Fatal(err)
	}
	if all := loadQianwen(); len(all) != 0 {
		t.Fatalf("a removed provider left %v", all)
	}
}
