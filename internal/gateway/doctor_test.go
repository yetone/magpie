package gateway

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// connects stands in for netproxy.Connect, so nothing leaves the test, and
// keeps the addresses tried. A host in fail takes no connection.
func connects(t *testing.T, fail ...string) func() []string {
	t.Helper()
	var mu sync.Mutex
	var tried []string
	was := connectTo
	t.Cleanup(func() { connectTo = was })
	connectTo = func(_ context.Context, u *url.URL) (*url.URL, error) {
		mu.Lock()
		defer mu.Unlock()
		tried = append(tried, u.String())
		if slices.Contains(fail, u.Hostname()) {
			return nil, errors.New("connection refused")
		}
		return nil, nil
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Sorted(slices.Values(tried))
	}
}

// doctored is what the server finds of check for about, "" for the check as
// a whole. More than one is an error: a thing is told once.
func doctored(t *testing.T, fs []Finding, check, about string) Finding {
	t.Helper()
	var got []Finding
	for _, f := range fs {
		if f.Check == check && f.About == about {
			got = append(got, f)
		}
	}
	if len(got) != 1 {
		b, _ := json.MarshalIndent(fs, "", " ")
		t.Fatalf("%d findings of %s %q\n%s", len(got), check, about, b)
	}
	return got[0]
}

// restKeys rests p's keys at at (0 for the first) for an hour, and says
// until when.
func restKeys(t *testing.T, id string, at ...int) time.Time {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).Round(time.Second)
	seats := (&doctorLook{now: time.Now()}).seats(*p)
	restingUntil.Lock()
	defer restingUntil.Unlock()
	for _, i := range at {
		k := seats[i].restKey()
		restingUntil.m[k] = until
		restingUntil.note[k] = Rest{Why: failRate, By: "retry-after", Status: 429, Key: k}
	}
	return until
}

func doctorProvider(t *testing.T, id string, more func(*provider.Provider)) {
	t.Helper()
	p := provider.Provider{ID: id, Name: strings.ToUpper(id), Key: id + "-key-one", Chat: "https://" + id + ".example/v1?token=" + id + "-in-query", Models: []string{"m", "n"}}
	if more != nil {
		more(&p)
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}

// One key resting while another can serve is said and is fine. A provider
// whose every key rests is a problem, and so is each model only it has,
// until the first is back. What a provider's fallback can serve is served
// (#10922).
func TestDoctorSeatsAndModels(t *testing.T) {
	fresh(t)
	tried := connects(t)
	two := func(p *provider.Provider) { p.Keys = append(p.Keys, provider.KeyAccount{Key: p.ID + "-key-two"}) }
	doctorProvider(t, "half", two)
	doctorProvider(t, "none", two)
	doctorProvider(t, "leans", func(p *provider.Provider) { p.Fallback = []string{"half/m"} })
	restKeys(t, "half", 0)
	until := restKeys(t, "none", 0, 1)
	restKeys(t, "leans", 0)
	if err := provider.SaveGroup(provider.Group{ID: "down", Name: "Down", Members: []string{"none/m"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "fine", Name: "Fine", Members: []string{"none/m", "half/m", "gone/x"}}); err != nil {
		t.Fatal(err)
	}
	fs := New().Doctor(context.Background(), false)

	f := doctored(t, fs, "accounts", "half")
	if f.State != DoctorOK || f.Why != "1 of its 2 keys can serve now" {
		t.Errorf("one key of two resting: %+v", f)
	}
	if len(f.Accounts) != 2 || f.Accounts[0].Can != "no" || f.Accounts[1].Can != "yes" || !strings.HasPrefix(f.Accounts[0].Why, "resting") || f.Accounts[0].Until == nil {
		t.Errorf("its keys: %+v", f.Accounts)
	}
	f = doctored(t, fs, "accounts", "none")
	if f.State != DoctorProblem || f.Why != "none of its keys can serve now" || f.Until == nil || !f.Until.Equal(until) {
		t.Errorf("every key resting: %+v", f)
	}
	f = doctored(t, fs, "models", "none")
	if f.State != DoctorProblem || !strings.HasPrefix(f.Why, "none of its 2 models can be served: resting") {
		t.Errorf("its models: %+v", f)
	}
	if f = doctored(t, fs, "models", "half"); f.State != DoctorOK || f.Why != "" {
		t.Errorf("half's models: %+v", f)
	}
	if f = doctored(t, fs, "models", "leans"); f.State != DoctorOK || f.Why != "2 of its 2 models can be served, 2 by a fallback alone" {
		t.Errorf("served by its fallback: %+v", f)
	}
	if f = doctored(t, fs, "models", "group/down"); f.State != DoctorProblem || f.Until == nil {
		t.Errorf("a group whose one model rests: %+v", f)
	}
	if f = doctored(t, fs, "models", "group/fine"); f.State != DoctorOK || f.Why != "gone/x in it is gone" {
		t.Errorf("a group with a member gone: %+v", f)
	}
	// and each provider's address was tried once, told without its query
	if got := tried(); len(got) != 3 {
		t.Errorf("tried %q", got)
	}
	if f = doctored(t, fs, "reach", "half"); f.State != DoctorOK || f.Why != "https://half.example directly" {
		t.Errorf("its address: %+v", f)
	}
}

// A provider held because its budget can't be checked serves no one, which
// is a problem and not an unknown (#11204), and one kept to some agents says
// which.
func TestDoctorHeldAndKept(t *testing.T) {
	fresh(t)
	connects(t)
	doctorProvider(t, "p", nil)
	doctorProvider(t, "own", func(p *provider.Provider) { p.OnlyAgents = []string{"claude", "codex"} })
	fs := New().Doctor(context.Background(), false)
	if f := doctored(t, fs, "accounts", "p"); f.State != DoctorOK || f.Why != "" {
		t.Errorf("before its budget: %+v", f)
	}
	if f := doctored(t, fs, "accounts", "own"); f.State != DoctorOK || f.Why != "only claude, codex may use it" {
		t.Errorf("kept to two agents: %+v", f)
	}
	budget.Forget()
	t.Cleanup(budget.Forget)
	if err := provider.SetBudget("p", "day", &provider.SpendCap{USD: 100}); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(filepath.Dir(usage.Path()), "usage-archive", "usage-000001.jsonl.gz")
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	fs = New().Doctor(context.Background(), false)
	if f := doctored(t, fs, "accounts", "p"); f.State != DoctorProblem || f.Why != LeftWords("spend_unread") {
		t.Errorf("its spend can't be read: %+v", f)
	}
	if f := doctored(t, fs, "models", "p"); f.State != DoctorProblem || !strings.Contains(f.Why, LeftWords("spend_unread")) {
		t.Errorf("its models then: %+v", f)
	}
}

// An address that takes no connection is a problem, one whose requests a
// plugin makes is unknown, and no address is told with a user, a path's
// token or a query.
func TestDoctorReach(t *testing.T) {
	fresh(t)
	connects(t, "far.example")
	doctorProvider(t, "far", func(p *provider.Provider) {
		p.Chat = "https://user:pass-in-url@far.example/tok-in-path/v1?key=in-query"
	})
	doctorProvider(t, "near", nil)
	fs := New().Doctor(context.Background(), true)
	f := doctored(t, fs, "reach", "far")
	if f.State != DoctorProblem || !strings.HasPrefix(f.Why, "https://far.example can't be reached directly: ") {
		t.Errorf("an address that takes none: %+v", f)
	}
	if f = doctored(t, fs, "reach", "near"); f.State != DoctorOK {
		t.Errorf("one that does: %+v", f)
	}
	b, _ := json.Marshal(fs)
	for _, secret := range []string{"pass-in-url", "tok-in-path", "in-query", "far-key-one", "near-key-one"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("%s is told: %s", secret, b)
		}
	}
	if r := reachPlan(provider.PluginForTest("some-plugin", "some"), nil).finding(); r.State != DoctorUnknown || !strings.HasPrefix(r.Why, "its plugin makes its requests") {
		t.Errorf("a plugin's: %+v", r)
	}
}

// No model is asked and no list or usage is read: a provider's server sees
// nothing at all, its connection stood in for.
func TestDoctorAsksNoVendor(t *testing.T) {
	fresh(t)
	connects(t)
	var asked atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Add(1) }))
	defer up.Close()
	doctorProvider(t, "p", func(p *provider.Provider) { p.Chat = up.URL + "/v1"; p.Models = nil })
	before := filesUnder(t)
	New().Doctor(context.Background(), true)
	if n := asked.Load(); n != 0 {
		t.Errorf("the provider was asked %d times", n)
	}
	if after := filesUnder(t); !slices.Equal(before, after) {
		t.Errorf("files before:\n%s\nafter:\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
}

// filesUnder is every file of the test's home and config folders, with its
// bytes and when it was written.
func filesUnder(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, root := range []string{os.Getenv("HOME"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("XDG_CACHE_HOME")} {
		err := filepath.Walk(root, func(path string, i os.FileInfo, err error) error {
			if err != nil || i.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			out = append(out, path+" "+i.ModTime().Format(time.RFC3339Nano)+" "+string(b))
			return err
		})
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	return out
}

// An account's name is told only when names are asked for, and a person's
// email or a key in a vendor's words, a provider's name or a model's id not
// then either. An ordinary id and the setup's fingerprint are told as they
// are.
func TestDoctorNames(t *testing.T) {
	fresh(t)
	connects(t)
	const secret = "sk-proj-Wn4rT7yQ2mLx9VbK3cZp"
	doctorProvider(t, "p", func(p *provider.Provider) {
		p.Name = "Plan of ann@kelvarn.io"
		p.Keys = append(p.Keys, provider.KeyAccount{Key: "second", Name: "bob@kelvarn.io"})
	})
	restKeys(t, "p", 1)
	// a model nobody can serve is told by its id
	for id, m := range map[string]string{"x": "m", "y": "carol@kelvarn.io/m", "z": secret} {
		doctorProvider(t, id, func(p *provider.Provider) { p.Models = []string{m} })
		restKeys(t, id, 0)
	}
	fs := New().Doctor(context.Background(), false)
	plain, _ := json.Marshal(fs)
	if strings.Contains(string(plain), "@kelvarn.io") || strings.Contains(string(plain), secret) {
		t.Errorf("a name or a key is told: %s", plain)
	}
	if f := doctored(t, fs, "models", "x/m"); f.State != DoctorProblem {
		t.Errorf("an ordinary id: %+v", f)
	}
	all := New().Doctor(context.Background(), true)
	named, _ := json.Marshal(all)
	for _, want := range []string{"bob@kelvarn.io", "y/carol@kelvarn.io/m", "z/" + secret} {
		if !strings.Contains(string(named), want) {
			t.Errorf("asked for, and %s not told: %s", want, named)
		}
	}
	print := func(fs []Finding) string {
		return fs[slices.IndexFunc(fs, func(f Finding) bool { return f.Check == "config" })].About
	}
	if a, b := print(fs), print(all); a != b || !strings.HasPrefix(a, "sha256:") || len(a) != len("sha256:")+64 {
		t.Errorf("the fingerprint is told as %q, and with names as %q", a, b)
	}
}

// Every text magpie doctor and magpie route tell is masked, one added later
// too, and in a copy: the trace's own route is left as it is.
func TestForReportReachesEveryText(t *testing.T) {
	const who = "ann@kelvarn.io"
	var fill func(v reflect.Value)
	fill = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			v.SetString(who)
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem())
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			fill(v.Index(0))
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Field(i).CanSet() {
					fill(v.Field(i))
				}
			}
		case reflect.Map, reflect.Interface, reflect.Array:
			t.Fatalf("maskTexts doesn't look in a %s", v.Type())
		}
	}
	var f Finding
	var r SessionRoute
	fill(reflect.ValueOf(&f).Elem())
	fill(reflect.ValueOf(&r).Elem())
	for _, x := range []struct {
		was  any
		told func() any
	}{{f, func() any { return ForReport(f) }}, {r, func() any { return r.redacted() }}} {
		was, _ := json.Marshal(x.was)
		if strings.Count(string(was), who) < 8 {
			t.Fatalf("the %T is hardly filled: %s", x.was, was)
		}
		told, _ := json.Marshal(x.told())
		if strings.Contains(string(told), "kelvarn") {
			t.Errorf("told of a %T: %s", x.was, told)
		}
		if after, _ := json.Marshal(x.was); string(after) != string(was) {
			t.Errorf("the %T it was made from was changed: %s", x.was, after)
		}
	}
}

// No model id in the catalog looks like something to mask, so doctor and
// route tell a model by the id it is asked by. Nor does a fingerprint of the
// setup, whatever its digits are.
func TestForReportLeavesIDs(t *testing.T) {
	f, err := os.Open("../catalog/bundled/api.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.NewDecoder(z).Decode(&all); err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		if id := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte{byte(i), byte(i >> 8)})); forReport(id) != id {
			t.Errorf("%s is told as %s", id, forReport(id))
		}
	}
	n := 0
	for p, of := range all {
		for m := range of.Models {
			n++
			if id := p + "/" + m; forReport(id) != id {
				t.Errorf("%s is told as %s", id, forReport(id))
			}
		}
	}
	if n < 1000 {
		t.Errorf("only %d ids were read", n)
	}
}

// A level a model lists and is sent as another is a problem; one sent as
// itself is only counted (#10878).
func TestDoctorEfforts(t *testing.T) {
	fresh(t)
	connects(t)
	doctorProvider(t, "p", nil)
	s := New()
	p, err := provider.Find("p")
	if err != nil {
		t.Fatal(err)
	}
	fs := s.doctorEfforts([]provider.Entry{{ID: "p/m", Name: "M", Provider: p, Model: "m", Efforts: []string{"low", "high"}}})
	f := doctored(t, fs, "effort", "")
	if len(fs) != 1 || f.State != DoctorOK || f.Why != "1 models list reasoning levels, and each is sent as asked" {
		t.Errorf("levels sent as listed: %+v", fs)
	}
	// the vendor has said which levels it takes, and high isn't one
	s.effortsTaken = map[string][]string{effortsTakenKey("p", "m"): {"low", "medium"}}
	fs = s.doctorEfforts([]provider.Entry{{ID: "p/m", Name: "M", Provider: p, Model: "m", Efforts: []string{"low", "high"}}})
	f = doctored(t, fs, "effort", "p/m")
	if f.State != DoctorProblem || f.Why != "it lists levels it sends as another: high as medium" {
		t.Errorf("a level sent as another: %+v", f)
	}
}

// The usage log not there yet is unknown, one that can't be written a
// problem, and so is a full disk. Looking makes no file.
func TestDoctorUsage(t *testing.T) {
	fresh(t)
	free := int64(50 << 30)
	was := diskFree
	diskFree = func(string) (int64, bool) { return free, true }
	t.Cleanup(func() { diskFree = was })
	path := usage.Path()
	if f := DoctorUsage(); f.State != DoctorUnknown || !strings.HasPrefix(f.Why, "nothing has been written to it yet") {
		t.Errorf("no log yet: %+v", f)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("looking made %s: %v", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f := DoctorUsage(); f.State != DoctorOK || f.Why != "50 GB free on its disk" {
		t.Errorf("a log that can be written: %+v", f)
	}
	free = 20 << 20
	if f := DoctorUsage(); f.State != DoctorProblem || f.Why != "only 20 MB free on its disk" {
		t.Errorf("a full disk: %+v", f)
	}
	free = 50 << 30
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil { // what no one can append to, root included
		t.Fatal(err)
	}
	if f := DoctorUsage(); f.State != DoctorProblem || strings.Contains(f.Why, filepath.Dir(path)) {
		t.Errorf("a log that can't be written: %+v", f)
	}
}

// The fingerprint is the same for the same setup and after a key, a key's
// name or the magpie version changed, and another once a model did.
func TestDoctorFingerprint(t *testing.T) {
	fresh(t)
	connects(t)
	print := func() string {
		t.Helper()
		for _, f := range New().Doctor(context.Background(), false) {
			if f.Check == "config" {
				if !strings.HasPrefix(f.About, "sha256:") || !strings.Contains(f.Why, "changed key") {
					t.Fatalf("the fingerprint: %+v", f)
				}
				return f.About
			}
		}
		t.Fatal("no fingerprint")
		return ""
	}
	set := func(key, name string, models ...string) {
		doctorProvider(t, "p", func(p *provider.Provider) {
			p.Key, p.Models = key, models
			p.Keys = []provider.KeyAccount{{Key: "second-" + key, Name: name}}
		})
	}
	set("one", "ann", "m")
	first := print()
	if again := print(); again != first {
		t.Errorf("read twice: %s, then %s", first, again)
	}
	set("two", "bob", "m")
	was := Version
	Version = was + "-next"
	t.Cleanup(func() { Version = was })
	if got := print(); got != first {
		t.Error("another key, name or version changed it")
	}
	set("two", "bob", "m", "n")
	if got := print(); got == first {
		t.Error("another model left it as it was")
	}
}

// It names every provider and account, and opens a connection to each
// address: this computer alone, no key held to a share of it, and no web
// page, not even one that can't read the answer (an image's address, which
// a browser asks for with no Origin) or one on this computer.
func TestDoctorToldHereOnly(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	tried := connects(t)
	doctorProvider(t, "p", nil)
	keys, secrets := newCaller(t, "Owner", "Held")
	if _, err := access.Update("limit-key", access.Change{Key: keys[1].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	ask := func(from, secret string, hdr ...string) int {
		r := httptest.NewRequest("GET", DoctorPath, nil)
		r.RemoteAddr, r.Host = from, "127.0.0.1:3425"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if res := w.Result(); w.Code == 200 && !DoctorAnswered(res) {
			t.Error("its answer isn't marked as doctor's own")
		}
		if w.Code != 200 && strings.Contains(w.Body.String(), "p.example") {
			t.Errorf("refused, and told: %s", w.Body)
		}
		return w.Code
	}
	for _, x := range [][]string{
		{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "image"},
		{"User-Agent", "Mozilla/5.0 (Macintosh) Safari/605"},
		{"Origin", "http://localhost:5173"},
		{"Origin", "null"},
		{"Origin", "https://evil.example"},
	} {
		if got := ask("127.0.0.1:5000", "", x...); got != 403 {
			t.Errorf("a browser (%v): %d, want 403", x, got)
		}
	}
	if got := tried(); len(got) > 0 {
		t.Errorf("a browser had connections opened: %v", got)
	}
	for _, x := range []struct {
		from, secret string
		want         int
	}{
		{"127.0.0.1:5000", "", 200}, {"127.0.0.1:5000", secrets[0], 200},
		{"127.0.0.1:5000", secrets[1], 403}, {"192.168.1.9:5000", secrets[0], 403}, {"192.168.1.9:5000", secrets[1], 403},
	} {
		if got := ask(x.from, x.secret); got != x.want {
			t.Errorf("from %s, held %v: %d, want %d", x.from, x.secret == secrets[1], got, x.want)
		}
	}
}
