package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func forgetSilent(t *testing.T) {
	t.Helper()
	clear := func() {
		lastSilentMu.Lock()
		defer lastSilentMu.Unlock()
		lastSilent = map[string]bool{}
	}
	clear()
	t.Cleanup(clear)
}

// Update all goes on past a plugin whose registry says nothing: the others
// are updated while it still waits (#11353: they came one after another, so
// each behind it waited too).
func TestUpdateAllGoesOnBesideASilentRegistry(t *testing.T) {
	forgetSilent(t)
	n := newStandNPM(t)
	names := []string{"quiet", "a", "b", "c", "d", "e"}
	for _, name := range names {
		n.has(t, name, "1.0.0", map[string]string{"dep": "^1.0.0"})
	}
	n.has(t, "dep", "1.0.0", nil)
	standSandbox(t, n, "50")
	ctx := ctxOf(t, 100*time.Second)
	var list []string
	for _, name := range names {
		if err := install(ctx, name+"@1.0.0"); err != nil {
			t.Fatal(err)
		}
		list = append(list, `{"spec":"`+name+`"}`)
		n.has(t, name, "1.1.0", map[string]string{"dep": "^1.0.0"})
	}
	writeList(t, `{"plugins":[`+strings.Join(list, ",")+`]}`)
	old := newestOf
	t.Cleanup(func() { newestOf = old })
	newestOf = func(context.Context, string) string { return "1.1.0" }
	n.silent("quiet")

	uctx, stop := context.WithCancel(ctx)
	defer stop()
	over := make(chan error, 1)
	go func() { over <- Update(uctx) }()
	for done := 0; done < 5; time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-over:
			t.Fatalf("over at %d done: %v", done, err)
		case <-ctx.Done():
			t.Fatalf("%d of 6 done while the first waits, want 5", done)
		default:
		}
		done, _ = UpdateProgress()
	}
	for _, name := range names[1:] {
		if v := Installed(name); v != "1.1.0" {
			t.Errorf("%s is at %q, want 1.1.0", name, v)
		}
	}
	stop()
	err := <-over
	if err == nil || !strings.HasPrefix(err.Error(), "quiet: ") {
		t.Errorf("%v; want why quiet isn't", err)
	}
	for _, name := range names[1:] {
		if strings.Contains(fmt.Sprint(err), "\n"+name+": ") {
			t.Errorf("%v; want quiet's alone", err)
		}
	}
	if v := Installed("quiet"); v != "1.0.0" {
		t.Errorf("quiet is at %q, want its 1.0.0 as before", v)
	}
}

// By itself magpie asks a registry that says nothing once a round: the
// plugins after the one it said nothing for aren't asked for, and why is
// said. The next round asks again, for that one last.
func TestOneRoundAsksASilentRegistryOnce(t *testing.T) {
	forgetSilent(t)
	n, own := newStandNPM(t), newStandNPM(t)
	for _, name := range []string{"a", "b", "c"} {
		n.has(t, name, "1.0.0", nil)
	}
	own.has(t, "@own/x", "1.0.0", nil)
	standSandbox(t, n, "2")
	if err := os.WriteFile(Dir()+"/.npmrc", []byte("@own:registry="+own.URL+"/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeList(t, `{"plugins":[{"spec":"a"},{"spec":"b"},{"spec":"@own/x"},{"spec":"c"}]}`)
	ctx := ctxOf(t, 100*time.Second)
	n.silent()
	got, err := InstallMissing(OneRound(ctx))
	if got != 1 || Installed("@own/x") != "1.0.0" {
		t.Errorf("%d installed, @own/x at %q: another registry's is", got, Installed("@own/x"))
	}
	if n.askedFor("a") != 1 || n.askedFor("b") != 0 || n.askedFor("c") != 0 {
		t.Errorf("asked for %v, want a once", n.asks)
	}
	host := strings.TrimPrefix(n.URL, "http://")
	for _, name := range []string{"b", "c"} {
		if want := name + ": " + host + " sent nothing for a, so it wasn't asked for this one too"; !strings.Contains(fmt.Sprint(err), want) {
			t.Errorf("%v\nwant %q", err, want)
		}
	}

	// a alone hears nothing now: the others don't pay for it again
	n.silent("a")
	if got, err := InstallMissing(OneRound(ctx)); got != 2 || err == nil {
		t.Errorf("the next round: %d installed, %v; want b and c, and why a isn't", got, err)
	}
	for _, name := range []string{"b", "c"} {
		if v := Installed(name); v != "1.0.0" {
			t.Errorf("%s is at %q", name, v)
		}
	}
	n.answers()
	if got, err := InstallMissing(OneRound(ctx)); got != 1 || err != nil {
		t.Errorf("once it answers: %d installed, %v", got, err)
	}
}

// What makes a host quiet in a round: as many plugins as the round allows
// hearing nothing from it, with no answer in between.
func TestQuietHosts(t *testing.T) {
	forgetSilent(t)
	storeSandbox(t)
	t.Setenv("NPM_CONFIG_REGISTRY", "http://npm.test/")
	silent := &bunRunError{errors.New("bun add"), "error: Timeout downloading package manifest x"}
	refused := &bunRunError{errors.New("bun add"), "error: ConnectionRefused downloading package manifest x"}
	missing := &bunRunError{errors.New("bun add"), "error: GET http://npm.test/x - 404"}
	try := func(ctx context.Context, spec string, answer error) (asked bool) {
		err := askHost(ctx, spec, Name(spec), func() error { asked = true; return answer })
		if asked && err != answer {
			t.Errorf("%s: %v, want %v", spec, err, answer)
		}
		if !asked && (!errors.As(err, new(*hostQuiet)) || !unanswered(err) || !wentSilent(err) || whyNot(err) != "offline") {
			t.Errorf("%s wasn't asked for: %v", spec, err)
		}
		return asked
	}
	round := func(after int) context.Context { return withQuietHosts(context.Background(), after) }

	ctx := round(4)
	for _, s := range []string{"a", "b", "c", "c", "d"} {
		if !try(ctx, s, silent) {
			t.Fatalf("%s wasn't asked for", s)
		}
	}
	if try(ctx, "e", nil) {
		t.Error("asked for a fifth after four heard nothing")
	}
	if !try(ctx, "git+http://git.test/o/r.git", nil) || !try(ctx, "github:o/r", nil) {
		t.Error("another host wasn't asked")
	}

	ctx = round(1)
	try(ctx, "a", silent)
	if !try(ctx, "a", silent) {
		t.Error("the plugin it said nothing for isn't asked for again")
	}
	if try(ctx, "b", nil) {
		t.Error("asked for another plugin")
	}
	if !try(round(1), "b", nil) {
		t.Error("the next round doesn't ask")
	}

	// an answer, whatever it is, and a refusal
	ctx = round(2)
	try(ctx, "a", silent)
	try(ctx, "b", missing)
	try(ctx, "c", silent)
	try(ctx, "d", refused)
	if !try(ctx, "e", nil) {
		t.Error("quiet though it answered between")
	}
	// one the person stopped says nothing of the host
	ctx = round(1)
	sctx, stop := context.WithCancel(ctx)
	_ = askHost(sctx, "a", "a", func() error { stop(); return silent })
	if !try(ctx, "b", nil) {
		t.Error("quiet after an install that was stopped")
	}

	// a plugin's own package came, and one it depends on didn't, from
	// elsewhere
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Dir()+"/.npmrc", []byte("@own:registry=http://own.test/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx = round(1)
	try(ctx, "a", &bunRunError{errors.New("bun add"), "error: Timeout downloading tarball @own/dep@1.0.0"})
	if !try(ctx, "b", nil) || try(ctx, "@own/c", nil) {
		t.Error("the plugin's registry is quiet for the one its dependency is on")
	}
	ctx = round(1)
	try(ctx, "a", &bunRunError{errors.New("bun add"), "Cloning\nfatal: unable to access 'http://git.test/o/r.git/': Operation too slow. Less than 1 bytes/sec transferred the last 60 seconds\nerror: \"git clone\" for \"dep\" failed"})
	if !try(ctx, "b", nil) || try(ctx, "git+http://git.test/o/s.git", nil) {
		t.Error("the plugin's registry is quiet for the git server its dependency is on")
	}
}

// Those that heard nothing the last time come last, till they hear.
func TestSilentLast(t *testing.T) {
	forgetSilent(t)
	xs := []string{"a", "b", "c", "d"}
	same := func(s string) string { return s }
	asLast("a", true)
	asLast("c", true)
	if got := SilentLast(xs, same); !slices.Equal(got, []string{"b", "d", "a", "c"}) {
		t.Error(got)
	}
	asLast("a", false)
	if got := SilentLast(xs, same); !slices.Equal(got, []string{"a", "b", "d", "c"}) {
		t.Error(got)
	}
}

// A repository that takes the ask for its newest commit and never answers
// is waited for once a round too, and is "offline", not an error of git's.
func TestSilentRepositoryIsAskedOnce(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	forgetSilent(t)
	storeSandbox(t)
	n := newStandNPM(t)
	n.silent()
	old := headEach
	headEach = 2 * time.Second
	t.Cleanup(func() { headEach = old })
	ctx := OneRound(ctxOf(t, 100*time.Second))
	_, err := GitHead(ctx, "git+"+n.URL+"/o/a.git", true)
	if !errors.Is(err, context.DeadlineExceeded) || whyNot(err) != "offline" {
		t.Errorf("%v (%s)", err, whyNot(err))
	}
	select {
	case <-n.left:
	case <-time.After(10 * time.Second):
		t.Error("git still waits for the answer after it was given up on")
	}
	_, err = GitHead(ctx, "git+"+n.URL+"/o/b.git", true)
	if !errors.As(err, new(*hostQuiet)) || whyNot(err) != "offline" {
		t.Errorf("%v (%s)", err, whyNot(err))
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.asks) != 1 {
		t.Errorf("asked for %v, want one", n.asks)
	}
}

// ssh may ask for a passphrase in the terminal: in Update all those are
// updated one at a time, beside the others.
func TestUpdateAllAsksOverSSHOneAtATime(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[{"spec":"git+ssh://git@git.test/o/a.git"},{"spec":"git+ssh://git@git.test/o/b.git"},{"spec":"plug"}]}`)
	was := updateOne
	t.Cleanup(func() { updateOne = was })
	began, goOn := make(chan string, 3), make(chan struct{})
	updateOne = func(_ context.Context, spec string) error {
		began <- Name(spec)
		<-goOn
		return errors.New("not here")
	}
	over := make(chan struct{})
	go func() { defer close(over); _ = Update(ctxMinute(t)) }()
	first := []string{<-began, <-began}
	if !slices.Contains(first, "plug") {
		t.Errorf("begun together: %v", first)
	}
	select {
	case s := <-began:
		t.Errorf("begun beside %v: %s", first, s)
	case <-time.After(300 * time.Millisecond):
	}
	close(goOn)
	<-over
}
