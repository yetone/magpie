package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mirrorSet has the user's .npmrc name srv's /mirror/ as the registry,
// with a token for it, and that one answer the advisories as npmmirror
// does: it has no such endpoint.
func mirrorSet(t *testing.T, f *fakeAdvisories, srv *httptest.Server) {
	t.Helper()
	t.Setenv("NPM_CONFIG_REGISTRY", srv.URL+"/mirror/")
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	rc := "//" + strings.TrimPrefix(srv.URL, "http://") + "/mirror/:_authToken=mirror-token\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".npmrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.noBulkAt = "/mirror"
	f.mu.Unlock()
}

// A mirror set as the user's own registry can't say what is malware, so
// npm's own is asked, without the mirror's token: a clean version is
// clean and a flagged one is flagged, and GitHub isn't needed for either.
// It was GitHub alone that was asked, and refused everything once its 60
// requests an hour were used (Blues and tuke on Discord).
func TestMirrorWithoutAdvisoriesHasNPMAsked(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, srv := serveAdvisories(t, malPkg+"@"+malVer)
	f.down(false, true)
	mirrorSet(t, f, srv)
	if err := CheckVersion(ctxMinute(t), malPkg, cleanVer); err != nil {
		t.Errorf("npm says it is clean: %v", err)
	}
	var me *MalwareError
	if err := CheckVersion(ctxMinute(t), malPkg, malVer); !errors.As(err, &me) {
		t.Errorf("npm flags it: %v, want a MalwareError", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	mirror := "/mirror" + bulkPath
	if !slices.Equal(f.paths, []string{mirror, bulkPath, mirror, bulkPath}) {
		t.Errorf("asked at %q, want the mirror and then npm's own, each time", f.paths)
	}
	if !slices.Equal(f.auths, []string{"Bearer mirror-token", "", "Bearer mirror-token", ""}) {
		t.Errorf("asked with %q, want the token at the mirror alone", f.auths)
	}
	if len(f.gh) > 0 {
		t.Errorf("GitHub was asked of %q", f.gh)
	}
}

// When none can say, the reason names all three.
func TestMirrorNPMAndGitHubDownSaysEach(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, srv := serveAdvisories(t)
	f.down(true, true)
	mirrorSet(t, f, srv)
	var ue *AdvisoryUnknownError
	if err := CheckVersion(ctxMinute(t), malPkg, cleanVer); !errors.As(err, &ue) {
		t.Fatalf("%v, want an AdvisoryUnknownError", err)
	}
	// the statuses with their words: a port can spell 404 (#11582)
	if why := ue.Err.Error(); strings.Count(why, "503 Service Unavailable") != 2 || strings.Count(why, "404 Not Found") != 1 {
		t.Errorf("the reason is %q, want the mirror's 404 and the 503 of npm's and GitHub's", why)
	}
}

// A scope's own registry is not one npm's stands behind: its packages'
// names aren't sent there when it can't say.
func TestScopeRegistryIsNotFollowedByNPM(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, srv := serveAdvisories(t)
	f.noBulkAt = "/corp"
	t.Setenv("NPM_CONFIG_REGISTRY", "")
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".npmrc"), []byte("@corp:registry="+srv.URL+"/corp/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckVersion(ctxMinute(t), "@corp/plugin", "1.0.0"); err != nil {
		t.Fatalf("GitHub says it is clean: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.paths, []string{"/corp" + bulkPath}) {
		t.Errorf("asked at %q, want the scope's registry alone", f.paths)
	}
}

// GitHub is asked of many packages in one request, and each flagged one is
// found among them: a search of the market asks of every hit it has, and
// one request a hit used up the hour's.
func TestGitHubIsAskedOfManyAtOnce(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	f, _ := serveAdvisories(t, "pkg-007@1.0.7", "@s/pkg-101@1.0.101")
	f.down(true, false)
	want := map[string]string{}
	for i := range 130 {
		n := fmt.Sprintf("pkg-%03d", i)
		if i > 100 {
			n = "@s/" + n
		}
		want[n] = fmt.Sprintf("1.0.%d", i)
	}
	flagged, unknown := MalwareOf(ctxMinute(t), want)
	if len(unknown) > 0 {
		t.Errorf("unknown: %v", unknown)
	}
	if len(flagged) != 2 || flagged["pkg-007"].Version != "1.0.7" || flagged["@s/pkg-101"].Version != "1.0.101" {
		t.Errorf("flagged %v, want pkg-007 and @s/pkg-101", flagged)
	}
	if f.ghAsks != 2 || len(f.gh) != 130 {
		t.Errorf("GitHub was asked of %d packages in %d requests, want 130 in 2", len(f.gh), f.ghAsks)
	}
}

// One advisory may cover several of the packages asked while the version
// of one of them is clean, and the list doesn't say which was meant: each
// is asked again alone, so the clean one isn't called malware.
func TestAdvisoryOfSeveralPackagesIsSettledEach(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	serveAdvisories(t)
	const both = `[{"ghsa_id":"GHSA-aaaa-bbbb-cccc","type":"malware","summary":"Malware in a and b","vulnerabilities":[{"package":{"name":"a"}},{"package":{"name":"b"}}]}]`
	for _, c := range []struct {
		name    string
		answers map[string]string // by what is asked
		want    []string
	}{
		{"both named", map[string]string{"a@1.0.0,b@2.0.0,c@3.0.0": both, "a@1.0.0": both, "b@2.0.0": "[]"}, []string{"a"}},
		{"none named", map[string]string{"a@1.0.0,b@2.0.0,c@3.0.0": `[{"ghsa_id":"GHSA-aaaa-bbbb-cccc","type":"malware","summary":"Malware"}]`,
			"a@1.0.0": "[]", "b@2.0.0": `[{"ghsa_id":"GHSA-aaaa-bbbb-cccc","type":"malware","summary":"Malware"}]`, "c@3.0.0": "[]"}, []string{"b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			forgetAdvisories()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a, ok := c.answers[r.URL.Query().Get("affects")]
				if r.Method != "GET" || !ok {
					http.Error(w, "down", http.StatusServiceUnavailable)
					return
				}
				w.Write([]byte(a))
			}))
			defer srv.Close()
			advisoryBulk, advisoryGitHub = srv.URL+bulkPath, srv.URL
			flagged, unknown := MalwareOf(ctxMinute(t), map[string]string{"a": "1.0.0", "b": "2.0.0", "c": "3.0.0"})
			var got []string
			for n := range flagged {
				got = append(got, n)
			}
			if !slices.Equal(got, c.want) || len(unknown) > 0 {
				b, _ := json.Marshal(flagged)
				t.Errorf("flagged %s, unknown %v; want %v", b, unknown, c.want)
			}
		})
	}
}
