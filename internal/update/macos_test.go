package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// onMacOS is this magpie in an app on a Mac of macOS v ("" unknown).
func onMacOS(t *testing.T, v string) {
	t.Helper()
	this, app := thisMacOS, appMacOS
	thisMacOS = func() string { return v }
	appMacOS = thisMacOS
	t.Cleanup(func() { thisMacOS, appMacOS = this, app })
}

// macWorld is the site and GitHub, holding signed releases whose
// SHA256SUMS end in a line of their own.
type macWorld struct {
	feed   string
	asked  []string // the feed's queries
	agents []string // and who asked
	github []string // GitHub's paths
	rels   map[string]*Release
	newest string
	older  []string // what older=1, 2 … answer
	down   bool     // the site is unreachable
	// add makes v's release, signed, with line at the end of its sums
	add func(v, line string)
}

func newMacWorld(t *testing.T) *macWorld {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	oldKey, oldWeb, oldAPI, oldFeed := signingKey, githubWeb, githubAPI, siteFeed
	signingKey = base64.StdEncoding.EncodeToString(pub)
	w := &macWorld{rels: map[string]*Release{}}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/latest" {
			w.asked = append(w.asked, r.URL.RawQuery)
			w.agents = append(w.agents, r.UserAgent())
			if w.down {
				http.Error(rw, "down", 503)
				return
			}
			v := w.newest
			var n int
			fmt.Sscan(r.URL.Query().Get("older"), &n)
			if n > 0 && n <= len(w.older) {
				v = w.older[n-1]
			}
			json.NewEncoder(rw).Encode(w.rels[v])
			return
		}
		w.github = append(w.github, r.URL.Path)
		if r.URL.Path == "/repos/"+releaseRepo+"/releases/latest" {
			fmt.Fprintf(rw, `{"tag_name":"v%s","assets":[]}`, w.newest)
			return
		}
		if v, ok := strings.CutPrefix(r.URL.Path, "/repos/"+releaseRepo+"/releases/tags/v"); ok && w.rels[v] != nil {
			fmt.Fprintf(rw, `{"tag_name":"v%s","assets":[]}`, v)
			return
		}
		if p, ok := strings.CutPrefix(r.URL.Path, "/"+releaseRepo+"/releases/download/v"); ok {
			v, name, _ := strings.Cut(p, "/")
			if rel := w.rels[v]; rel != nil && name == "SHA256SUMS" {
				rw.Write([]byte(rel.Signed.Sums))
				return
			} else if rel != nil && name == "SHA256SUMS.sig" {
				rw.Write([]byte(rel.Signed.Sig + "\n"))
				return
			}
		}
		http.NotFound(rw, r)
	}))
	githubWeb, githubAPI, siteFeed = srv.URL, srv.URL, srv.URL+"/api/latest"
	w.feed = siteFeed
	t.Cleanup(func() {
		srv.Close()
		signingKey, githubWeb, githubAPI, siteFeed = oldKey, oldWeb, oldAPI, oldFeed
	})
	t.Setenv("MAGPIE_UPDATE_FEED", "")
	stableFor(t, "")
	quickRetries(t)
	w.add = func(v, line string) {
		h := sha256.Sum256([]byte(v))
		sums := hex.EncodeToString(h[:]) + "  magpie-darwin-arm64.zip\n" + line
		w.rels[v] = &Release{Version: v, Assets: map[string]Asset{"magpie-darwin-arm64.zip": {SHA256: hex.EncodeToString(h[:])}},
			Signed: &Signed{Sums: sums, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte("magpie release "+v+"\n"+sums)))}}
	}
	return w
}

const needs13 = "# magpie.app needs macOS 13.0 or newer; the last for an older macOS is 0.1.8100\n"

// A Mac is never handed a release whose app its macOS is too old for: it
// gets the last one that runs there, and what was passed over. One that
// runs it, one that doesn't say its version, and a release that doesn't
// say what it needs are as they were.
func TestNoReleaseTheMacIsTooOldFor(t *testing.T) {
	for _, c := range []struct {
		have, line, want string
		held             bool
	}{
		{"12.7.6", needs13, "0.1.8100", true},
		{"12", needs13, "0.1.8100", true},
		{"13.0", needs13, "0.1.8200", false},
		{"13", needs13, "0.1.8200", false},
		{"13.7.2", needs13, "0.1.8200", false},
		{"26.2", needs13, "0.1.8200", false},
		{"", needs13, "0.1.8200", false},       // not an app on a Mac, or it doesn't say
		{"twelve", needs13, "0.1.8200", false}, // can't be read
		{"10.16", needs13, "0.1.8200", false},  // any macOS since 11, asked in compatibility mode
		{"12.7.6", "", "0.1.8200", false},      // a release as they are today
		{"12.7.6", "# magpie.app needs macOS thirteen or newer; the last for an older macOS is 0.1.8100\n", "0.1.8200", false},
		{"12.7.6", "# magpie.app needs macOS 13.0 or newer\n", "0.1.8200", false},
		{"12.7.6", strings.ReplaceAll(needs13, "\n", "\r\n"), "0.1.8100", true},
	} {
		for _, from := range []string{"site", "github", "site down"} {
			t.Run(c.have+" "+from+" "+strings.TrimSpace(c.line), func(t *testing.T) {
				w := newMacWorld(t)
				w.add("0.1.8200", c.line)
				w.add("0.1.8100", "")
				w.newest, w.older, w.down = "0.1.8200", []string{"0.1.8100"}, from == "site down"
				if from == "github" {
					withSource(t, settings.UpdateSourceGitHub)
				}
				onMacOS(t, c.have)
				rel, err := Latest(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if rel.Version != c.want || (rel.Held != nil) != c.held {
					t.Fatalf("got %s, held %v; want %s, held %v", rel.Version, rel.Held, c.want, c.held)
				}
				if c.held && (rel.Held.Version != "0.1.8200" || rel.Held.Needs != "13" || rel.Held.Have != c.have) {
					t.Fatalf("held %+v", rel.Held)
				}
				if from == "site" && len(w.github) != 0 {
					t.Fatalf("GitHub was asked: %v", w.github)
				}
				if from == "github" && len(w.asked) != 0 {
					t.Fatalf("the site was asked: %v", w.asked)
				}
			})
		}
	}
}

// A Mac two steps behind steps back twice.
func TestStepsBackToTheMacsOwn(t *testing.T) {
	w := newMacWorld(t)
	w.add("0.1.9000", "# magpie.app needs macOS 14.0 or newer; the last for an older macOS is 0.1.8900\n")
	w.add("0.1.8900", needs13)
	w.add("0.1.8100", "")
	w.newest, w.older = "0.1.9000", []string{"0.1.8900", "0.1.8100"}
	onMacOS(t, "12.7.6")
	rel, err := Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "0.1.8100" || rel.Held == nil || rel.Held.Version != "0.1.9000" || rel.Held.Needs != "14" {
		t.Fatalf("got %s, held %+v", rel.Version, rel.Held)
	}
	onMacOS(t, "13.4")
	if rel, err = Latest(context.Background()); err != nil || rel.Version != "0.1.8900" {
		t.Fatalf("on 13: %+v, %v", rel, err)
	}
}

// Whatever the site answers, the release it was asked past is not given:
// a site that doesn't know the question sends the newest again, and then
// GitHub is asked for the one the signature names; where nobody has it,
// the check fails and says why.
func TestOldMacGetsAnErrorBeforeANewApp(t *testing.T) {
	w := newMacWorld(t)
	w.add("0.1.8200", needs13)
	w.add("0.1.8100", "")
	w.newest = "0.1.8200" // older answers the newest
	onMacOS(t, "12.7.6")
	rel, err := Latest(context.Background())
	if err != nil || rel.Version != "0.1.8100" {
		t.Fatalf("%+v, %v", rel, err)
	}
	delete(w.rels, "0.1.8100")
	rel, err = Latest(context.Background())
	if err == nil {
		t.Fatalf("got %+v", rel)
	}
	var h *Held
	if !errors.As(err, &h) || h.Needs != "13" {
		t.Fatalf("the reason isn't in %v", err)
	}
	// a line that names itself doesn't go round for ever
	w.add("0.1.8200", strings.Replace(needs13, "0.1.8100", "0.1.8200", 1))
	if rel, err = Latest(context.Background()); !errors.As(err, &h) {
		t.Fatalf("got %+v, %v", rel, err)
	}
}

// The feed is asked as magpie, not as Go's client, which the site takes for
// a magpie that doesn't know the line; and it is told nothing of the Mac's
// version.
func TestFeedIsAskedAsMagpie(t *testing.T) {
	w := newMacWorld(t)
	w.add("0.1.8200", needs13)
	w.add("0.1.8100", "")
	w.newest, w.older = "0.1.8200", []string{"0.1.8100"}
	stableFor(t, settings.UpdateStable)
	onMacOS(t, "12.7.6")
	if _, err := LatestIn(context.Background(), "zh"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(w.asked, " "); got != "channel=stable&lang=zh channel=stable&lang=zh&older=1" {
		t.Fatalf("asked %s", got)
	}
	if got := strings.Join(w.agents, " "); got != "magpie magpie" {
		t.Fatalf("asked as %s", got)
	}
}

func TestOlderMacOS(t *testing.T) {
	for _, c := range []struct {
		have, needs string
		want        bool
	}{
		{"12.7.6", "13.0", true}, {"13.0", "13.0", false}, {"13", "13.0.0", false}, {"13.0", "13.1", true},
		{"9.9", "10.0", true}, {"26.0", "13.0", false}, {"10.15.7", "11.0", true}, {"10.16", "13.0", false},
		{"", "13.0", false}, {"12.7", "", false}, {"12.x", "13.0", false}, {"12.7", "13.", false}, {"-1", "13.0", false},
	} {
		if got := olderMacOS(c.have, c.needs); got != c.want {
			t.Errorf("olderMacOS(%q, %q) = %v", c.have, c.needs, got)
		}
	}
}

// The Mac's own answer is a version, the one sw_vers gives.
func TestMacOSVersion(t *testing.T) {
	if runtime.GOOS != "darwin" {
		if v := macOSVersion(); v != "" {
			t.Fatalf("%q", v)
		}
		return
	}
	b, err := exec.Command("sw_vers", "-productVersion").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := macOSVersion(), strings.TrimSpace(string(b)); got != want || macOSParts(got) == nil {
		t.Fatalf("got %q, sw_vers says %q", got, want)
	}
}

// needing makes app's Info.plist ask for macOS least, signed again.
func needing(t *testing.T, app, least string) {
	t.Helper()
	p := filepath.Join(app, "Contents", "Info.plist")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(b), "</dict>", "<key>LSMinimumSystemVersion</key><string>"+least+"</string>\n</dict>", 1)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("codesign", "-s", "-", "--force", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v: %s", err, b)
	}
}

// Whatever a release says or doesn't, an app that asks for a newer macOS
// isn't staged, and nothing of it is left; the reason is a BlockedError,
// so it isn't downloaded again at every check.
func TestStageRefusesAnAppTheMacIsTooOldFor(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ditto and codesign")
	}
	for _, c := range []struct {
		have, least string
		refused     bool
	}{{"12.7.6", "13.0", true}, {"13.0", "13.0", false}, {"", "13.0", false}, {"12.7.6", "12.0", false}, {"12.7.6", "later", false}} {
		t.Run(c.have+" for "+c.least, func(t *testing.T) {
			stubUnregister(t)
			onMacOS(t, c.have)
			root := t.TempDir()
			src := filepath.Join(root, "src")
			fakeApp(t, filepath.Join(src, "magpie.app"), "2.0")
			needing(t, filepath.Join(src, "magpie.app"), c.least)
			zip := filepath.Join(root, "a.zip")
			cmd := exec.Command("ditto", "-c", "-k", "--keepParent", "magpie.app", zip)
			cmd.Dir = src
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ditto: %v: %s", err, b)
			}
			body, err := os.ReadFile(zip)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(body)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
			defer srv.Close()
			bundle := filepath.Join(root, "Applications", "magpie.app")
			fakeApp(t, bundle, "1.0")
			staged, err := Stage(context.Background(), &Release{Version: "2.0", Assets: map[string]Asset{AppAsset(): {URL: srv.URL, SHA256: hex.EncodeToString(sum[:])}}}, bundle)
			if !c.refused {
				if err != nil || staged == "" {
					t.Fatalf("%q, %v", staged, err)
				}
				return
			}
			var be *BlockedError
			if !errors.As(err, &be) {
				t.Fatalf("staged %q, %v", staged, err)
			}
			if got := err.Error(); got != "magpie 2.0 needs macOS 13 or newer, and this Mac has 12.7.6; magpie stays on the version it has" {
				t.Fatalf("said %q", got)
			}
			if _, err := os.Stat(filepath.Join(root, "Applications", ".magpie-update")); !os.IsNotExist(err) {
				t.Fatalf("the refused app is left: %v", err)
			}
		})
	}
}

// The note of a version refused for the Mac's macOS goes once the Mac has
// a newer one.
func TestBlockedForMacOSUntilItIsNewer(t *testing.T) {
	t.Cleanup(ClearBlocked)
	NoteBlocked("0.1.8200", &BlockedError{Err: heldBy("0.1.8200", "13.0", "12.7.6")})
	onMacOS(t, "12.7.6")
	if b := ReadBlocked("0.1.8100"); b == nil || b.Held == nil || b.Held.Needs != "13" || b.Held.Have != "12.7.6" {
		t.Fatalf("%+v", b)
	}
	onMacOS(t, "13.1")
	if b := ReadBlocked("0.1.8100"); b != nil {
		t.Fatalf("still refused on 13: %+v", b)
	}
	NoteBlocked("0.1.8200", &BlockedError{Err: errors.New("it quit")})
	if b := ReadBlocked("0.1.8100"); b == nil || b.Held != nil {
		t.Fatalf("another reason's note: %+v", b)
	}
}

// The user is told once for each macOS magpie comes to need.
func TestHeldIsSaidOnce(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	os.Remove(heldFile())
	for i, c := range []struct {
		v, needs string
		say      bool
	}{{"0.1.8200", "13.0", true}, {"0.1.8200", "13.0", false}, {"0.1.8300", "13.0", false}, {"0.1.9000", "14.0", true}, {"0.1.9000", "14.0", false}} {
		if got := SayHeld(&Held{Version: c.v, Needs: c.needs, Have: "12.7.6"}); got != c.say {
			t.Fatalf("%d: said %v", i, got)
		}
	}
}
