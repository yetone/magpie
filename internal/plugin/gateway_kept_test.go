package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestFinishLooksAtNoPlugins: a reply ends when its run's look is long
// over. It takes the budget its request began with, and doesn't look at
// every plugin once more for it.
func TestFinishLooksAtNoPlugins(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		quiet        bool
	}{
		{"onResponse", `export function onRequest(body){return body}
export function onResponse(){}`, false},
		{"onRequest only", `export function onRequest(body){return body}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			noHurry(t)
			spec := gatewayFixture(t, tc.source)
			if err := SetOptions(spec, map[string]any{"gatewayTimeoutMs": 15000}); err != nil {
				t.Fatal(err)
			}
			run := GatewayBegin(t.Context(), []byte(`{"note":"hi"}`), GatewayContext{})
			if run == nil {
				t.Fatal("no run")
			}
			if run.Quiet != tc.quiet {
				t.Fatalf("quiet %v, want %v", run.Quiet, tc.quiet)
			}
			if run.wait != 16*time.Second {
				t.Fatalf("the run's calls may take %v, want 16s", run.wait)
			}
			lookDue(t, time.Minute)
			looks := countGatewayLooks(t)
			run.Finish(t.Context(), json.RawMessage(`{"answer":"done"}`), true, run.Body)
			if n := looks.n.Load(); n != 0 {
				t.Fatalf("the reply's end looked at the plugins %d times, want 0", n)
			}
		})
	}
}

const (
	hooked   = `{"magpie":{"hooks":"./request.js"}}`
	unhooked = `{"magpie":{"hookz":"./request.js"}}` // as long
)

// packageFile is a package.json the test writes in place, with the time
// it is given.
type packageFile struct {
	t    *testing.T
	path string
}

func (f packageFile) write(body string, at time.Time) {
	f.t.Helper()
	if err := os.WriteFile(f.path, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chtimes(f.path, at, at); err != nil {
		f.t.Fatal(err)
	}
}

// lookNext has a new look made, and says whether it found hooks.
func lookNext(t *testing.T) bool {
	t.Helper()
	lookDue(t, time.Minute)
	return HasGateway()
}

// TestLookReadsNoUnchangedPackage: the looks go by the package.json read
// before while the file is the same, whatever its options said, and see a
// change made by hand.
func TestLookReadsNoUnchangedPackage(t *testing.T) {
	sandbox(t)
	noHurry(t)
	dir := gatewayFixture(t, `export function onRequest(body){return body}`)
	f := packageFile{t, filepath.Join(dir, "package.json")}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	f.write(hooked, old)
	lookAgain()
	if !HasGateway() {
		t.Fatal("a plugin with hooks has no gateway")
	}
	// the same size and time in the same file: only a read tells them apart
	f.write(unhooked, old)
	for range 3 {
		if !lookNext(t) {
			t.Fatal("an unchanged package.json was read again")
		}
	}
	// a time of its own, as any later write gives it
	f.write(unhooked, old.Add(time.Second))
	if lookNext(t) {
		t.Fatal("a package.json written again was not read")
	}
	// another size with the time it had
	f.write(`{"magpie":{"hooks":"./request.js","options":{"gatewayTimeoutMs":15000}}}`, old.Add(time.Second))
	for range 3 {
		if !lookNext(t) {
			t.Fatal("a package.json of another size was not read")
		}
		if got := gatewayWait(); got != 16*time.Second {
			t.Fatalf("the declared timeout gives a bound of %v, want 16s", got)
		}
	}
	// gone, and there again
	if err := os.Remove(f.path); err != nil {
		t.Fatal(err)
	}
	if lookNext(t) {
		t.Fatal("a plugin with no package.json has hooks")
	}
	f.write(hooked, old)
	if !lookNext(t) {
		t.Fatal("the package.json that came back was not read")
	}
	// this magpie changed a plugin: whatever the file's time says
	f.write(unhooked, old)
	lookAgain()
	if HasGateway() {
		t.Fatal("a package.json from before magpie's own change was gone by")
	}
}

// TestLookSeesAReplacedPackage: npm gives the files it unpacks one time,
// so a package.json moved into the old one's place can have its size and
// time and still be another.
func TestLookSeesAReplacedPackage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the file's identity isn't asked for there")
	}
	sandbox(t)
	noHurry(t)
	dir := gatewayFixture(t, `export function onRequest(body){return body}`)
	f := packageFile{t, filepath.Join(dir, "package.json")}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	f.write(hooked, old)
	lookAgain()
	if !HasGateway() {
		t.Fatal("a plugin with hooks has no gateway")
	}
	beside := packageFile{t, f.path + ".new"}
	beside.write(unhooked, old)
	if err := os.Rename(beside.path, f.path); err != nil {
		t.Fatal(err)
	}
	if lookNext(t) {
		t.Fatal("the package.json moved into its place was not read")
	}
}

// TestLookReadsAPackageJustWrittenAgain: a file written within its clock's
// tick has the time of the write before, so one read just after it was
// written isn't gone by.
func TestLookReadsAPackageJustWrittenAgain(t *testing.T) {
	sandbox(t)
	noHurry(t)
	dir := gatewayFixture(t, `export function onRequest(body){return body}`)
	f := packageFile{t, filepath.Join(dir, "package.json")}
	// ahead of now: a slow machine doesn't make it an old one
	now := time.Now().Add(time.Minute).Truncate(time.Second)
	f.write(hooked, now)
	lookAgain()
	if !HasGateway() {
		t.Fatal("a plugin with hooks has no gateway")
	}
	f.write(unhooked, now)
	if lookNext(t) {
		t.Fatal("a package.json written again in the same moment was not read")
	}
}

// TestLookAtAHookFileAddedByItsPath: a plugin that is one file has no
// package.json, and is there as long as the file is.
func TestLookAtAHookFileAddedByItsPath(t *testing.T) {
	sandbox(t)
	noHurry(t)
	file := filepath.Join(t.TempDir(), "note.hooks.js")
	if err := os.WriteFile(file, []byte(`export function onRequest(body){return body}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if !lookNext(t) {
			t.Fatal("a hook file added by its path has no gateway")
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if lookNext(t) {
		t.Fatal("a hook file that is gone has a gateway")
	}
}
