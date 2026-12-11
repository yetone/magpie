package provider

// YaCo on Discord (12-10): Claude's page said the sign-in was done while
// magpie's card had nothing to paste into, and a sign-in for a browser on
// another computer gave the link that ends on this computer's listener.
// The card takes what a user copies, in every shape (the whole address,
// with or without http://, the code page's address, the code on its own
// or as code#state); a sign-in for another computer gets Claude's code
// page; and a failed exchange says the page was done.

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// callbackPortOf is the port a Claude sign-in link sends the browser back
// to here.
func callbackPortOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	back, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil || back.Port() == "" {
		t.Fatalf("no callback port in %s", link)
	}
	return back.Port()
}

// printedRead waits until the sign-in has read the link Claude Code
// printed and kept its state.
func printedRead(t *testing.T, id, state string) {
	t.Helper()
	signIns.Lock()
	s := signIns.m[id]
	signIns.Unlock()
	if s == nil {
		t.Fatalf("no sign-in %s", id)
	}
	s.mu.Lock()
	cl := s.claude
	s.mu.Unlock()
	deadline := time.Now().Add(20 * time.Second)
	for {
		cl.mu.Lock()
		got := cl.codeState
		cl.mu.Unlock()
		if got == state {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the printed link's state is %q, not %q: it was never read", got, state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// refusedAtOnce pastes raw and wants it refused, without waiting on a
// sign-in it can't finish.
func refusedAtOnce(t *testing.T, id, raw string) {
	t.Helper()
	got := make(chan error, 1)
	go func() { got <- SubmitSignInCallback(id, raw) }()
	select {
	case err := <-got:
		if err == nil {
			t.Fatalf("%q was taken", raw)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%q was handed to the sign-in instead of refused", raw)
	}
}

func TestClaudePasteTakesEveryShape(t *testing.T) {
	for _, c := range []struct {
		name  string
		opens bool // Claude Code's link opened here: the card's is the listener's
		paste func(port string) string
	}{
		{"the code alone, for the opened link", true, func(string) string { return "the-code" }},
		{"the address without http://", true, func(port string) string {
			return "localhost:" + port + "/callback?code=the-code&state=st"
		}},
		{"the code page's address", true, func(string) string {
			return "https://platform.claude.com/oauth/code/callback?code=the-code&state=st"
		}},
		{"the code alone, for the printed link", false, func(string) string { return "the-code" }},
		{"the code page's address, for the printed link", false, func(string) string {
			return "https://platform.claude.com/oauth/code/callback?code=the-code&state=st"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			claudeHome(t)
			noAnthropic(t)
			fakeClaudeLogin(t, fakeClaudeAccount{email: "shape@example.com", plan: "max", refresh: "sk-ant-ort01-shape"}, "", c.opens)
			st, err := StartSignIn("claude")
			if err != nil {
				t.Fatal(err)
			}
			port := ""
			if c.opens {
				port = callbackPortOf(t, st.URL)
			}
			if err := SubmitSignInCallback(st.ID, "  "+c.paste(port)+"\n"); err != nil {
				t.Fatal(err)
			}
			if st = waitDone(t, st.ID); st.State != "done" || st.User != "shape@example.com" {
				t.Fatalf("state %+v", st)
			}
		})
	}
}

// What isn't this sign-in's is refused at once: a code#state, a code
// page's address or a listener's address with another state, a sentence.
func TestClaudePasteRefusesAnotherSignIns(t *testing.T) {
	claudeHome(t)
	noAnthropic(t)
	fakeClaudeLogin(t, fakeClaudeAccount{email: "x@example.com", plan: "max", refresh: "sk-ant-ort01-x"}, "", true)
	st, err := StartSignIn("claude")
	if err != nil {
		t.Fatal(err)
	}
	defer CancelSignIn(st.ID)
	port := callbackPortOf(t, st.URL)
	// the card shows the opened link as soon as it is read; the printed
	// one, whose state a code#state is held to, comes a moment after
	printedRead(t, st.ID, "st")
	for _, bad := range []string{
		"the-code#another",
		"https://platform.claude.com/oauth/code/callback?code=the-code&state=another",
		"http://localhost:" + port + "/callback?code=the-code&state=another",
		"https://evil.example/oauth/code/callback?code=the-code&state=st",
		"not a code",
		"",
	} {
		refusedAtOnce(t, st.ID, bad)
	}
	if cur, _ := SignInStatus(st.ID); cur.State != "waiting" {
		t.Fatalf("state %+v", cur)
	}
}

// A sign-in for a browser on another computer is given Claude's code
// page, which that computer can show, not the link that ends on this
// computer's listener; the code it shows finishes it.
func TestClaudeSignInAwayGivesTheCodePage(t *testing.T) {
	claudeHome(t)
	noAnthropic(t)
	fakeClaudeLogin(t, fakeClaudeAccount{email: "away@example.com", plan: "pro", refresh: "sk-ant-ort01-away"}, "", true)
	st, err := StartSignInWith("claude", SignInOptions{Away: true})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(st.URL)
	if !st.PasteCode || st.PasteCallback || u.Query().Get("redirect_uri") != "https://platform.claude.com/oauth/code/callback" {
		t.Fatalf("state %+v", st)
	}
	if err := SubmitSignInCallback(st.ID, "the-code#st"); err != nil {
		t.Fatal(err)
	}
	if st = waitDone(t, st.ID); st.State != "done" || st.User != "away@example.com" {
		t.Fatalf("state %+v", st)
	}

	// and on this computer it is still the opened link
	st, err = StartSignIn("claude")
	if err != nil {
		t.Fatal(err)
	}
	defer CancelSignIn(st.ID)
	if !st.PasteCallback || !strings.Contains(st.URL, "localhost") {
		t.Fatalf("state %+v", st)
	}
}

// Claude Code's token exchange failing after the browser came back: the
// browser is on Claude's success page by then, so the sign-in says the
// page was done (afterPage), with Claude Code's own words and the proxy's
// hint, for both of its wordings.
func TestClaudeFailedExchangeSaysThePageWasDone(t *testing.T) {
	for _, line := range []string{
		"Login failed: connect ECONNREFUSED 127.0.0.1:9",
		ccProxyEnded,
	} {
		t.Run(line, func(t *testing.T) {
			claudeHome(t)
			noAnthropic(t)
			exe := fakeClaudeLogin(t, fakeClaudeAccount{email: "f@example.com", plan: "max", refresh: "sk-ant-ort01-f"}, "", true)
			testenv.Program(t, filepath.Join(filepath.Dir(exe), "exchange"), "#!/bin/sh\necho \""+line+"\"\nexit 1\n")
			st, err := StartSignIn("claude")
			if err != nil {
				t.Fatal(err)
			}
			finishInBrowser(t, st, "the-code")
			st = waitDone(t, st.ID)
			if st.State != "failed" || !strings.HasPrefix(st.Error, line) {
				t.Fatalf("state %+v", st)
			}
			if b, _ := json.Marshal(st); !strings.Contains(string(b), `"afterPage":true`) {
				t.Fatalf("not said to be after the page: %s", b)
			}
		})
	}

}

// ChatGPT's sign-in takes the code on its own, code#state, and the
// address without its http://, as well as the whole address; another
// sign-in's state is refused with nothing traded.
func TestCodexPasteTakesEveryShape(t *testing.T) {
	for _, c := range []struct {
		name  string
		paste func(st SignInState) string
	}{
		{"the code alone", func(SignInState) string { return "cx" }},
		{"code#state", func(st SignInState) string {
			u, _ := url.Parse(st.URL)
			return "cx#" + u.Query().Get("state")
		}},
		{"the address without http://", func(st SignInState) string {
			return strings.TrimPrefix(callbackAddress(t, st, "cx", ""), "http://")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			claudeHome(t)
			trades := fakeCodexTokens(t, nil)
			st, err := StartSignIn("codex")
			if err != nil {
				t.Fatal(err)
			}
			defer CancelSignIn(st.ID)
			refusedAtOnce(t, st.ID, "cx#another")
			if n := trades.Load(); n != 0 {
				t.Fatalf("%d trades for another sign-in's code", n)
			}
			if err := SubmitSignInCallback(st.ID, c.paste(st)); err != nil {
				t.Fatal(err)
			}
			if st, _ = SignInStatus(st.ID); st.State != "done" || st.User != "cx@example.com" {
				t.Fatalf("state %+v", st)
			}
		})
	}
}

// ChatGPT's token endpoint unreachable once the page was done: the card
// says magpie couldn't reach it, and that the page was done, not Go's
// `Post "…": dial tcp …`.
func TestCodexUnreachableExchangeSaysSo(t *testing.T) {
	claudeHome(t)
	fakeCodexTokens(t, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	codexTokenURL = "http://" + dead + "/oauth/token"
	st, err := StartSignIn("codex")
	if err != nil {
		t.Fatal(err)
	}
	defer CancelSignIn(st.ID)
	if err := SubmitSignInCallback(st.ID, callbackAddress(t, st, "cx", "")); err == nil {
		t.Fatal("finished with no token endpoint")
	}
	st, _ = SignInStatus(st.ID)
	if st.State != "failed" || !strings.HasPrefix(st.Error, "magpie couldn't reach "+dead) {
		t.Fatalf("state %+v", st)
	}
	if b, _ := json.Marshal(st); !strings.Contains(string(b), `"afterPage":true`) {
		t.Fatalf("not said to be after the page: %s", b)
	}
}

// shortLinkClaude makes the fake `claude auth login` print what Claude
// Code 2.1.341 prints (run in a sandbox HOME, nothing signed in): the code
// page's link as claude.ai/oauth/authorize?z-<challenge>, with no state,
// before it asks Anthropic anything. Anthropic's page can't know the state
// of the link Claude Code opened, so the code it shows carries another
// after its #; Claude Code types in whatever it is given (2.1.341 sent a
// code with its own state and one with another alike to the token
// exchange), and finishes here on the page's.
func shortLinkClaude(t *testing.T, exe string) {
	t.Helper()
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	printed := "https://claude.com/cai/oauth/authorize?code=true&" + url.Values{"redirect_uri": {"https://platform.claude.com/oauth/code/callback"}, "state": {"st"}}.Encode()
	script := string(b)
	for old, now := range map[string]string{
		"visit: " + printed: "visit:\"\necho \"https://claude.ai/oauth/authorize?z-the-challenge",
		"'the-code#st'":     "'the-code#page-state'",
	} {
		if !strings.Contains(script, old) {
			t.Fatalf("the fake has no %q", old)
		}
		script = strings.Replace(script, old, now, 1)
	}
	testenv.Program(t, exe, script)
}

// altcome on Discord (12-11), magpie on a VPS seen from their own
// browser: every code Claude's page gave was refused as "isn't from this
// sign-in", as it was held to the state of the link Claude Code opened.
// It is typed in as given, as Claude Code itself does; a code alone, whose
// state no one here knows, asks for the part after its #.
func TestClaudeShortLinkCodeIsTaken(t *testing.T) {
	for _, c := range []struct {
		name  string
		paste string
	}{
		{"code#state", "the-code#page-state"},
		{"the code page's address", "https://platform.claude.com/oauth/code/callback?code=the-code&state=page-state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			claudeHome(t)
			noAnthropic(t)
			shortLinkClaude(t, fakeClaudeLogin(t, fakeClaudeAccount{email: "vps@example.com", plan: "max", refresh: "sk-ant-ort01-vps"}, "", true))
			st, err := StartSignInWith("claude", SignInOptions{Away: true})
			if err != nil {
				t.Fatal(err)
			}
			if !st.PasteCode || st.URL != "https://claude.ai/oauth/authorize?z-the-challenge" {
				t.Fatalf("state %+v", st)
			}
			refusedAtOnce(t, st.ID, "the-code")
			if err := SubmitSignInCallback(st.ID, c.paste); err != nil {
				t.Fatal(err)
			}
			if st = waitDone(t, st.ID); st.State != "done" || st.User != "vps@example.com" {
				t.Fatalf("state %+v", st)
			}
		})
	}
}
