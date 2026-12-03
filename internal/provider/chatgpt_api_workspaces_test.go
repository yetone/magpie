package provider

import (
	"strings"
	"testing"
	"time"
)

// AAAblwzw on X (v0.1.5504): signed in through Sign in with ChatGPT to two
// ChatGPT Business workspaces of one email, magpie kept one account, the
// second sign-in written over the first's credentials. OpenAI binds each
// client id it issues to the user and the workspace picked, and the ID
// token's email and sub are the same in both: the client id tells them
// apart. Two registrations are two accounts; the same one signed in to
// again, or handed back by OpenAI on a new sign-in, is one.
func TestChatGPTAPIWorkspacesOfOneEmail(t *testing.T) {
	claudeHome(t)
	f := newFakeOpenAI(t)

	if st := signInVia(t, f, "oaiapp_ws1", same); st.State != "done" || st.User != "me@example.com" {
		t.Fatalf("first workspace %+v", st)
	}
	second := signInVia(t, f, "oaiapp_ws2", same)
	if second.State != "done" || second.User == "me@example.com" || !strings.HasPrefix(second.User, "me@example.com") {
		t.Fatalf("second workspace %+v", second)
	}
	saved := func() map[string]siwcCreds {
		out := map[string]siwcCreds{}
		for _, l := range readLogins() {
			if l.Agent == ChatGPTAPIID {
				c, _ := siwcSaved(l)
				out[l.User] = c
			}
		}
		return out
	}
	got := saved()
	if len(got) != 2 || got["me@example.com"].ClientID != "oaiapp_ws1" || got["me@example.com"].Refresh != "rt-1" ||
		got[second.User].ClientID != "oaiapp_ws2" || got[second.User].Refresh != "rt-2" {
		t.Fatalf("kept %+v", got)
	}
	if ls := Logins(ChatGPTAPIID); len(ls) != 2 {
		t.Fatalf("listed %+v", ls)
	}

	// the second signed in to again: its own record takes the new tokens
	if st := signInAs(t, f, second.User, "oaiapp_ws2", same); st.State != "done" || st.User != second.User {
		t.Fatalf("signed in again %+v", st)
	}
	if got := f.lastForm().Get("client_id"); got != "oaiapp_ws2" {
		t.Errorf("code traded under %q", got)
	}
	// a new sign-in OpenAI answers with the first's client id is the first
	if st := signInVia(t, f, "oaiapp_ws1", same); st.State != "done" || st.User != "me@example.com" {
		t.Fatalf("first again %+v", st)
	}
	got = saved()
	if len(got) != 2 || got["me@example.com"].ClientID != "oaiapp_ws1" || got["me@example.com"].Refresh != "rt-4" ||
		got[second.User].ClientID != "oaiapp_ws2" || got[second.User].Refresh != "rt-3" {
		t.Fatalf("after signing in again %+v", got)
	}

	// removing one revokes its own registration and leaves the other
	if err := ForgetLogin(ChatGPTAPIID, second.User); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.revoked)
		f.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.mu.Lock()
	revoked := f.revoked
	f.mu.Unlock()
	if len(revoked) != 1 || revoked[0].Get("client_id") != "oaiapp_ws2" || revoked[0].Get("token") != "rt-3" {
		t.Errorf("revoked %v", revoked)
	}
	if got := saved(); len(got) != 1 || got["me@example.com"].ClientID != "oaiapp_ws1" {
		t.Errorf("left %+v", got)
	}
}

// An account kept before this (one record by email, holding whichever
// workspace was signed in last) keeps its name and is told by its client
// id; one whose credentials can't be read is taken over by name.
func TestSIWCNameKeptBefore(t *testing.T) {
	auth := func(client string) []byte {
		return []byte(`{"clientId":"` + client + `","hostId":"h","access":"a","refresh":"r"}`)
	}
	ls := []savedLogin{
		{Agent: ChatGPTAPIID, User: "me@example.com", Auth: auth("oaiapp_old")},
		{Agent: "codex", User: "me@example.com · 2"},
	}
	for _, tt := range []struct {
		client, want string
	}{
		{"oaiapp_old", "me@example.com"},
		{"oaiapp_new", "me@example.com · 2"},
	} {
		if got := siwcName(ls, savedLogin{Agent: ChatGPTAPIID, User: "me@example.com", Auth: auth(tt.client)}); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.client, got, tt.want)
		}
	}
	broken := []savedLogin{{Agent: ChatGPTAPIID, User: "me@example.com", Auth: []byte(`{}`)}}
	if got := siwcName(broken, savedLogin{Agent: ChatGPTAPIID, User: "me@example.com", Auth: auth("oaiapp_new")}); got != "me@example.com" {
		t.Errorf("over an unreadable record: %q", got)
	}
	// other agents' names are theirs
	if got := siwcName(ls, savedLogin{Agent: "grok", User: "me@example.com", Auth: auth("oaiapp_new")}); got != "me@example.com" {
		t.Errorf("grok: %q", got)
	}
}
