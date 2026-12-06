package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// volcAccountsFake is Ark's control plane for several accounts: each
// access key ID's Secret in secrets, a request signed with another Secret
// refused as Ark refuses it, and each account's Coding Plan at its own
// share of its 5 hours (used). asked counts the reads by access key ID.
func volcAccountsFake(t *testing.T, secrets map[string]string, used map[string]float64) func() map[string]int {
	t.Helper()
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-Host") != volcOpenAPIHost {
			t.Errorf("asked %s%s", r.Header.Get("X-Host"), r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		auth := r.Header.Get("Authorization")
		if strings.Contains(auth, "ark-") {
			t.Errorf("a plan's key was sent: %s", auth)
		}
		cred, _, _ := strings.Cut(strings.TrimPrefix(auth, "HMAC-SHA256 Credential="), ",")
		parts := strings.Split(cred, "/")
		if len(parts) != 5 {
			t.Errorf("Authorization %q", auth)
			return
		}
		ak, region, action := parts[0], parts[2], r.URL.Query().Get("Action")
		xDate, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Date"))
		sk, known := secrets[ak]
		if want, _, _ := volcSign(ak, sk, region, r.URL.Query(), body, xDate); !known || auth != want {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"ResponseMetadata":{"Action":"`+action+`","Error":{"Code":"SignatureDoesNotMatch","Message":"The request signature we calculated does not match"}}}`)
			return
		}
		mu.Lock()
		asked[ak]++
		mu.Unlock()
		fmt.Fprintf(w, `{"ResponseMetadata":{"RequestId":"r"},"Result":{"Status":"ok","QuotaUsage":[{"Level":"session","Percent":%g,"ResetTimestamp":1758100000},{"Level":"weekly","Percent":1,"ResetTimestamp":1758200000}]}}`, used[ak])
	}))
	t.Cleanup(srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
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

// One Volcengine provider with the keys of three accounts (HeavenZhi on
// X): Alice's and Bob's keys carry their own accounts' access keys, and
// Carol's goes by the provider's, as every key did before. Each account's
// Coding Plan is read with its own access key and shown on a card of its
// own, named for its key; Dave's key, of Alice's account, shares her
// card. A provider whose keys are all of the provider's access key has
// the one card it always had. On the old code the provider's one access
// key was read, once, on one card.
func TestVolcPlanQuotasPerAccount(t *testing.T) {
	probeSandbox(t)
	asked := volcAccountsFake(t,
		map[string]string{"AK0": "SK0", "AKA": "SKA", "AKB": "SKB", "AKold": "SKold"},
		map[string]float64{"AK0": 30, "AKA": 10, "AKB": 20, "AKold": 40})
	for _, p := range []Provider{
		{ID: "volcengine", Name: "Volcengine Ark", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3",
			Key: "ark-alice", KeyName: "Alice", AccessKeyID: "AK0", SecretAccessKey: "SK0",
			Keys: []KeyAccount{{Name: "Bob", Key: "ark-bob"}, {Name: "Carol", Key: "ark-carol"}, {Name: "Dave", Key: "ark-dave"}},
			KeyAccessKeys: map[string]KeyAccessKey{
				KeyID("ark-alice"): {ID: "AKA", Secret: "SKA"},
				KeyID("ark-bob"):   {ID: "AKB", Secret: "SKB"},
				KeyID("ark-dave"):  {ID: "AKA", Secret: "SKA"},
			}},
		// an old setup: two keys, the provider's one access key
		{ID: "volc-old", Name: "Ark old", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3",
			Key: "ark-old-1", Keys: []KeyAccount{{Name: "Two", Key: "ark-old-2"}}, AccessKeyID: "AKold", SecretAccessKey: "SKold"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]SubscriptionQuota{}
	for _, q := range PlanQuotas(context.Background()) {
		if strings.HasPrefix(q.Provider, "volc") {
			got[q.Provider+"/"+q.User] = q
		}
	}
	for card, used := range map[string]float64{"volcengine/Alice": 10, "volcengine/Bob": 20, "volcengine/Carol": 30, "volc-old/": 40} {
		q, ok := got[card]
		if !ok {
			t.Errorf("no card %s: %v", card, cardNames(got))
			continue
		}
		if q.Error != "" || q.Plan != "Coding Plan" || len(q.Windows) != 2 || q.Windows[0].Used != used {
			t.Errorf("%s: %+v", card, q)
		}
	}
	if len(got) != 4 {
		t.Errorf("cards %v", cardNames(got))
	}
	if a := asked(); len(a) != 4 || a["AKA"] != 1 || a["AKB"] != 1 || a["AK0"] != 1 || a["AKold"] != 1 {
		t.Errorf("asked %v", a)
	}

	// routing reads a key's plan with its account's access key as its
	// card does, and keeps it on that card
	p, _ := Find("volcengine")
	for key, ak := range map[string]string{"ark-bob": "AKB", "ark-carol": "AK0", "ark-dave": "AKA"} {
		q := *p
		q.Key = key
		if accountPlanOf(q) != "volc" {
			t.Errorf("%s: not read as a Volcengine plan", key)
		}
		if tag := keyCardTag(q); tag != keyTag("volc GetCodingPlanUsage", ak) {
			t.Errorf("%s kept on %q", key, tag)
		}
		r, err := accountPlanWindows(context.Background(), q)
		if err != nil || len(r.ws) != 2 {
			t.Errorf("%s: %+v %v", key, r, err)
		}
	}
	if a := asked(); a["AKB"] != 2 || a["AK0"] != 2 || a["AKA"] != 2 {
		t.Errorf("routing asked %v", a)
	}
}

// A key with an access key of its own is read with it where the
// provider has none: it has its card, and the keys with none have none.
func TestVolcPlanQuotasKeyOwnOnly(t *testing.T) {
	probeSandbox(t)
	asked := volcAccountsFake(t, map[string]string{"AKB": "SKB"}, map[string]float64{"AKB": 20})
	if err := Save(Provider{ID: "volcengine", Name: "Volcengine Ark", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3",
		Key: "ark-alice", Keys: []KeyAccount{{Name: "Bob", Key: "ark-bob"}},
		KeyAccessKeys: map[string]KeyAccessKey{KeyID("ark-bob"): {ID: "AKB", Secret: "SKB"}}}); err != nil {
		t.Fatal(err)
	}
	var cards []SubscriptionQuota
	for _, q := range PlanQuotas(context.Background()) {
		if q.Provider == "volcengine" {
			cards = append(cards, q)
		}
	}
	if len(cards) != 1 || cards[0].User != "" || cards[0].Error != "" || cards[0].NeedsAccessKey || len(cards[0].Windows) != 2 {
		t.Fatalf("cards %+v", cards)
	}
	if a := asked(); len(a) != 1 || a["AKB"] != 1 {
		t.Errorf("asked %v", a)
	}
	p, _ := Find("volcengine")
	if accountPlanOf(*p) != "" {
		t.Error("Alice's key, with no access key, read as a plan's")
	}
}

func cardNames(m map[string]SubscriptionQuota) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// SetKeyAccessKey gives a key its own account's access key: trimmed, a
// blank Secret keeping the saved one for the same ID, another ID asking
// for its Secret, clear taking it off; its row tells the ID and that a
// Secret is saved, never the Secret.
func TestSetKeyAccessKey(t *testing.T) {
	probeSandbox(t)
	if err := Save(Provider{ID: "volcengine", Name: "Volcengine Ark", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3",
		Key: "ark-alice", Keys: []KeyAccount{{Name: "Bob", Key: "ark-bob"}}, AccessKeyID: "AK0", SecretAccessKey: "SK0"}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example.com/v1", Key: "sk-a"}); err != nil {
		t.Fatal(err)
	}
	b := KeyID("ark-bob")
	if err := SetKeyAccessKey("volcengine", "Bob", " AKB ", " SKB ", false); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("volcengine"); p.KeyAccessKeys[b] != (KeyAccessKey{ID: "AKB", Secret: "SKB"}) || len(p.KeyAccessKeys) != 1 ||
		p.AccessKeyID != "AK0" || p.SecretAccessKey != "SK0" {
		t.Fatalf("saved %+v", p)
	}
	if err := SetKeyAccessKey("volcengine", b, "AKB", "", false); err != nil {
		t.Fatalf("a blank Secret for the same ID: %v", err)
	}
	if err := SetKeyAccessKey("volcengine", b, "AKC", "", false); err == nil {
		t.Fatal("another ID took the saved Secret")
	}
	if err := SetKeyAccessKey("volcengine", "nobody", "AKC", "SKC", false); err == nil {
		t.Fatal("a key the provider hasn't")
	}
	if err := SetKeyAccessKey("relay", "sk-a", "AKC", "SKC", false); err == nil {
		t.Fatal("a provider not on Ark took an access key")
	}
	p, _ := Find("volcengine")
	for _, k := range p.KeyList() {
		if (k.ID == b) != (k.AccessKey != nil) || k.AccessKey != nil && *k.AccessKey != (KeyAccessKeyInfo{ID: "AKB", Secret: true}) {
			t.Errorf("row %+v %+v", k, k.AccessKey)
		}
	}
	if !TakesKeyAccessKey(*p) {
		t.Error("an Ark provider takes a key's access key")
	}
	if err := SetKeyAccessKey("volcengine", "Bob", "", "", true); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("volcengine"); p.KeyAccessKeys != nil {
		t.Fatalf("clear left %+v", p.KeyAccessKeys)
	}
}

// A key's own access key goes where its key goes: to its new value when
// the key is replaced, away with the key, into a copy with the keys, from
// a sync that left it out.
func TestKeyAccessKeyFollowsItsKey(t *testing.T) {
	probeSandbox(t)
	if err := Save(Provider{ID: "volcengine", Name: "Volcengine Ark", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Key: "ark-a",
		Keys: []KeyAccount{{Name: "B1", Key: "ark-b1"}},
		KeyAccessKeys: map[string]KeyAccessKey{strings.ToUpper(KeyID("ark-b1")): {ID: " AKB ", Secret: " SKB "}, KeyID("ark-gone"): {ID: "x", Secret: "y"},
			KeyID("ark-a"): {ID: "half"}}}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("volcengine")
	if len(p.KeyAccessKeys) != 1 || p.KeyAccessKeys[KeyID("ark-b1")] != (KeyAccessKey{ID: "AKB", Secret: "SKB"}) {
		t.Fatalf("saved %+v", p.KeyAccessKeys)
	}
	if _, _, err := ReplaceKey("volcengine", KeyID("ark-b1"), "ark-b2"); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("volcengine")
	if p.KeyAccessKeys[KeyID("ark-b2")].ID != "AKB" || len(p.KeyAccessKeys) != 1 {
		t.Fatalf("after replace %+v", p.KeyAccessKeys)
	}
	in := *p
	in.KeyAccessKeys = nil
	if got := KeepSecrets(in, *p, false); got.KeyAccessKeys[KeyID("ark-b2")].Secret != "SKB" {
		t.Fatalf("sync lost it: %+v", got.KeyAccessKeys)
	}
	if got := KeepSecrets(in, *p, true); got.KeyAccessKeys[KeyID("ark-b2")].Secret != "SKB" {
		t.Fatalf("a sync without keys lost it: %+v", got.KeyAccessKeys)
	}
	id, err := AddCopy(Provider{Name: "Ark 2", Chat: p.Chat}, "volcengine")
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := Find(id); c.KeyAccessKeys[KeyID("ark-b2")].Secret != "SKB" {
		t.Fatalf("copy %+v", c.KeyAccessKeys)
	}
	id, err = AddCopy(Provider{Name: "Ark 3", Chat: p.Chat, Key: "ark-c"}, "volcengine")
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := Find(id); c.KeyAccessKeys != nil {
		t.Fatalf("own-key copy %+v", c.KeyAccessKeys)
	}
	c := p.clone()
	c.KeyAccessKeys[KeyID("ark-b2")] = KeyAccessKey{ID: "changed"}
	if p.KeyAccessKeys[KeyID("ark-b2")].ID != "AKB" {
		t.Fatal("a clone shares the map")
	}
	if err := RemoveKey("volcengine", KeyID("ark-b2")); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("volcengine"); p.KeyAccessKeys != nil {
		t.Fatalf("after remove %+v", p.KeyAccessKeys)
	}
}
