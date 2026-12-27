package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// actorMarker is Codex's x-openai-actor-authorization = "magpie", which
// names the provider as OpenAI's; it is no key.
var actorMarker = regexp.MustCompile(`"?x-openai-actor-authorization"?\s*[=:]\s*"magpie"`)

// Settings → Network and sharing → Advanced → Require a key on this
// computer (mrchi110108 on X: the gateway on loopback answered any token,
// so any program on this computer could spend the user's subscriptions).
// Turned on, every agent magpie connected has the key it sends written
// anew, and keeps working: no file still sends the gateway's token or one
// naming an agent as a key, the local key is written as a key or, for an agent
// magpie writes no key for, in its address, and a key sealed where it
// can't be read back (Avibe's Model Hub, Kun's credential store, Nowledge
// Mem's, Zed's in the system's) is sealed again; none drifts. Turned off,
// every agent is back on the token, with no local key left anywhere, and
// each is still magpie's to take back (Aside refused to be set again).
func TestKeyHereRekeysEveryAgent(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, _ := codexHome(t, "", "")
	managed := claudeManaged
	claudeManaged = func() string { return filepath.Join(home, "managed-settings.json") }
	t.Cleanup(func() { claudeManaged = managed })
	var zedKey string
	cred := zedCredential
	zedCredential = func(url string) error { zedKey = agentKeyAt("zed", url); return nil }
	t.Cleanup(func() { zedCredential = cred })
	oc := filepath.Join(home, ".opencode", "bin", "opencode")
	writeFile(t, oc, "#!/bin/sh\n")
	airOpenCodeAt(t, home, oc)
	startAlma(t)
	startShelley(t)
	os.MkdirAll(filepath.Join(home, ".hanako", "agents", "hana"), 0o755)
	os.WriteFile(filepath.Join(home, ".hanako", "agents", "hana", "config.yaml"), []byte("agent:\n  name: Hana\n"), 0o644)
	craftFixture(t, home)
	os.MkdirAll(filepath.Join(home, ".astrbot", "data"), 0o755)
	os.WriteFile(filepath.Join(home, ".astrbot", "data", "cmd_config.json"), []byte(astrbotConfig), 0o644)
	qwenpawFixture(t, home)
	// Open DeepTutor, once it has made its model catalog
	deeptutorFixture(t, home)
	// Pi Roam, once it has started a Pi
	piRoamAdd(t, home, "default", "")
	setPort(t, 3591)
	var wired []*Agent
	for _, a := range All() {
		if a.Check == nil || a.Launch != nil || a.WSL != "" {
			continue
		}
		if a.Native != nil {
			if err := a.Connect(); err != nil {
				t.Fatal(err)
			}
			wired = append(wired, a)
			continue
		}
		var key, want string
		for _, g := range a.Fields {
			if g.Options == nil {
				continue
			}
			for _, o := range g.Options(a.Values()) {
				if want == "" && (o.Ref == "fake/m1" || o.Value == magpieID) {
					key, want = g.Key, o.Value
				}
			}
		}
		if want == "" {
			t.Fatalf("%s: no field takes magpie's models", a.ID)
		}
		if err := a.Apply(key, want); err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
		wired = append(wired, a)
	}
	// what magpie keeps of its own (the stash, the key's file) isn't an
	// agent's config
	theirs := func(files []string) (out []string) {
		dir := settings.Dir()
		for _, p := range files {
			if !strings.HasPrefix(p, dir+string(filepath.Separator)) {
				out = append(out, p)
			}
		}
		return out
	}
	files := theirs(filesWith(home, "127.0.0.1:3591"))
	if len(files) < 20 {
		t.Fatalf("only %d files have the gateway's address: %v", len(files), files)
	}
	tokenSent := func(p string) []string {
		b, _ := os.ReadFile(p)
		b = actorMarker.ReplaceAll(b, nil)
		var out []string
		for _, kv := range keyValues(b) {
			v := strings.TrimPrefix(kv.value, "Bearer ")
			if v == gateway.Token || strings.HasPrefix(v, gateway.Token+"-") {
				out = append(out, v)
			}
		}
		return out
	}
	// the keys sealed where no file shows them, by agent
	sealed := func() map[string]string {
		out := map[string]string{"zed": zedKey}
		under := func(dir string) bool { return strings.HasPrefix(dir, home+string(filepath.Separator)) }
		runningAvibes.Lock()
		for dir, f := range runningAvibes.at {
			if under(dir) {
				f.mu.Lock()
				if n := len(f.created); n > 0 {
					out["avibe"], _ = f.created[n-1]["key"].(string)
				}
				f.mu.Unlock()
			}
		}
		runningAvibes.Unlock()
		runningKuns.Lock()
		for dir, f := range runningKuns.at {
			if under(dir) {
				f.mu.Lock()
				out["kun"] = f.creds[magpieID]
				f.mu.Unlock()
			}
		}
		runningKuns.Unlock()
		runningMems.Lock()
		for dir, f := range runningMems.at {
			if under(dir) {
				f.mu.Lock()
				out["nowledge-mem"] = f.keys[magpieID]
				f.mu.Unlock()
			}
		}
		runningMems.Unlock()
		return out
	}
	for id, v := range sealed() {
		if v != gateway.TokenFor(id) {
			t.Fatalf("before: %s sealed %q", id, v)
		}
	}
	if gateway.LocalKeyMade() != "" {
		t.Fatal("a local key was made before it was asked for")
	}

	if rekeyed, err := SetKeyHere(true); err != nil {
		t.Fatal(err)
	} else if rekeyed != nil {
		t.Errorf("on: setting the agents again failed: %v", rekeyed)
	}
	k := gateway.LocalKeyMade()
	if !gateway.KeyHere() || !gateway.LocalKeySegment(k) {
		t.Fatalf("on: KeyHere %v, key %q", gateway.KeyHere(), k)
	}
	// every file with magpie in it, those keeping a key apart from the
	// address (Cline's providers.json, a .env) too
	for _, p := range theirs(filesWith(home, gateway.Token)) {
		if v := tokenSent(p); len(v) > 0 {
			b, _ := os.ReadFile(p)
			t.Errorf("on: %s still sends the gateway's token %v:\n%s", strings.TrimPrefix(p, home), v, b)
		}
	}
	if keyed := theirs(filesWith(home, k)); len(keyed) < 20 {
		t.Errorf("on: only %d files have the local key: %v", len(keyed), keyed)
	}
	for id, v := range sealed() {
		if v != k+"-"+id {
			t.Errorf("on: %s sealed %q", id, v)
		}
	}
	// no other account on this computer reads the key out of one, which the
	// key is asked to keep out; nor out of one an older magpie wrote, or the
	// agent has written again, as anyone's to read
	if runtime.GOOS != "windows" {
		// magpie's own local-key is in magpie's folder, which no other
		// account can open (appdir.KeepPrivate)
		keyed := slices.DeleteFunc(filesWith(home, k), func(p string) bool { return filepath.Base(p) == "local-key" })
		open := func(when string) {
			for _, p := range keyed {
				if st, err := os.Stat(p); err != nil || st.Mode().Perm()&0o077 != 0 {
					t.Errorf("%s: %s holds the local key and is %v (%v)", when, strings.TrimPrefix(p, home), st.Mode().Perm(), err)
				}
			}
		}
		open("on")
		for _, p := range keyed {
			if err := os.Chmod(p, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		SyncCatalog()
		open("after a round")
	}
	for _, a := range wired {
		if !a.Wired() {
			t.Errorf("on: %s isn't connected", a.ID)
		}
		if d := a.Drift(); d != nil {
			t.Errorf("on: %s is off: %+v", a.ID, d)
		}
	}
	if !slices.Equal(theirs(filesWith(home, "127.0.0.1:3591")), files) {
		t.Errorf("on: the files naming the gateway changed:\n%v\n%v", files, theirs(filesWith(home, "127.0.0.1:3591")))
	}

	if rekeyed, err := SetKeyHere(false); err != nil {
		t.Fatal(err)
	} else if rekeyed != nil {
		t.Errorf("off: setting the agents again failed: %v", rekeyed)
	}
	if gateway.KeyHere() {
		t.Fatal("off: a key is still asked")
	}
	if left := theirs(filesWith(home, k)); len(left) > 0 {
		t.Errorf("off: the local key is left in %v", left)
	}
	for id, v := range sealed() {
		if v != gateway.TokenFor(id) {
			t.Errorf("off: %s sealed %q", id, v)
		}
	}
	for _, a := range wired {
		if !a.Wired() {
			t.Errorf("off: %s isn't connected", a.ID)
		}
		if d := a.Drift(); d != nil {
			t.Errorf("off: %s is off: %+v", a.ID, d)
		}
	}
}

// A key magpie gave an agent while one was asked here, or before, is
// still magpie's once that is turned off or on: Aside's, Alma's, Qoder's
// and the plugged agents' ownership checks take it (Aside refused to be
// set again, "belongs to another configuration"); another key isn't.
func TestGivenKeyBothWays(t *testing.T) {
	codexHome(t, "", "")
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	k := gateway.LocalKey()
	for _, v := range []string{gateway.Token, gateway.TokenFor("aside"), k, k + "-aside"} {
		if !givenKey(v, "aside") {
			t.Errorf("%q isn't given to Aside", v)
		}
	}
	for _, v := range []string{gateway.TokenFor("aside"), k + "-aside"} {
		if !namedKey(v, "aside") {
			t.Errorf("%q isn't Aside's by name", v)
		}
	}
	// a bare shared token in Aside's provider is the user's
	// (TestHandWiredMagpieProviderSiblings/aside)
	for _, v := range []string{gateway.Token, k} {
		if namedKey(v, "aside") {
			t.Errorf("%q read as Aside's by name", v)
		}
	}
	for _, v := range []string{"", "sk-mine", k + "-alma", "local-" + strings.Repeat("0", 48) + "-aside", gateway.TokenFor("alma")} {
		if givenKey(v, "aside") || namedKey(v, "aside") {
			t.Errorf("%q read as Aside's", v)
		}
	}
}

// The addresses an agent magpie writes no key for is given: the local key
// first in the path while one is asked of this computer, and only for
// this computer's own gateway; an address written before or since reads
// as the same, and a user's proxy route doesn't.
func TestKeyedAddresses(t *testing.T) {
	codexHome(t, "", "")
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	gw := gateway.URL()
	if got := keyedV1(gw); got != gw+"/v1" {
		t.Fatalf("off: %s", got)
	}
	if got := keyedAgentURL(gw, "tinycast"); got != gw+"/agent/tinycast" {
		t.Fatalf("off: %s", got)
	}
	if keyPathAt(gw) != "" || gateway.LocalKeyMade() != "" {
		t.Fatal("off: a key in the path, or one made")
	}
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	k := gateway.LocalKey()
	if got := keyedV1(gw); got != gw+"/"+k+"/v1" {
		t.Fatalf("on: %s", got)
	}
	if got := keyedAgentURL(gw+"/", "tinycast"); got != gw+"/"+k+"/agent/tinycast" {
		t.Fatalf("on: %s", got)
	}
	if got := tinycastConnectionFor(gw).BaseURL; got != gw+"/"+k+"/agent/tinycast/v1" {
		t.Fatalf("on: Tinycast's %s", got)
	}
	// never another computer's address, which is given its own key
	for _, other := range []string{"http://192.168.1.20:3425", "https://ai.corp.example/magpie"} {
		if p := keyPathAt(other); p != "" {
			t.Errorf("%s given %q", other, p)
		}
	}
	if agentKeyAt("cline", gw) != k+"-cline" || hereKey() != k {
		t.Errorf("keys: %q %q", agentKeyAt("cline", gw), hereKey())
	}
	for _, c := range []struct {
		u, want string
		same    bool
	}{
		{gw + "/v1", gw + "/" + k + "/v1", true},
		{gw + "/" + k + "/v1/", gw + "/v1", true},
		{gw + "/local-" + strings.Repeat("ab", 24) + "/v1", gw + "/" + k + "/v1", true},
		{gw + "/route/v1", gw + "/" + k + "/v1", false},
		{gw + "/local-nothex/v1", gw + "/v1", false},
	} {
		if got := sameAddress(c.u, c.want); got != c.same {
			t.Errorf("sameAddress(%s, %s) = %v", c.u, c.want, got)
		}
	}
	// a path that is the key isn't a proxy's route (reach.go)
	if loopbackWithPath(gw+"/"+k) || !loopbackWithPath(gw+"/route") {
		t.Error("loopbackWithPath reads the key as a route, or a route as none")
	}
	// the key never goes into what the user reads
	if s := whatsOff("Tinycast", "/x/settings.json", "baseURL", "http://127.0.0.1:9/v1", keyedV1(gw)); strings.Contains(s, k) {
		t.Errorf("shown: %s", s)
	}
	if s := scienceShown(gw + "/" + k); s != gw {
		t.Errorf("Claude Science shown as %s", s)
	}
	// kept.away knows the local key as magpie's, alone and naming an
	// agent, so it never leaves it in a file that goes to another computer
	for _, v := range []string{k, "Bearer " + k, k + "-cline"} {
		if !keeping().ours(v) {
			t.Errorf("%q isn't read as magpie's", v)
		}
	}
	if keeping().ours("local-" + strings.Repeat("0", 48)) {
		t.Error("another local key read as this magpie's")
	}
}

// Codex beside its ChatGPT sign-in is given the key in its address
// (codexURL); one written before or since is magpie's own, which the sync
// writes over and the quit relay and the other homes' reader know, and a
// proxy's route of the user's own isn't.
func TestCodexKeyedAddress(t *testing.T) {
	codexHome(t, "", "")
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	gw := gateway.URL()
	at := place{}
	plain := gw + gateway.CodexPath
	if at.codexURL() != plain || !codexAtGateway(plain) {
		t.Fatalf("off: %s", at.codexURL())
	}
	if codexKeyStale(at, plain) || !codexKeyStale(at, gw+"/local-"+strings.Repeat("ab", 24)+gateway.CodexPath) {
		t.Fatal("off: the plain address is stale, or a keyed one isn't")
	}
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	k := gateway.LocalKey()
	keyed := gw + "/" + k + gateway.CodexPath
	if at.codexURL() != keyed || !codexAtGateway(keyed) || !codexAtGateway(plain) {
		t.Fatalf("on: %s", at.codexURL())
	}
	if !codexKeyStale(at, plain) || codexKeyStale(at, keyed) {
		t.Fatal("on: the plain address isn't stale, or the keyed one is")
	}
	for _, u := range []string{gw + "/route" + gateway.CodexPath, "http://192.168.1.20:3425" + gateway.CodexPath} {
		if codexKeyStale(at, u) || codexAtGateway(u) {
			t.Errorf("%s read as magpie's own", u)
		}
	}
}
