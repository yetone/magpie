package gui

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/clientapp"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A client magpie doesn't know is given a name and an icon from a
// request's details (TJHHHH on Discord: an Edge extension's and an app's
// calls were all "other", with no way to tell them apart): Usage's Agents
// list, Requests' rows and Sessions draw it by them, while the record
// keeps the client's own name. A known agent and magpie take no name, so
// a name the user gave never stands over a real agent's. "other", every
// caller magpie couldn't tell apart, takes one (TJHHHH again: a local
// app's calls were still "other"), while its records stay "other".
func TestClientLooksNameUnknownClients(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	h := Handler(nil, nil)
	call := func(srv http.Handler, method, path, body string, out any) int {
		t.Helper()
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if out != nil && w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code
	}
	const ext = "extension-bpoadfkc"
	for _, rec := range []usage.Record{
		{Agent: ext, Input: 10},
		{Agent: ext, Input: 20},
		{Agent: "codex", Input: 5},
		{Agent: "MyNotes", Input: 7},
		{Agent: "other", Input: 3},
	} {
		rec.Time, rec.Provider, rec.Model, rec.Status = time.Now(), "relay", "m1", 200
		usage.Append(rec)
	}
	names := func() map[string][2]string {
		t.Helper()
		out := map[string][2]string{}
		var u usageJSON
		if c := call(mux, "GET", "/api/usage?period=all", "", &u); c != 200 {
			t.Fatal("usage", c)
		}
		for _, g := range u.Agents {
			out["usage:"+g.ID] = [2]string{g.Name, g.Icon}
		}
		var l ledgerJSON
		if c := call(mux, "GET", "/api/usage/requests?period=all", "", &l); c != 200 {
			t.Fatal("requests", c)
		}
		for _, r := range l.Rows {
			out["row:"+r.Agent] = [2]string{r.AgentName, r.Icon}
		}
		for _, a := range looksAll() {
			if a.ID == ext || a.ID == "MyNotes" || a.ID == "codex" || a.ID == "other" {
				out["session:"+a.ID] = [2]string{a.Shared, a.Icon}
			}
		}
		return out
	}
	if got := names(); got["usage:"+ext][0] != ext || got["row:"+ext][0] != ext || got["session:"+ext][0] != "" {
		t.Fatalf("before naming: %v", got)
	}

	if c := call(h, "POST", "/api/usage/arrange", `{"look":{"client":"`+ext+`","name":"  Immersive   Translate ","icon":""}}`, nil); c != 200 {
		t.Fatal("name", c)
	}
	if l := settings.Load().ClientLooks[ext]; l.Name != "Immersive Translate" || l.Icon != "" {
		t.Fatalf("kept %+v", l)
	}
	got := names()
	for _, k := range []string{"usage:", "row:", "session:"} {
		if got[k+ext] != [2]string{"Immersive Translate", "generic"} {
			t.Errorf("%s%s drawn as %v", k, ext, got[k+ext])
		}
	}
	if got["usage:MyNotes"][0] != "MyNotes" || got["row:MyNotes"][0] != "MyNotes" {
		t.Errorf("another client named too: %v", got)
	}

	// a picture magpie keeps
	var icon struct{ Icon string }
	if c := call(h, "POST", "/api/icons/url", `{"url":"","name":"Immersive Translate","base":""}`, &icon); c != 200 || !strings.HasPrefix(icon.Icon, "file:") {
		t.Fatal("letter icon", c, icon)
	}
	if c := call(h, "POST", "/api/usage/arrange", `{"look":{"client":"`+ext+`","name":"Immersive Translate","icon":"`+icon.Icon+`"}}`, nil); c != 200 {
		t.Fatal("icon", c)
	}
	if got := names(); got["row:"+ext][1] != icon.Icon || got["usage:"+ext][1] != icon.Icon || got["session:"+ext][1] != icon.Icon {
		t.Fatalf("icon drawn as %v", got)
	}

	// refused: a known agent, magpie, an icon that isn't a picture magpie
	// keeps, no client
	for _, bad := range []string{
		`{"look":{"client":"codex","name":"Mine"}}`,
		`{"look":{"client":"Codex","name":"Mine"}}`,
		`{"look":{"client":"magpie","name":"Mine"}}`,
		`{"look":{"client":"magpie-dev","name":"Mine"}}`,
		`{"look":{"client":" ","name":"Mine"}}`,
		`{"look":{"client":"MyNotes","name":"Mine","icon":"file:../../settings.json"}}`,
		`{"look":{"client":"MyNotes","name":"Mine","icon":"file:0123456789abcdef.png"}}`,
		`{"look":{"client":"MyNotes","name":"Mine","icon":"https://example.com/x.png"}}`,
	} {
		if c := call(h, "POST", "/api/usage/arrange", bad, nil); c == 200 {
			t.Errorf("%s taken", bad)
		}
	}
	if m := settings.Load().ClientLooks; len(m) != 1 {
		t.Fatalf("a refused look was kept: %v", m)
	}

	// "other" is named and drawn by it, its records still "other"
	if c := call(h, "POST", "/api/usage/arrange", `{"look":{"client":"other","name":"My apps"}}`, nil); c != 200 {
		t.Fatal("name other", c)
	}
	got = names()
	for _, k := range []string{"usage:", "row:", "session:"} {
		if got[k+"other"] != [2]string{"My apps", "generic"} {
			t.Errorf("%sother drawn as %v", k, got[k+"other"])
		}
	}
	if _, ok := got["row:other"]; !ok {
		t.Errorf("no row of other's record: %v", got)
	}

	// one written for a known agent by hand never stands over its name
	s := settings.Load()
	s.ClientLooks["codex"] = settings.ClientLook{Name: "Mine"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := names(); got["usage:codex"][0] == "Mine" || got["row:codex"][0] == "Mine" || got["session:codex"][0] == "Mine" {
		t.Fatalf("a known agent took the user's name: %v", got)
	}

	// a name over 48 characters is cut there
	long := strings.Repeat("名", 60)
	if c := call(h, "POST", "/api/usage/arrange", `{"look":{"client":"MyNotes","name":"`+long+`"}}`, nil); c != 200 {
		t.Fatal("long", c)
	}
	if n := settings.Load().ClientLooks["MyNotes"].Name; n != strings.Repeat("名", 48) {
		t.Fatalf("long name kept as %q", n)
	}

	// a save of the Settings page keeps them, and so does a sync from
	// another computer (KeepOwn): the client names and icons are this one's
	if c := call(h, "POST", "/api/settings", `{"theme":"dark"}`, nil); c != 200 {
		t.Fatal("settings", c)
	}
	if l := settings.Load().ClientLooks[ext]; l.Name != "Immersive Translate" {
		t.Fatalf("lost on a Settings save: %v", settings.Load().ClientLooks)
	}
	from := settings.Settings{ClientLooks: map[string]settings.ClientLook{"x": {Name: "Theirs"}}}
	from.KeepOwn(settings.Load())
	if from.ClientLooks[ext].Name != "Immersive Translate" || from.ClientLooks["x"].Name != "" {
		t.Fatalf("a sync took another computer's: %v", from.ClientLooks)
	}

	// an empty name gives the client its own back
	if c := call(h, "POST", "/api/usage/arrange", `{"look":{"client":"`+ext+`","name":" "}}`, nil); c != 200 {
		t.Fatal("unname", c)
	}
	if got := names(); got["row:"+ext][0] != ext || got["usage:"+ext][0] != ext {
		t.Fatalf("after taking the name away: %v", got)
	}
}

// TJHHHH on Discord: an app found holding a caller's connection gives
// its client the name and icon the system shows it by, until the user
// gives one; the user's name and icon each win over the found one.
func TestFoundAppIsTheClientsLook(t *testing.T) {
	sandboxHome(t)
	clientapp.Remember("Local-Notes", clientapp.App{Name: "Local Notes", Icon: []byte("png")}, func([]byte) (string, error) { return "file:found.png", nil })
	clientapp.Remember("Chatbox", clientapp.App{Name: "Chatbox"}, nil)
	clientapp.Remember("codex", clientapp.App{Name: "Not Codex"}, nil)             // written by hand: a known agent keeps its name
	clientapp.Remember("Cherry-Studio", clientapp.App{Name: "Cherry Studio"}, nil) // so does an app magpie knows as an agent
	looks := func() map[string][2]string {
		out := map[string][2]string{}
		for _, l := range namedClients() {
			out[l.ID] = [2]string{l.Name, l.Icon}
		}
		return out
	}
	want := map[string][2]string{"Local-Notes": {"Local Notes", "file:found.png"}, "Chatbox": {"Chatbox", "generic"}}
	if got := looks(); !maps.Equal(got, want) {
		t.Fatalf("found looks = %v, want %v", got, want)
	}
	s := settings.Load()
	s.ClientLooks = map[string]settings.ClientLook{
		"Local-Notes": {Name: "Notes"},
		"Chatbox":     {Name: "Chatbox", Icon: "file:mine.png"},
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	want = map[string][2]string{"Local-Notes": {"Notes", "file:found.png"}, "Chatbox": {"Chatbox", "file:mine.png"}}
	if got := looks(); !maps.Equal(got, want) {
		t.Errorf("with the user's looks = %v, want %v", got, want)
	}
}

// A client that goes by the gateway key it sends is drawn with the key's
// own name and picture wherever a page shows a client (chen on Discord: a
// key's picture given on the Gateway page was the plain square on
// Masking). What the user gave the client itself still wins, a found
// app's picture stands where the key has none, and the key's secret never
// reaches the page's state.
func TestKeyIsTheClientsLook(t *testing.T) {
	sandboxHome(t)
	clientapp.Remember("Notes", clientapp.App{Name: "Notes App", Icon: []byte("png")}, func([]byte) (string, error) { return "file:found.png", nil })
	write := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(access.Path()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(access.Path(), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	looks := func() map[string][2]string {
		out := map[string][2]string{}
		for _, l := range namedClients() {
			out[l.ID] = [2]string{l.Name, l.Icon}
		}
		return out
	}
	write(`[
		{"id": "k0", "name": "Default", "icon": "openai", "lan": true, "secret": "sk-the-default-one"},
		{"id": "k1", "name": "06-New-Api", "icon": "file:key.png", "secret": "sk-the-first-one"},
		{"id": "k2", "name": "My Script", "secret": "sk-the-second-one"},
		{"id": "k3", "name": "My-Script", "icon": "file:script.png", "secret": "sk-the-third-one"},
		{"id": "k4", "name": "Notes", "secret": "sk-the-fourth-one"},
		{"id": "k5", "name": "Codex", "icon": "file:not-codex.png", "secret": "sk-the-fifth-one"}
	]`)
	id := gateway.KeyClient("My Script")
	if id == "" || id != gateway.KeyClient("My-Script") {
		t.Fatalf("My Script and My-Script are recorded as %q and %q", id, gateway.KeyClient("My-Script"))
	}
	want := map[string][2]string{
		"06-New-Api": {"06-New-Api", "file:key.png"},
		id:           {"My-Script", "file:script.png"}, // the one with a picture
		"Notes":      {"Notes", "file:found.png"},
	}
	if got := looks(); !maps.Equal(got, want) {
		t.Errorf("looks = %v, want %v", got, want)
	}

	rec := httptest.NewRecorder()
	webPageHandler(t, webHost{}, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	var st struct {
		Callers []struct{ ID, Name, Icon string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("%v: %.200s", err, rec.Body.String())
	}
	got := map[string][2]string{}
	for _, c := range st.Callers {
		got[c.ID] = [2]string{c.Name, c.Icon}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the state's callers = %v, want %v", got, want)
	}
	if strings.Contains(rec.Body.String(), "sk-the-") {
		t.Error("a key's secret is in the page's state")
	}

	s := settings.Load()
	s.ClientLooks = map[string]settings.ClientLook{"06-New-Api": {Name: "New API"}, "Notes": {Name: "Mine", Icon: "file:mine.png"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	want["06-New-Api"] = [2]string{"New API", "file:key.png"}
	want["Notes"] = [2]string{"Mine", "file:mine.png"}
	if got := looks(); !maps.Equal(got, want) {
		t.Errorf("with the user's looks = %v, want %v", got, want)
	}
}
