package projectmask

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/uncpath"
)

// folder makes the folder of these names under a temporary one and is its path.
func folder(t *testing.T, top string, names ...string) string {
	t.Helper()
	dir := filepath.Join(append([]string{top}, names...)...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func config(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

// A folder is in a project when it is the project's folder or lies in it,
// by whole names, wherever the paths' links and dots lead.
func TestOfTellsAProjectByItsFolder(t *testing.T) {
	top := t.TempDir()
	app := folder(t, top, "a", "app")
	sub := folder(t, app, "src", "deep")
	other := folder(t, top, "a", "app2")
	folder(t, top, "a", "ap")
	file := filepath.Join(app, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	t.Chdir(app) // where a relative path would be one in it
	for _, c := range []struct {
		name, dir string
		in        bool
	}{
		{"the folder", app, true},
		{"the folder with a slash", app + sep, true},
		{"a folder in it", sub, true},
		{"back into it", other + sep + ".." + sep + "app" + sep + "src", true},
		{"one with the same beginning", other, false},
		{"one its name begins with", filepath.Join(top, "a", "ap"), false},
		{"out of it with ..", app + sep + ".." + sep + "app2", false},
		{"the folder above", filepath.Join(top, "a"), false},
		{"one that isn't there", filepath.Join(app, "gone"), false},
		{"a file", file, false},
		{"no folder", "", false},
		{"a relative one", "src", false},
		{"a home path", "~/app", false},
		{"one with a zero byte", app + "\x00", false},
		{"one with a line after it", app + "\n", false},
	} {
		want := ""
		if c.in {
			want = app
		}
		if got := Of([]string{filepath.Join(top, "elsewhere"), app}, c.dir); got != want {
			t.Errorf("%s: in %q, want %q", c.name, got, want)
		}
	}
	if got := Of(nil, app); got != "" {
		t.Errorf("no project listed: in %q", got)
	}
}

// Several folders are in a project when all of them are: one outside it, one
// that isn't there and one in another project are each enough for none.
func TestOfWantsEveryFolderInOneProject(t *testing.T) {
	top := t.TempDir()
	app, docs, out := folder(t, top, "app"), folder(t, top, "docs"), folder(t, top, "out")
	src := folder(t, app, "src")
	list := []string{docs, app}
	for _, c := range []struct {
		name string
		dirs []string
		want string
	}{
		{"the project and a folder in it", []string{app, src}, app},
		{"one folder twice", []string{src, src}, app},
		{"one outside", []string{src, out}, ""},
		{"one outside, said first", []string{out, src}, ""},
		{"one that isn't there", []string{src, filepath.Join(app, "gone")}, ""},
		{"one that is no whole path", []string{src, "src"}, ""},
		{"two projects", []string{app, docs}, ""},
		{"none", nil, ""},
	} {
		if got := Of(list, c.dirs...); got != c.want {
			t.Errorf("%s: in %q, want %q", c.name, got, c.want)
		}
	}
	// a project in another: both are in the outer one
	if got := Of([]string{src, app}, app, src); got != app {
		t.Errorf("a project in a project: in %q, want %q", got, app)
	}
}

// A link into a project is in it, one in the project that leads out of it
// isn't, and a project listed by a link is the folder the link leads to.
func TestOfFollowsLinks(t *testing.T) {
	top := t.TempDir()
	app, other := folder(t, top, "app"), folder(t, top, "other")
	folder(t, app, "src")
	link := func(to, at string) string {
		if err := os.Symlink(to, at); err != nil {
			t.Skipf("no links here: %v", err)
		}
		return at
	}
	into, out := link(app, filepath.Join(top, "into")), link(other, filepath.Join(app, "out"))
	t.Chdir(top)
	for _, c := range []struct {
		name string
		list string
		dir  string
		in   bool
	}{
		{"a link to it", app, into, true},
		{"through the link", app, filepath.Join(into, "src"), true},
		{"a link in it that leads out", app, out, false},
		{"above where a link goes", app, out + string(filepath.Separator) + "..", false},
		{"listed by a link", into, filepath.Join(app, "src"), true},
		{"listed by a link, beside it", into, other, false},
		// whose folder it would be found in isn't said
		{"a link that is no whole path", app, "into", false},
	} {
		if got := Of([]string{c.list}, c.dir) != ""; got != c.in {
			t.Errorf("%s: in %v, want %v", c.name, got, c.in)
		}
	}
}

// A path in another case is the folder where the file system says it is one,
// and another folder's where it says there are two.
func TestOfTakesCaseAsTheFileSystemDoes(t *testing.T) {
	top := t.TempDir()
	app := folder(t, top, "App")
	lower := filepath.Join(top, "app")
	_, err := os.Stat(lower)
	oneFolder := err == nil
	if !oneFolder {
		folder(t, top, "app")
	}
	if got := Of([]string{app}, lower) != ""; got != oneFolder {
		t.Errorf("app for App: in %v, want %v", got, oneFolder)
	}
	if got := Of([]string{app}, filepath.Join(top, "APP2")); got != "" {
		t.Errorf("another name: in %q", got)
	}
}

// An accent written as its own mark is the same name where the file system
// takes it so.
func TestInTakesAccentsAsTheFileSystemDoes(t *testing.T) {
	top, err := proc.RealPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder(t, top, "Caf\u00e9")
	one, two := placeOf(filepath.Join(top, "Caf\u00e9")), placeOf(filepath.Join(top, "Cafe\u0301"))
	_, err = os.Stat(two.top(len(two.names)))
	if got, same := two.in(one), err == nil; got != same {
		t.Errorf("in %v, want %v", got, same)
	}
}

// Names are compared, not only what the file system answers for the folders,
// and the drive is one of them.
func TestInComparesDriveAndNames(t *testing.T) {
	for _, c := range []struct {
		p, q place
		in   bool
	}{
		{place{"C:", []string{"w", "app", "src"}}, place{"C:", []string{"w", "app"}}, true},
		{place{"c:", []string{"w", "app"}}, place{"C:", []string{"w", "app"}}, true},
		{place{"D:", []string{"w", "app"}}, place{"C:", []string{"w", "app"}}, false},
		{place{"C:", []string{"w", "app2"}}, place{"C:", []string{"w", "app"}}, false},
		{place{"C:", []string{"w"}}, place{"C:", []string{"w", "app"}}, false},
		{place{`\\nas\work`, []string{"app"}}, place{"C:", []string{"app"}}, false},
		// two cases of a name are one folder only where the file system says so
		{place{"", []string{"nowhere here", "App"}}, place{"", []string{"nowhere here", "app"}}, false},
	} {
		if got := c.p.in(c.q); got != c.in {
			t.Errorf("%v in %v: %v, want %v", c.p, c.q, got, c.in)
		}
	}
}

// What would open far more than a project can't be listed, nor does it count
// where settings.json has it by hand.
func TestTooWideAFolder(t *testing.T) {
	top := t.TempDir()
	home := folder(t, top, "users", "me")
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	app := folder(t, home, "app")
	root := filepath.VolumeName(top) + string(filepath.Separator)
	for _, c := range []struct{ name, dir, why string }{
		{"the drive", root, "a whole drive can't go unmasked"},
		{"home", home, "your home folder can't go unmasked"},
		{"home by dots", app + string(filepath.Separator) + "..", "your home folder can't go unmasked"},
		{"the folder home is in", filepath.Join(top, "users"), "your home folder is in that folder"},
		{"a relative path", "app", "isn't a whole path"},
		{"nothing", " ", "name a project folder"},
		{"one that isn't there", filepath.Join(home, "gone"), "there is no folder"},
	} {
		if got, err := Check(c.dir); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %q, %v, want an error with %q", c.name, got, err, c.why)
		}
		if filepath.IsAbs(c.dir) {
			if got := Of([]string{c.dir}, app); got != "" {
				t.Errorf("%s listed by hand: a project in it is in %q", c.name, got)
			}
		}
	}
	if got, err := Check(app + string(filepath.Separator)); err != nil || got != app {
		t.Errorf("a project in home: %q, %v", got, err)
	}
	t.Setenv("HOME", filepath.Join(top, "nobody"))
	t.Setenv("USERPROFILE", filepath.Join(top, "nobody"))
	if _, err := Check(app); err == nil {
		t.Error("listed with the home folder unknown")
	}
	if got := Of([]string{app}, app); got != "" {
		t.Errorf("with the home folder unknown: in %q", got)
	}
}

// A share on a stranger's computer isn't opened, asked about or listed.
func TestAStrangersShareIsRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		// a path of two slashes is one of this computer's elsewhere: what
		// is refused on Windows is told by uncpath, which the test asks as
		// Windows
		was := uncpath.GOOS
		uncpath.GOOS = "windows"
		t.Cleanup(func() { uncpath.GOOS = was })
	}
	var opened atomic.Int32
	was := resolve
	resolve = func(dir string) (place, bool) {
		if strings.Contains(dir, "evil") {
			opened.Add(1)
		}
		return was(dir)
	}
	t.Cleanup(func() { resolve = was })
	const dir = `//evil.example/share/app`
	if got, err := Check(dir); err == nil {
		t.Errorf("%s: listed as %q", dir, got)
	}
	if got := Of([]string{dir}, dir); got != "" {
		t.Errorf("%s: in %q", dir, got)
	}
	if n := opened.Load(); n != 0 {
		t.Errorf("opened %d times", n)
	}
}

// A drive that stopped answering holds a request a moment, once, and is a
// project nobody is in until it answers.
func TestADriveThatStoppedAnswering(t *testing.T) {
	top := t.TempDir()
	app, stuck := folder(t, top, "app"), folder(t, top, "stuck")
	release := make(chan struct{})
	var asked atomic.Int32
	was, wait := resolve, patience
	resolve = func(dir string) (place, bool) {
		if dir == stuck {
			asked.Add(1)
			<-release
		}
		return was(dir)
	}
	patience = 50 * time.Millisecond
	gone := func() bool {
		looksMu.Lock()
		defer looksMu.Unlock()
		return len(looks) == 0
	}
	done := false
	end := func() {
		if done {
			return
		}
		done = true
		close(release)
		for !gone() {
			time.Sleep(time.Millisecond)
		}
	}
	t.Cleanup(func() {
		end()
		resolve, patience = was, wait
	})
	list := []string{stuck, app}
	for range 3 {
		if got := Of(list, stuck); got != "" {
			t.Fatalf("a folder that doesn't answer: in %q", got)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("looked at %d times at once, want 1", n)
	}
	patience = 30 * time.Second // the rest answers however busy the machine is
	most := maxLate
	maxLate = 1
	got := Of([]string{app}, app)
	maxLate = most
	if got != "" {
		t.Fatalf("looked at with as many unanswered as are waited for: in %q", got)
	}
	if got := Of(list, app); got != app {
		t.Fatalf("a project beside it: in %q", got)
	}
	end()
	if got := Of(list, stuck); got != stuck {
		t.Fatalf("answering again: in %q", got)
	}
}

// The list as a person changes it: a folder once by whatever path, and off it
// even when it is gone.
func TestAddAndRemove(t *testing.T) {
	config(t)
	top := t.TempDir()
	app, other := folder(t, top, "app"), folder(t, top, "other")
	listed := func(want ...string) {
		t.Helper()
		if got := settings.Load().UnmaskedProjects; !slices.Equal(got, want) {
			t.Fatalf("listed %q, want %q", got, want)
		}
	}
	add := func(dir, want string, had bool) {
		t.Helper()
		if got, already, err := Add(dir); err != nil || got != want || already != had {
			t.Fatalf("add %s: %q, %v, %v; want %q, %v", dir, got, already, err, want, had)
		}
	}
	add(app+string(filepath.Separator), app, false)
	add(app, app, true)
	add(filepath.Join(other, "..", "app"), app, true)
	if link := filepath.Join(top, "link"); os.Symlink(app, link) == nil {
		add(link, app, true)
	}
	add(other, other, false)
	listed(app, other)
	// a folder in a listed one is another: listed beside it, and taken off
	// alone
	sub := folder(t, other, "sub")
	if was, err := Remove(sub); err != nil || was != "" {
		t.Fatalf("remove a folder in a listed one: %q, %v", was, err)
	}
	add(sub, sub, false)
	listed(app, other, sub)
	if was, err := Remove(filepath.Join(app, "..", "other", "sub")); err != nil || was != sub {
		t.Fatalf("remove by dots: %q, %v", was, err)
	}
	listed(app, other)
	if link := filepath.Join(top, "to other"); os.Symlink(other, link) == nil {
		if was, err := Remove(link); err != nil || was != other {
			t.Fatalf("remove by a link to it: %q, %v", was, err)
		}
		listed(app)
		add(other, other, false)
		listed(app, other)
	}
	if _, _, err := Add(filepath.Join(top, "gone")); err == nil {
		t.Fatal("a folder that isn't there was listed")
	}
	listed(app, other)

	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	listed(app, other)
	if got := Of(settings.Load().UnmaskedProjects, app); got != "" {
		t.Fatalf("gone from the disk: in %q", got)
	}
	if was, err := Remove(filepath.Join(top, "nowhere")); err != nil || was != "" {
		t.Fatalf("remove one not listed: %q, %v", was, err)
	}
	listed(app, other)
	if was, err := Remove(app + string(filepath.Separator)); err != nil || was != app {
		t.Fatalf("remove one gone from the disk: %q, %v", was, err)
	}
	if was, err := Remove(other); err != nil || was != other {
		t.Fatalf("remove: %q, %v", was, err)
	}
	listed()
}

// A settings file that can't be read is unknown: nothing is written over it.
func TestAddWithSettingsUnreadable(t *testing.T) {
	config(t)
	app := folder(t, t.TempDir(), "app")
	if err := os.MkdirAll(filepath.Dir(settings.Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	const cut = `{"redact":true,"unmaskedPro`
	if err := os.WriteFile(settings.Path(), []byte(cut), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _, err := Add(app); err == nil {
		t.Errorf("listed as %q", got)
	}
	if _, err := Remove(app); err == nil {
		t.Error("removed from a list that can't be read")
	}
	if b, err := os.ReadFile(settings.Path()); err != nil || string(b) != cut {
		t.Errorf("the file was written: %q, %v", b, err)
	}
}

func TestTyped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for raw, want := range map[string]string{
		"~":         home,
		"~/work/x":  filepath.Join(home, "work", "x"),
		"~else/x":   "~else/x",
		"/work/~/x": "/work/~/x",
		"work":      "work",
	} {
		if got, err := Typed(raw); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", raw, got, err, want)
		}
	}
}
