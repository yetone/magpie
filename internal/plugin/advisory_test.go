package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The reporter's case (Stephen_Liam_ on X): magpie-privacy-cn 0.2.2, a
// privacy plugin the Plugins page finds through npm's search, is malware
// (GHSA-wq6g-hg93-jv76), and magpie installed it as any other. The answers
// in testdata/advisory are npm's bulk endpoint and GitHub's advisory
// database for it, as they gave them on 2026-12-22; 0.2.1 is clean in both.
const (
	malPkg   = "magpie-privacy-cn"
	malVer   = "0.2.2"
	cleanVer = "0.2.1"
	malGHSA  = "GHSA-wq6g-hg93-jv76"
)

// fakeAdvisories is npm's bulk advisory endpoint (any path ending in
// /bulk: npm's own, or a registry of the user's) and GitHub's advisory
// database, for one test. Each name@version in flagged is answered as the
// reporter's package was, the others as clean; a down one answers 503.
type fakeAdvisories struct {
	mu               sync.Mutex
	flagged          map[string]bool
	bulkDown, ghDown bool
	bulk, gh         []string // name@version asked, by where
	ghAsks           int      // requests GitHub was asked in
	paths, auths     []string // the bulk asks' paths and Authorization
	// a path with no bulk endpoint, which answers as npmmirror does
	noBulkAt string
}

func (f *fakeAdvisories) asked() (bulk, gh []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.bulk), slices.Clone(f.gh)
}

func (f *fakeAdvisories) down(bulk, gh bool) {
	f.mu.Lock()
	f.bulkDown, f.ghDown = bulk, gh
	f.mu.Unlock()
}

// serveAdvisories has magpie ask a fakeAdvisories, with nothing it was
// told before kept.
func serveAdvisories(t *testing.T, flagged ...string) (*fakeAdvisories, *httptest.Server) {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", "advisory", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var bulkAns map[string][]map[string]any
	if err := json.Unmarshal(read("bulk-magpie-privacy-cn-0.2.2.json"), &bulkAns); err != nil {
		t.Fatal(err)
	}
	ghAns := string(read("github-magpie-privacy-cn-0.2.2.json"))
	f := &fakeAdvisories{flagged: map[string]bool{}}
	for _, nv := range flagged {
		f.flagged[nv] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/bulk") && r.Method == "POST" {
			var want map[string][]string
			if err := json.NewDecoder(r.Body).Decode(&want); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			f.paths = append(f.paths, r.URL.Path)
			f.auths = append(f.auths, r.Header.Get("Authorization"))
			if f.noBulkAt != "" && strings.HasPrefix(r.URL.Path, f.noBulkAt) {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(`{"error":"[NOT_IMPLEMENTED] /-/npm/v1/security/* not implemented yet"}`))
				return
			}
			out := map[string]any{}
			for n, vs := range want {
				for _, v := range vs {
					f.bulk = append(f.bulk, n+"@"+v)
					if f.flagged[n+"@"+v] {
						a := maps.Clone(bulkAns[malPkg][0])
						a["title"], a["vulnerable_versions"] = "Malware in "+n, "="+v
						out[n] = []any{a}
					}
				}
			}
			if f.bulkDown {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			json.NewEncoder(w).Encode(out)
			return
		}
		if r.URL.Path == "/advisories" {
			affects := strings.Split(r.URL.Query().Get("affects"), ",")
			f.gh = append(f.gh, affects...)
			f.ghAsks++
			if f.ghDown || r.URL.Query().Get("type") != "malware" {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			out := []json.RawMessage{}
			for _, nv := range affects {
				if !f.flagged[nv] {
					continue
				}
				at := strings.LastIndex(nv, "@")
				var one []json.RawMessage
				if err := json.Unmarshal([]byte(strings.NewReplacer(malPkg, nv[:at], "= "+malVer, "= "+nv[at+1:]).Replace(ghAns)), &one); err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				out = append(out, one...)
			}
			json.NewEncoder(w).Encode(out)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	bulk, gh, inTests := advisoryBulk, advisoryGitHub, advisoryInTests
	advisoryBulk, advisoryGitHub, advisoryInTests = srv.URL+bulkPath, srv.URL+"/advisories", true
	forgetAdvisories()
	t.Cleanup(func() {
		advisoryBulk, advisoryGitHub, advisoryInTests = bulk, gh, inTests
		forgetAdvisories()
	})
	return f, srv
}

func forgetAdvisories() {
	advisories.Lock()
	advisories.clean, advisories.bad = nil, nil
	advisories.Unlock()
}

// bunAdds is what the fake bun was asked to add, from its log.
func bunAdds(t *testing.T, dir string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "bun.log"))
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if a, ok := strings.CutPrefix(l, "add --ignore-scripts "); ok {
			out = append(out, a)
		}
	}
	return out
}

// An exact version an advisory calls malware is never installed: refused
// before Bun runs, by every route that installs (they all reach
// installOnce: Add, AddExact, Update, a preset, a moved subscription's,
// InstallMissing). The clean version beside it installs as before.
func TestMalwareVersionIsNeverInstalled(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	dir := os.Getenv("HOME") // depsSandbox's, where bun.log is
	f, _ := serveAdvisories(t, malPkg+"@"+malVer)
	_, err := AddExact(ctxMinute(t), malPkg+"@"+malVer)
	var me *MalwareError
	if !errors.As(err, &me) {
		t.Fatalf("add of %s@%s: %v, want a MalwareError", malPkg, malVer, err)
	}
	if me.ID != malGHSA || me.URL != "https://github.com/advisories/"+malGHSA || me.Package != malPkg || me.Version != malVer {
		t.Errorf("refused with %+v, want the reporter's advisory", me.Malware)
	}
	if adds := bunAdds(t, dir); len(adds) > 0 {
		t.Fatalf("bun was asked to add %q", adds)
	}
	if _, ok := depsOf(t)[malPkg]; ok || len(Load().Plugins) > 0 {
		t.Fatalf("installed anyway: deps %v, list %v", depsOf(t), Load().Plugins)
	}
	if _, err := AddExact(ctxMinute(t), malPkg+"@"+cleanVer); err != nil {
		t.Fatalf("the clean %s: %v", cleanVer, err)
	}
	if v, _ := installedVersion(malPkg); v != cleanVer {
		t.Fatalf("installed %q, want %s", v, cleanVer)
	}
	if bulk, _ := f.asked(); !slices.Equal(bulk, []string{malPkg + "@" + malVer, malPkg + "@" + cleanVer}) {
		t.Errorf("npm's advisories asked of %q", bulk)
	}
}

// A tag or a range is checked at the version Bun installed: npm's newest
// couldn't be asked first, the newest turned out to be the flagged one,
// and it is taken out again, the version before put back in package.json.
func TestMalwareInstalledByTagIsTakenOut(t *testing.T) {
	depsSandbox(t, map[string]string{malPkg: malPkg + "@" + cleanVer}, `{"plugins":[{"spec":"`+malPkg+`@`+cleanVer+`"}]}`)
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusBadGateway) })
	serveAdvisories(t, malPkg+"@"+malVer)
	t.Setenv("MAGPIE_FAKE_BUN_LATEST", malVer)
	_, err := AddExact(ctxMinute(t), malPkg+"@latest")
	var me *MalwareError
	if !errors.As(err, &me) || me.Version != malVer {
		t.Fatalf("add at latest: %v, want a MalwareError for %s", err, malVer)
	}
	if d := depsOf(t); d[malPkg] != malPkg+"@"+cleanVer {
		t.Fatalf("package.json has %q, want the version before", d[malPkg])
	}
	if v, _ := installedVersion(malPkg); v == malVer {
		t.Fatalf("the flagged copy is still in node_modules")
	}
	if l := Load().Plugins; len(l) != 1 || l[0].Spec != malPkg+"@"+cleanVer {
		t.Fatalf("list %v, want the entry before", l)
	}
}

// When npm's bulk endpoint can't answer, GitHub's advisory database is
// asked; when neither can, the version is unknown and isn't installed (a
// failed read never reads as clean). Asked again once one answers: an
// unknown answer isn't kept.
func TestUnknownAdvisoryBlocksTheInstall(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	dir := os.Getenv("HOME") // depsSandbox's, where bun.log is
	f, _ := serveAdvisories(t, malPkg+"@"+malVer)
	f.down(true, false)
	var me *MalwareError
	if _, err := AddExact(ctxMinute(t), malPkg+"@"+malVer); !errors.As(err, &me) || me.ID != malGHSA {
		t.Fatalf("bulk down: %v, want GitHub's MalwareError", err)
	}
	f.down(true, true)
	_, err := AddExact(ctxMinute(t), malPkg+"@"+cleanVer)
	var ue *AdvisoryUnknownError
	if !errors.As(err, &ue) {
		t.Fatalf("both down: %v, want an AdvisoryUnknownError", err)
	}
	if adds := bunAdds(t, dir); len(adds) > 0 {
		t.Fatalf("bun was asked to add %q", adds)
	}
	f.down(false, false)
	if _, err := AddExact(ctxMinute(t), malPkg+"@"+cleanVer); err != nil {
		t.Fatalf("back up: %v", err)
	}
	if _, gh := f.asked(); !slices.Equal(gh, []string{malPkg + "@" + malVer, malPkg + "@" + cleanVer}) {
		t.Errorf("GitHub asked of %q", gh)
	}
}

// A plugin installed at a version flagged since is turned off, the flag
// kept for the page across restarts, and it can't be switched on again
// while it is at that version. An unknown answer later turns nothing back
// on. Updated to a clean version, it is no longer flagged.
func TestInstalledMalwareIsTurnedOff(t *testing.T) {
	depsSandbox(t, map[string]string{malPkg: malPkg + "@" + malVer, "magpie-x": "magpie-x@1.0.0"},
		`{"plugins":[{"spec":"`+malPkg+`@`+malVer+`"},{"spec":"magpie-x@1.0.0"}]}`)
	f, _ := serveAdvisories(t, malPkg+"@"+malVer)
	if err := CheckInstalled(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bulk, _ := f.asked(); len(bulk) != 2 {
		t.Errorf("asked %q, want both plugins in one ask", bulk)
	}
	offOf := func() map[string]bool {
		out := map[string]bool{}
		for _, e := range Load().Plugins {
			out[Name(e.Spec)] = e.Off
		}
		return out
	}
	if o := offOf(); !o[malPkg] || o["magpie-x"] {
		t.Fatalf("off: %v, want only %s", o, malPkg)
	}
	fl := Flagged()
	if m := fl[malPkg+"@"+malVer]; m.ID != malGHSA || len(fl) != 1 {
		t.Fatalf("Flagged() = %v", fl)
	}
	var me *MalwareError
	if err := SetOff(malPkg, false); !errors.As(err, &me) {
		t.Fatalf("switching it on: %v, want a MalwareError", err)
	}
	if !offOf()[malPkg] {
		t.Fatal("switched on")
	}
	// kept across a restart: nothing remembered in memory
	forgetAdvisories()
	f.down(true, true)
	if err := CheckInstalled(context.Background()); err == nil {
		t.Error("an unknown answer said nothing")
	}
	if Flagged()[malPkg+"@"+malVer].ID != malGHSA || !offOf()[malPkg] {
		t.Fatal("an unknown answer took the flag back")
	}
	f.down(false, false)
	// updated to the clean version since
	depsSandbox(t, map[string]string{malPkg: malPkg + "@" + cleanVer}, `{"plugins":[{"spec":"`+malPkg+`@`+cleanVer+`","off":true}]}`)
	if err := CheckInstalled(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(Flagged()) != 0 {
		t.Fatalf("still flagged at %s: %v", cleanVer, Flagged())
	}
	if err := SetOff(malPkg, false); err != nil {
		t.Fatalf("switching the clean one on: %v", err)
	}
}

// A search hit at a flagged version is marked with its advisory; the
// clean 0.2.1 of plugin-npm-kind's fixture isn't.
func TestSearchMarksMalware(t *testing.T) {
	n := kindFixture(t)
	n.serve(t)
	serveAdvisories(t, "magpie-kind-agent@1.0.0")
	hits, err := Search(context.Background(), "plugin")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, h := range hits {
		switch h.Package {
		case "magpie-kind-agent":
			seen++
			if h.Malware == nil || h.Malware.ID != malGHSA {
				t.Errorf("flagged hit: %+v", h.Malware)
			}
		case malPkg:
			seen++
			if h.Malware != nil {
				t.Errorf("%s %s marked: %+v", malPkg, h.Version, h.Malware)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("hits %v", hits)
	}
}

// A registry of the user's own is asked for the advisories, as npm audit
// asks it, never npm's: #8233's company network blocks npm's.
func TestOwnRegistryIsAskedForAdvisories(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, srv := serveAdvisories(t, malPkg+"@"+malVer)
	t.Setenv("NPM_CONFIG_REGISTRY", srv.URL+"/own/")
	// the token the user's .npmrc keeps for it goes with the ask
	rc := "//" + strings.TrimPrefix(srv.URL, "http://") + "/own/:_authToken=own-token\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".npmrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	advisoryBulk = "http://127.0.0.1:1/never" + bulkPath
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := CheckVersion(ctx, malPkg, malVer); err == nil {
		t.Fatal("not flagged")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.paths, []string{"/own" + bulkPath}) || len(f.gh) > 0 {
		t.Fatalf("bulk asked at %q, GitHub %q; want the user's registry alone", f.paths, f.gh)
	}
	if !slices.Equal(f.auths, []string{"Bearer own-token"}) {
		t.Errorf("asked with %q, want the .npmrc's token", f.auths)
	}
}
