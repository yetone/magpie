package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// #5749 (shin4; IceCodeNew's reference): a Decisions URL is kept as a
// base, a scheme given and a pasted /decisions dropped.
func TestDecisionsURLNormalized(t *testing.T) {
	for in, want := range map[string]string{
		" api.example.com/v1/ ":                  "https://api.example.com/v1",
		"http://127.0.0.1:8080/v1///":            "http://127.0.0.1:8080/v1",
		"https://api.example.com/v1/decisions/":  "https://api.example.com/v1",
		"https://api.example.com/v1/Decisions":   "https://api.example.com/v1",
		"https://api.example.com/decisions":      "https://api.example.com",
		"https://decisions":                      "https://decisions",
		"https://relay.example/openai/decisions": "https://relay.example/openai",
		"":                                       "",
	} {
		if got := normalize(Provider{ID: "test", Decisions: in}).Decisions; got != want {
			t.Errorf("normalize(%q).Decisions = %q, want %q", in, got, want)
		}
		// typed in an editor and tested before a Save, it is the same base
		if got := DecisionsBaseOf(in); got != want {
			t.Errorf("DecisionsBaseOf(%q) = %q, want %q", in, got, want)
		}
	}
	// Vertex is asked at its project's address alone
	v := normalize(Provider{ID: "v", Vertex: &Vertex{Project: "p", Location: "global"}, Decisions: "https://api.openai.com/v1"})
	if v.IsVertex() && v.Decisions != "" {
		t.Errorf("Vertex kept a Decisions URL: %q", v.Decisions)
	}
}

// magpie's default never stands for the user's: no preset fills the
// Decisions URL, so an OpenAI preset whose Chat URL the user moved to a
// relay keeps asking decisions where its chat goes, and one saved before
// the field reads back with none and asks where it did.
func TestDecisionsURLNoDefault(t *testing.T) {
	p, err := FromPreset("openai")
	if err != nil {
		t.Fatal(err)
	}
	if p.Decisions != "" || p.DecisionsBase() != p.OpenAIBase() {
		t.Fatalf("the OpenAI preset filled a Decisions URL: %q (base %q)", p.Decisions, p.DecisionsBase())
	}
	p.Key, p.Chat, p.Responses = "relay-key", "https://relay.example/v1", "https://relay.example/v1"
	if got := ptrTo(normalize(p)).DecisionsBase(); got != "https://relay.example/v1" {
		t.Fatalf("a relayed OpenAI preset asks decisions at %q", got)
	}
	var old Provider
	if err := json.Unmarshal([]byte(`{"id":"openai","preset":"openai","key":"sk","chat":"https://api.openai.com/v1"}`), &old); err != nil {
		t.Fatal(err)
	}
	old = normalize(old)
	if old.Decisions != "" || old.DecisionsBase() != old.OpenAIBase() {
		t.Fatalf("an old provider reads %q, base %q", old.Decisions, old.DecisionsBase())
	}
	if d, ok := old.OpenAIDecider(OpenAIDecision); !ok || d.Decide != "https://api.openai.com/v1" {
		t.Fatalf("an old provider's classifier: %v %+v", ok, d)
	}
	if b, _ := json.Marshal(old); strings.Contains(string(b), `"decisions"`) {
		t.Fatalf("an unset Decisions URL is written: %s", b)
	}
}

// DecisionsBase is the user's Decisions URL for an API key alone; a
// signed-in account, a plugin, Azure, another magpie and Vertex keep how
// they were asked.
func TestDecisionsBaseOwners(t *testing.T) {
	key := Provider{ID: "relay", Key: "k", Chat: "https://relay.example/v1", Decisions: "https://api.openai.com/v1"}
	if got := key.DecisionsBase(); got != "https://api.openai.com/v1" {
		t.Fatalf("a key's base %q", got)
	}
	if !key.TakesDecisions() {
		t.Fatal("a key with a Decisions URL set doesn't show it")
	}
	acct := key
	acct.Account = &Account{}
	az := key
	az.Preset = AzurePreset
	for name, p := range map[string]Provider{"a signed-in account": acct, "Azure": az} {
		if got := p.DecisionsBase(); got != p.OpenAIBase() {
			t.Errorf("%s asks decisions at %q, not %q", name, got, p.OpenAIBase())
		}
		if p.TakesDecisions() {
			t.Errorf("%s shows a Decisions URL", name)
		}
		if _, ok := p.OpenAIDecider(OpenAIDecision); ok && name == "a signed-in account" {
			t.Errorf("%s is a Decisions classifier", name)
		}
	}
	if (&Provider{ID: "relay", Key: "k", Chat: "https://relay.example/v1"}).TakesDecisions() {
		t.Error("a relay with no Decisions URL shows one")
	}
	if !(&Provider{ID: "o", Key: "k", Chat: "https://api.openai.com/v1"}).TakesDecisions() {
		t.Error("an OpenAI key doesn't show a Decisions URL")
	}
}

// A routing classifier on a key with a Decisions URL asks there, at
// {base}/decisions as /v1/decisions does, whatever host its Chat is on.
func TestDecisionsURLDecider(t *testing.T) {
	p := normalize(Provider{ID: "relay", Key: "k", Chat: "https://relay.example/v1", Decisions: "https://dec.example/openai/decisions"})
	d, ok := p.OpenAIDecider(OpenAIDecision)
	if !ok || d.DecideVia() != ViaOpenAI || p.Decides() {
		t.Fatalf("%v %+v", ok, d)
	}
	if u, err := d.DecideURL(context.Background()); err != nil || u != "https://dec.example/openai/decisions" {
		t.Fatalf("%s %v", u, err)
	}
	// a bare host is asked as given, as /v1/decisions asks DecisionsBase,
	// with no /v1 put in
	bare := normalize(Provider{ID: "relay", Key: "k", Chat: "https://relay.example/v1", Decisions: "https://dec.example"})
	if d, ok := bare.OpenAIDecider(OpenAIDecision); !ok {
		t.Fatal("a bare-host Decisions URL is no decider")
	} else if u, err := d.DecideURL(context.Background()); err != nil || u != bare.DecisionsBase()+"/decisions" {
		t.Fatalf("a bare host is asked at %s %v, /v1/decisions at %s/decisions", u, err, bare.DecisionsBase())
	}
	if _, ok := p.OpenAIDecider("gpt-6-sol"); ok {
		t.Fatal("another model is asked at the Decisions URL")
	}
}

// OpenAI's own host, given bare or with the endpoint pasted, is asked
// under its /v1 by every caller: the editor's Test and a classifier
// (DecideURL) asked /v1/decisions there, and /v1/decisions
// (DecisionsBase) asked /decisions, which OpenAI doesn't have, so a Test
// passed for an address the requests failed at.
func TestDecisionsOpenAIBareHost(t *testing.T) {
	for name, p := range map[string]Provider{
		"the chat address":   {ID: "o", Key: "k", Chat: "https://api.openai.com"},
		"the Decisions URL":  {ID: "o", Key: "k", Chat: "https://relay.example/v1", Decisions: "api.openai.com"},
		"one pasted whole":   {ID: "o", Key: "k", Chat: "https://relay.example/v1", Decisions: "https://api.openai.com/v1/decisions/"},
		"pasted without /v1": {ID: "o", Key: "k", Chat: "https://api.openai.com/v1", Decisions: "https://api.openai.com/decisions"},
	} {
		p = normalize(p)
		if got := p.DecisionsBase(); got != "https://api.openai.com/v1" {
			t.Errorf("%s: /v1/decisions asks under %q", name, got)
		}
		d, ok := p.OpenAIDecider(OpenAIDecision)
		if !ok {
			t.Errorf("%s: no decider", name)
			continue
		}
		if u, err := d.DecideURL(context.Background()); err != nil || u != p.DecisionsBase()+"/decisions" {
			t.Errorf("%s: a classifier and Test ask %q (%v), /v1/decisions %s/decisions", name, u, err, p.DecisionsBase())
		}
	}
}
