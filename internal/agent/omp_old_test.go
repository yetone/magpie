package agent

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// With an older omp keeping max or native compaction off magpie's models,
// omp's row and magpie doctor name that omp and what is off, though the
// row's version is the newer one's (TomXPRIME on #11351 and #11363); with
// nothing kept off, neither says a word.
func TestOmpOldSaid(t *testing.T) {
	home, mine := ompHome(t, "16.3.5")
	tern := ternOmpAt(t, home, "19.8.14")
	was, resync := loginPath, ompResync
	t.Cleanup(func() { loginPath, ompResync = was, resync })
	ompResync = func() {}
	emptyRegistry(t)
	astra := func(native bool, efforts ...string) {
		t.Helper()
		p := provider.Provider{ID: "a", Name: "A", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"astra"}, NativeCompaction: native}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelEfforts("a/astra", efforts); err != nil {
			t.Fatal(err)
		}
	}
	astra(true, "high", "max")
	said := func(name string, want OmpOld) {
		t.Helper()
		c, ok := omp(home).CLI()
		if !ok {
			t.Fatalf("%s: no CLI", name)
		}
		why := ""
		for _, f := range Doctor() {
			if f.About == "omp" {
				why = f.Why
				if f.State != gateway.DoctorOK {
					t.Errorf("%s: doctor's state %q", name, f.State)
				}
			}
		}
		if want == (OmpOld{}) {
			if c.OmpOld != nil || strings.Contains(why, "models.yml, so") {
				t.Errorf("%s: the row says %+v, doctor %q, want neither", name, c.OmpOld, why)
			}
			return
		}
		if c.OmpOld == nil || *c.OmpOld != want {
			t.Errorf("%s: the row says %+v, want %+v", name, c.OmpOld, want)
		}
		at := "~" + strings.TrimPrefix(want.Path, home)
		first, what := "omp "+want.Version+" at "+at+" is too old for ", "the level max;"
		if want.Version == "" {
			first = "the version of the omp at " + at + " can't be read, and an old one doesn't take "
		}
		switch {
		case want.Max && want.Compaction:
			what = "the level max and native compaction;"
		case want.Compaction:
			what = "native compaction;"
		}
		if !strings.HasPrefix(why, first+what) || strings.Contains(why, home) {
			t.Errorf("%s: doctor says %q, want %q first and no home folder", name, why, first+what)
		}
	}
	older := func() []string { return []string{filepath.Dir(mine), filepath.Dir(tern)} }
	loginPath = older
	said("omp not on magpie", OmpOld{})
	if err := omp(home).Apply("model", "magpie/a/astra"); err != nil {
		t.Fatal(err)
	}
	// 16.3.5 takes native compaction, not max
	said("the older a terminal's", OmpOld{Path: mine, Version: "16.3.5", Max: true})
	astra(true, "high")
	said("no model has max", OmpOld{})
	astra(true, "high", "max")
	loginPath = func() []string { return []string{filepath.Dir(tern), filepath.Dir(mine)} }
	said("Tern's a terminal's", OmpOld{})

	// one that says no version, first on a terminal's PATH
	mute := filepath.Join(home, "mute", "omp")
	if runtime.GOOS == "windows" {
		mute += ".exe"
	}
	writeAll(t, map[string]string{mute: "#!/bin/sh\nexit 3\n"})
	loginPath = func() []string { return []string{filepath.Dir(mute), filepath.Dir(tern)} }
	said("a terminal's says no version", OmpOld{Path: mute, Max: true, Compaction: true})

	// 16.2.12 takes neither
	mine = ompOwnAt(t, home, "16.2.12")
	loginPath = older
	said("neither taken", OmpOld{Path: mine, Version: "16.2.12", Max: true, Compaction: true})
	astra(true, "high")
	said("native compaction alone", OmpOld{Path: mine, Version: "16.2.12", Compaction: true})
	// on Chat no omp is asked to compact natively
	if err := omp(home).Field("protocol").Set("openai-completions"); err != nil {
		t.Fatal(err)
	}
	said("on Chat", OmpOld{})
	if err := omp(home).Field("protocol").Set(""); err != nil {
		t.Fatal(err)
	}
	astra(false, "high")
	said("the switch off", OmpOld{})
	astra(false, "high", "max")
	said("the switch off, max", OmpOld{Path: mine, Version: "16.2.12", Max: true})
}

// emptyRegistry is an npm registry with no package in it, asked in place of
// npm's own: a row asks for omp's newest version too.
func emptyRegistry(t *testing.T) {
	t.Helper()
	reg := httptest.NewServer(http.NotFoundHandler())
	useRegistry(t, reg.URL)
	versions, latests = memo{}, memo{}
	t.Cleanup(func() { reg.Close(); versions, latests = memo{}, memo{} })
}

// An omp in a WSL distro is judged by its own version, not by this
// computer's, on its row and by the doctor.
func TestOmpOldSaidWSL(t *testing.T) {
	was := ompVersion
	t.Cleanup(func() {
		ompVersion = was
		versions, latests, wslProbes = memo{}, memo{}, memo{}
	})
	ompVersion = func() string { return "19.8.14" }
	syncHome(t)
	emptyRegistry(t)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"astra"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("a/astra", []string{"high", "max"}); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]string{"16.3.5": "omp 16.3.5 at ~/.local/bin/omp is too old for the level max;", "16.4.0": ""} {
		versions, latests, wslProbes = memo{}, memo{}, memo{}
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "home", "me", ".omp", "agent"), 0o755); err != nil {
			t.Fatal(err)
		}
		const bin = "/home/me/.local/bin/omp"
		fakeWSL(t, "Ubuntu\r\n", "Ubuntu\r\n", map[string]string{
			"Ubuntu": "home:/home/me\ndir:.omp\nbin:omp " + bin + "\nver:omp omp/" + v + "\nroute:default via 172.20.0.1 dev eth0\n",
		}, map[string]string{"Ubuntu": root})
		probe := wslRun
		wslRun = func(d time.Duration, args ...string) ([]byte, error) {
			if len(args) > 5 && args[0] == "-d" && args[2] == "-e" && args[3] == "sh" && args[4] == "-c" && strings.Contains(args[5], "readlink") {
				return []byte("bin:" + bin + "\nreal:" + bin + "\ncode:0\nver:omp/" + v + "\n"), nil
			}
			return probe(d, args...)
		}
		a := wslAgent(wslKindOf("omp"), wslDistros()[0])
		if err := a.Apply("model", "magpie/a/astra"); err != nil {
			t.Fatal(err)
		}
		c, ok := a.CLI()
		if !ok || c.Version != v || c.Path != bin {
			t.Fatalf("%s: CLI = %+v, %v", v, c, ok)
		}
		d := a.doctorOmpOld()
		if want == "" {
			if c.OmpOld != nil || d != nil {
				t.Errorf("%s: the row says %+v, doctor %+v, want neither", v, c.OmpOld, d)
			}
			continue
		}
		if c.OmpOld == nil || *c.OmpOld != (OmpOld{Path: bin, Version: v, Max: true}) {
			t.Errorf("%s: the row says %+v", v, c.OmpOld)
		}
		if d == nil || !strings.HasPrefix(d.words(), want) {
			t.Errorf("%s: doctor says %+v, want %q", v, d, want)
		}
	}
}

// Another omp than the last time the Agents page asked has the agents'
// lists written again, once: Max is back when the older is gone, and out
// before one installed reads the file (#11351).
func TestOmpSeenWritesAgain(t *testing.T) {
	resync := ompResync
	n := 0
	ompResync = func() { n++ }
	ompLast.told, ompLast.version = false, ""
	t.Cleanup(func() { ompResync, ompLast.told, ompLast.version = resync, false, "" })
	var got []int
	for _, v := range []string{"16.3.5", "16.3.5", "19.8.14", "19.8.14", "", "19.8.14"} {
		ompSeen(v)
		got = append(got, n)
	}
	if want := []int{0, 0, 1, 1, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("written again %v, want %v", got, want)
	}
}
