package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// reportFake is a Remote magpie that takes reports and answers the
// picks the follow loop asks for.
type reportFake struct {
	remotePicksFake
	rmu  sync.Mutex
	got  []provider.AgentReport
	auth []string
}

func (f *reportFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != provider.RemoteAgentReportPath {
		f.remotePicksFake.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var in provider.AgentReport
	if err := json.Unmarshal(b, &in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.rmu.Lock()
	f.got = append(f.got, in)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.rmu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (f *reportFake) reports() []provider.AgentReport {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	return append([]provider.AgentReport(nil), f.got...)
}

func resetReported() {
	reported.Lock()
	reported.look, reported.to = time.Time{}, nil
	reported.Unlock()
}

// #8318 (AGI_on_the_way on X): with the Remote magpie's switch on (off by
// default), this computer tells it, with the key it was added with, its
// name and each connected agent with the model it is set to, the remote's
// own named as the remote names it; an agent not connected here isn't
// told; it is told again on a change, not each minute; the secret that
// names this computer there is made once, kept to this account; and the
// switch turned off tells the remote to forget this computer.
func TestReportAgentsToTheRemote(t *testing.T) {
	home, _ := codexHome(t, "", "")
	resetRemoteCache()
	resetReported()
	t.Cleanup(resetRemoteCache)
	t.Cleanup(resetReported)
	fake := &reportFake{remotePicksFake: remotePicksFake{picks: map[string]map[string]string{}}}
	fake.set("claude", "model", "group/fast")
	srv := httptest.NewServer(fake)
	defer srv.Close()
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: srv.URL, Key: "secret",
		Models: []string{"group/smart", "group/fast"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"model": "opus"}`)
	ctx := context.Background()

	// off by default: nothing told, no secret made
	ReportAgents(ctx)
	if got := fake.reports(); len(got) != 0 {
		t.Fatalf("told with the switch off: %+v", got)
	}
	if _, err := os.Stat(reportSecretPath()); err == nil {
		t.Fatal("a secret was made with the switch off")
	}

	// on, Claude Code not connected: told with no agents
	SetReportAgents("office", true)
	if !ReportsAgents()["office"] {
		t.Fatal("the switch didn't turn on")
	}
	ReportAgents(ctx)
	got := fake.reports()
	if len(got) != 1 {
		t.Fatalf("told %d times: %+v", len(got), got)
	}
	r := got[0]
	if r.Device != gateway.HostName() || r.OS != runtime.GOOS || r.Version != gateway.Version || r.Off || len(r.Agents) != 0 {
		t.Errorf("told %+v", r)
	}
	if fake.auth[0] != "Bearer secret" {
		t.Errorf("sent with %q", fake.auth[0])
	}
	secret, err := os.ReadFile(reportSecretPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(secret) != r.ID+"\n" || !validSecret(r.ID) {
		t.Errorf("secret %q, told %q", secret, r.ID)
	}
	if fi, _ := os.Stat(reportSecretPath()); runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("the secret is %v", fi.Mode().Perm())
	}

	// connected to the remote's group/fast: told so, as the remote names it
	c := claude(home)
	SetConnectAgents("office", true)
	connectFromRemote([]*Agent{c}, remotePicks(ctx, 0))
	if !c.Wired() {
		t.Fatalf("not connected:\n%s", readFile(path))
	}
	reports := reportedAgents([]*Agent{c}, "office")
	if len(reports) != 1 || reports[0].Agent != "claude" || reports[0].Model != "group/fast" || !reports[0].Remote {
		t.Fatalf("Claude Code on %q reported %+v", writtenModel(path), reports)
	}

	// the same report again within the beat: not told; a change: told
	reported.Lock()
	reported.look = time.Time{}
	reported.Unlock()
	n := len(fake.reports())
	if err := tellAgents(ctx, "office", r.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if len(fake.reports()) != n {
		t.Error("told again with nothing changed")
	}
	if err := tellAgents(ctx, "office", r.ID, []*Agent{c}, false); err != nil {
		t.Fatal(err)
	}
	if got := fake.reports(); len(got) != n+1 || len(got[n].Agents) != 1 || got[n].Agents[0].Model != "group/fast" || got[n].ID != r.ID {
		t.Errorf("a change told as %+v", got[n:])
	}

	// off: the remote is told to forget this computer, by the same secret
	if err := StopReportingAgents(ctx, "office"); err != nil {
		t.Fatal(err)
	}
	if ReportsAgents()["office"] {
		t.Fatal("the switch didn't turn off")
	}
	got = fake.reports()
	if last := got[len(got)-1]; !last.Off || last.ID != r.ID || last.Device != "" || len(last.Agents) != 0 {
		t.Errorf("off told as %+v", last)
	}
	n = len(got)
	resetReported()
	ReportAgents(ctx)
	if len(fake.reports()) != n {
		t.Error("told with the switch turned off")
	}

	// on again: the same secret, not a new one
	SetReportAgents("office", true)
	if err := ReportAgentsNow(ctx, "office"); err != nil {
		t.Fatal(err)
	}
	if got := fake.reports(); got[len(got)-1].ID != r.ID {
		t.Error("a second secret was made")
	}
}

// A secret file that can't be read as one is an error, never a new
// secret: one made over it would leave this computer's entry on the
// remote behind and start another. A remote removed with its switch on is
// told nothing.
func TestReportSecretUnreadable(t *testing.T) {
	codexHome(t, "", "")
	resetReported()
	t.Cleanup(resetReported)
	if err := os.MkdirAll(filepath.Dir(reportSecretPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportSecretPath(), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := reportSecret(true); err == nil || s != "" {
		t.Errorf("a bad file gave %q, %v", s, err)
	}
	if b, _ := os.ReadFile(reportSecretPath()); string(b) != "half" {
		t.Errorf("the bad file was written over: %q", b)
	}
	if err := os.Remove(reportSecretPath()); err != nil {
		t.Fatal(err)
	}
	if err := ReportAgentsNow(context.Background(), "gone"); err != provider.ErrNoRemoteMagpie {
		t.Errorf("a remote that isn't there: %v", err)
	}
}
