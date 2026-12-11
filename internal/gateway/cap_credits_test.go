package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// zwm_vincent on X: a ChatGPT account with Use credits on and a 99% cap on
// its five hours, at 98% of them, had every turn refused with 429 "every
// account at its usage cap", while Codex on its own went on, on the
// account's credits. The cap held it first: ChatGPT spends credits only
// past 100%, and a turn there was learned to spend up to maxTurnSpend.
// Nothing said which window, which cap, that credits are never reached
// under it, or where that cap is. The agent's reply says all of it now,
// and the request's record carries the hold for the GUI to say in the
// reader's language.
func TestNearCapWithCreditsSaysWhy(t *testing.T) {
	srv, _ := jumpedAccount(t, 99, 87, 11)
	readSince(t, srv, 98)
	code, body := sendCodexTurn(srv)
	if code != 429 {
		t.Fatalf("at 98%% of a 99%% cap, a turn there seen to spend 11 points: %d %s", code, body)
	}
	body = errorMessage(t, body)
	for _, want := range []string{
		`is at 98% of its "5 hours" window, and its next turn would take it past its 99% cap`,
		"It is set to spend its credits, which are spent only past 100% of a window, so this cap holds it before any are",
		"Providers → the account's Usage cap",
		"magpie provider account-cap codex me@example.com <percent|off>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	c := srv.Recent()[0]
	if c.Status != 429 || c.Error != "every account at its usage cap" {
		t.Errorf("recorded %d %q", c.Status, c.Error)
	}
	h := c.CapHeld
	if h == nil {
		t.Fatalf("the call carries no hold: %+v", c)
	}
	if h.Who != "me@example.com" || h.CapWindow != "5 hours" || h.Used != 98 || h.capShare() != 99 || h.CapTurn <= 0 || h.CapOwn || h.CapSpends != "credits" {
		t.Errorf("hold %+v", *h)
	}
	if r := lastRoute(srv); r.CapHeld == nil || r.CapHeld.CapWindow != "5 hours" || r.CapHeld.CapSpends != "credits" {
		t.Errorf("route's hold %+v", r.CapHeld)
	}
}

// The reporter's caps were set by window (按窗口设上限): the five hours'
// own 99% is changed on that window's meter, not the account's Usage cap,
// and the reply says so.
func TestNearWindowCapSaysItsMeter(t *testing.T) {
	srv, _ := jumpedAccount(t, 99, 87, 11)
	readSince(t, srv, 98)
	if err := provider.SetAccountCap("codex", "me@example.com", 0); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetWindowCap("codex", "me@example.com", "5 hours", 99); err != nil {
		t.Fatal(err)
	}
	code, body := sendCodexTurn(srv)
	if code != 429 {
		t.Fatalf("at 98%% of the five hours' own 99%% cap: %d %s", code, body)
	}
	body = errorMessage(t, body)
	for _, want := range []string{
		`of its "5 hours" window`,
		"so this cap holds it before any are",
		`Providers → the account's "5 hours" meter`,
		"magpie provider account-cap codex me@example.com --window '5 hours' <percent|none>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if h := srv.Recent()[0].CapHeld; h == nil || !h.CapOwn || h.CapWindow != "5 hours" {
		t.Errorf("hold %+v", h)
	}
}

// With credits off, the cap holding it isn't keeping any from being spent,
// and the reply says nothing of credits.
func TestNearCapNoCreditsSaysNoCredits(t *testing.T) {
	srv, _ := jumpedAccount(t, 99, 87, 11)
	readSince(t, srv, 98)
	if err := provider.SetCodexCredits("me@example.com", false); err != nil {
		t.Fatal(err)
	}
	code, body := sendCodexTurn(srv)
	if code != 429 {
		t.Fatalf("%d %s", code, body)
	}
	body = errorMessage(t, body)
	if strings.Contains(body, "set to spend its credits") {
		t.Errorf("told of credits it doesn't spend: %s", body)
	}
	if h := srv.Recent()[0].CapHeld; h == nil || h.CapSpends != "" {
		t.Errorf("hold %+v", h)
	}
}

// errorMessage is the message of the error reply body, as the agent reads
// it.
func errorMessage(t *testing.T, body string) string {
	t.Helper()
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &e); err != nil || e.Error.Message == "" {
		t.Fatalf("not an error reply (%v): %s", err, body)
	}
	return e.Error.Message
}
