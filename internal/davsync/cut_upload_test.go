package davsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// char1es_lu on X: magpie 0.1.5187 on macOS lost its line to Koofr while it
// wrote the backup, and Koofr kept a 0-byte file under the real name. On
// 0.1.5354 every auto sync still stopped on it ("is empty (0 bytes)"), and
// only `magpie webdav upload` by hand wrote over it. #8129's heal took a
// cut of this computer's own write only when the cut went past the
// backup's head; an empty file, or one cut inside the head, wasn't
// taken, and a cut under the real name meant the last whole backup was
// gone in any case.

// methods counts what a server is asked, by method.
type methods struct {
	http.Handler
	mu sync.Mutex
	n  map[string]int
}

func (m *methods) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	if m.n == nil {
		m.n = map[string]int{}
	}
	m.n[r.Method]++
	m.mu.Unlock()
	m.Handler.ServeHTTP(w, r)
}

func (m *methods) count(method string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[method]
}

// partsOn is the temporary files left in magpie's folder.
func partsOn(fake *fakeDAV) []string {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	var out []string
	for p := range fake.files {
		if strings.HasSuffix(p, tempExt) || strings.HasSuffix(p, oldTempExt) {
			out = append(out, p)
		}
	}
	return out
}

// twoComputers sets A and B up on one server, B with a change of its own
// on it, and A with a new provider not written yet.
func twoComputers(t *testing.T, hs *httptest.Server) (a, b computer) {
	t.Helper()
	bg := context.Background()
	cfg := Config{URL: hs.URL + "/dav/", User: "me", Password: "pw", Passphrase: "horse", Keys: true, Agents: true}
	a, b = newComputer(t), newComputer(t)
	a.use(t)
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := Now(bg); err != nil {
		t.Fatal(err)
	}
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := Now(bg); err != nil {
		t.Fatal(err)
	}
	settings.Save(settings.Settings{Theme: "dark"})
	if err := Now(bg); err != nil {
		t.Fatal(err)
	}
	a.use(t)
	if err := Now(bg); err != nil {
		t.Fatal(err)
	}
	provider.Save(provider.Provider{ID: "zhipu", Name: "Zhipu", Chat: "https://open.bigmodel.cn/api/paas/v4", Key: "k3"})
	return a, b
}

// A write cut off on a server that can move a file over another never
// touches the real file: the backup goes up under a temporary name and is
// moved into place whole. The server's file stays the last whole backup,
// byte for byte, every computer syncs on, and the next sync of the writer
// removes the temporary file and writes again. Koofr's empty file and
// fnOS's half are both cut here.
func TestCutUploadKeepsTheLastBackup(t *testing.T) {
	for _, keep := range []string{"empty", "half"} {
		t.Run(keep, func(t *testing.T) {
			fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, move: true}
			srv := &cutPUT{fakeDAV: fake}
			if keep == "empty" {
				srv.keep = func(int64) int64 { return 0 }
			}
			hs := httptest.NewServer(srv)
			defer hs.Close()
			bg := context.Background()
			a, b := twoComputers(t, hs)
			last := onServer(fake, backupFile)
			opened(t, last)

			ctx, quit := context.WithCancel(bg)
			defer quit()
			srv.arm(quit, nil)
			if err := Now(ctx); err == nil {
				t.Fatal("a write cut off was told as done")
			}
			if srv.cutAt == backupFile {
				t.Fatal("the write went straight to the real name")
			}
			if string(onServer(fake, backupFile)) != string(last) {
				t.Fatalf("the cut write changed the server's file: %d bytes, the last whole backup was %d", len(onServer(fake, backupFile)), len(last))
			}

			// B syncs on, the last whole backup is there
			b.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("B stopped on the server's file after A's cut write: %v", err)
			}

			// A runs again: the temporary file goes, the write is made
			a.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("A stopped after its cut write: %v", err)
			}
			if got := providerIDs(opened(t, onServer(fake, backupFile))); strings.Join(got, ",") != "deepseek,zhipu" {
				t.Fatalf("the server's file holds %v", got)
			}
			if p := partsOn(fake); len(p) != 0 {
				t.Fatalf("temporary files left on the server: %v", p)
			}
			if st, _ := os.ReadFile(path("sync-state.json")); strings.Contains(string(st), `"sending"`) {
				t.Fatal("the write that ended is still told as under way")
			}
			if damagedKept() != 0 {
				t.Fatal("a damaged file was kept aside, but the server never had one")
			}
			b.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("B stopped after A wrote again: %v", err)
			}
			if !strings.Contains(strings.Join(ids(), ","), "zhipu=k3") {
				t.Fatalf("B didn't take A's provider: %v", ids())
			}
		})
	}
}

// A server that can't move a file over another is written straight, and a
// cut write is left under the real name: 0 bytes as Koofr leaves it, or a
// few bytes, short of where the head ends. The computer that was writing
// it makes the write again on its own next sync; B, which can't tell what
// the file held, stops on it and loses nothing of its own. "old record":
// the state was saved by a magpie that kept no Begin.
func TestSyncHealsACutLeftEmptyOrInsideTheHead(t *testing.T) {
	for _, tc := range []struct {
		name string
		keep int64
		old  bool
	}{{"empty", 0, false}, {"inside the head", 20, false}, {"empty, old record", 0, true}, {"inside the head, old record", 20, true}} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
			srv := &cutPUT{fakeDAV: fake, keep: func(int64) int64 { return tc.keep }}
			hs := httptest.NewServer(srv)
			defer hs.Close()
			bg := context.Background()
			a, b := twoComputers(t, hs)

			ctx, quit := context.WithCancel(bg)
			defer quit()
			srv.arm(quit, nil)
			if err := Now(ctx); err == nil {
				t.Fatal("a write cut off was told as done")
			}
			if got := len(onServer(fake, backupFile)); got != int(tc.keep) {
				t.Fatalf("the server kept %d bytes, want %d", got, tc.keep)
			}
			stateFile := path("sync-state.json")
			if tc.old {
				var m map[string]any
				raw, _ := os.ReadFile(stateFile)
				if err := json.Unmarshal(raw, &m); err != nil {
					t.Fatal(err)
				}
				s, _ := m["sending"].(map[string]any)
				if s == nil {
					t.Fatal("no write recorded as under way")
				}
				delete(s, "begin")
				raw, _ = json.Marshal(m)
				if err := os.WriteFile(stateFile, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			// B didn't write it: it stops, and keeps its own
			b.use(t)
			if err := Now(bg); err == nil {
				t.Fatal("B synced over a cut file it didn't write")
			}
			if len(onServer(fake, backupFile)) != int(tc.keep) {
				t.Fatal("B wrote over a cut file it didn't write")
			}
			if s := settings.Load(); s.Theme != "dark" {
				t.Fatalf("B lost its own settings: %+v", s)
			}
			if !strings.Contains(strings.Join(ids(), ","), "deepseek=k1") {
				t.Fatalf("B lost its providers: %v", ids())
			}

			// A, which was writing it, syncs on
			a.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("the cut write stopped every sync after: %v", err)
			}
			rebuilt := opened(t, onServer(fake, backupFile))
			if got := providerIDs(rebuilt); strings.Join(got, ",") != "deepseek,zhipu" {
				t.Fatalf("the rebuilt file's providers are %v", got)
			}
			if rebuilt.Settings == nil || rebuilt.Settings.Theme != "dark" {
				t.Fatalf("the rebuilt file lost B's settings: %+v", rebuilt.Settings)
			}
			if want := map[bool]int{true: 0, false: 1}[tc.keep == 0]; damagedKept() != want {
				t.Fatalf("%d damaged files kept aside, want %d", damagedKept(), want)
			}
			b.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("B still stopped after A rebuilt the file: %v", err)
			}
		})
	}
}

// The record of a write under way ends once the server's file is read
// whole: Upload by hand from another computer over A's cut, then A's sync.
// An empty file the server holds after that is another computer's cut, not
// A's, and A stops on it instead of writing its own merge over it.
func TestAWholeReadEndsTheWriteRecord(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := &cutPUT{fakeDAV: fake, keep: func(int64) int64 { return 0 }}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	bg := context.Background()
	a, b := twoComputers(t, hs)

	ctx, quit := context.WithCancel(bg)
	defer quit()
	srv.arm(quit, nil)
	if err := Now(ctx); err == nil {
		t.Fatal("a write cut off was told as done")
	}
	stateFile := path("sync-state.json")
	if st, _ := os.ReadFile(stateFile); !strings.Contains(string(st), `"sending"`) {
		t.Fatal("no write recorded as under way")
	}
	// the record stays as it was when A quit; B writes the file whole by hand
	held, _ := os.ReadFile(stateFile)
	b.use(t)
	if err := Upload(bg); err != nil {
		t.Fatal(err)
	}
	a.use(t)
	if err := os.WriteFile(stateFile, held, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Now(bg); err != nil {
		t.Fatalf("A stopped on B's whole file: %v", err)
	}
	if st, _ := os.ReadFile(stateFile); strings.Contains(string(st), `"sending"`) {
		t.Fatal("a whole read left the write recorded as under way")
	}
	// another computer's write is cut to nothing now
	fake.mu.Lock()
	fake.n++
	fake.files[backupFile], fake.etags[backupFile] = []byte{}, `"cut"`
	fake.mu.Unlock()
	provider.Save(provider.Provider{ID: "moonshot", Name: "Moonshot", Chat: "https://api.moonshot.cn/v1", Key: "k4"})
	if err := Now(bg); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("A took another computer's cut for its own: %v", err)
	}
	if len(onServer(fake, backupFile)) != 0 {
		t.Fatal("A wrote over a cut it didn't make")
	}
}

// A server that answers MOVE as not done is written straight, and is
// remembered as such: the writes after it go up once, with no temporary
// file and no MOVE asked again. A first write has no backup there to keep,
// so it goes straight on any server.
func TestNoMoveServerIsWrittenStraight(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, move: true, noMove: true}
	m := &methods{Handler: fake}
	hs := httptest.NewServer(m)
	defer hs.Close()
	bg := context.Background()
	a := newComputer(t)
	a.use(t)
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
	if err := Configure(Config{URL: hs.URL + "/dav/", User: "me", Password: "pw", Passphrase: "horse", Keys: true}); err != nil {
		t.Fatal(err)
	}
	if err := Now(bg); err != nil {
		t.Fatal(err)
	}
	if m.count("MOVE") != 0 {
		t.Fatalf("%d MOVEs asked for a first write", m.count("MOVE"))
	}
	for i, id := range []string{"zhipu", "moonshot", "kimi"} {
		puts := fake.puts
		provider.Save(provider.Provider{ID: id, Name: id, Chat: "https://example.com/v1", Key: "k"})
		if err := Now(bg); err != nil {
			t.Fatal(err)
		}
		if m.count("MOVE") != 1 || fake.puts != puts+1 {
			t.Fatalf("write %d: %d MOVEs, %d writes of the backup", i+2, m.count("MOVE"), fake.puts-puts)
		}
		if st, _ := os.ReadFile(path("sync-state.json")); !strings.Contains(string(st), `"noMove": true`) {
			t.Fatalf("write %d: the server's refusal wasn't kept: %s", i+2, st)
		}
	}
	if p := partsOn(fake); len(p) != 0 {
		t.Fatalf("temporary files left on the server: %v", p)
	}
	if got := providerIDs(opened(t, onServer(fake, backupFile))); strings.Join(got, ",") != "deepseek,kimi,moonshot,zhipu" {
		t.Fatalf("the server's file holds %v", got)
	}
	if _, err := backup.Open(onServer(fake, backupFile), "horse"); err != nil {
		t.Fatal(err)
	}
}

// Nextcloud answers a PUT of any name ending in .part with 400, and that
// can't be turned off there (Mez0's #8863; fadelldan on X): every write over
// a backup failed on the temporary file. The temporary file's name is one it
// takes, so the write still goes up beside the backup and is moved over it.
func TestNextcloudTakesTheTemporaryName(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, move: true,
		refuse: ".part", refuseCode: http.StatusBadRequest}
	m := &methods{Handler: fake}
	hs := httptest.NewServer(m)
	defer hs.Close()
	twoComputers(t, hs)
	moves := m.count("MOVE")
	if err := Now(context.Background()); err != nil {
		t.Fatalf("a write over the backup on Nextcloud: %v", err)
	}
	if m.count("MOVE") != moves+1 {
		t.Fatalf("%d MOVEs for one write, want 1", m.count("MOVE")-moves)
	}
	if p := partsOn(fake); len(p) != 0 {
		t.Fatalf("temporary files left on the server: %v", p)
	}
	if got := providerIDs(opened(t, onServer(fake, backupFile))); strings.Join(got, ",") != "deepseek,zhipu" {
		t.Fatalf("the server's file holds %v", got)
	}
}

// A server that won't take the temporary file's name at all is written
// straight, as one that can't move a file is, and is remembered as such.
// A server that is full isn't: that says nothing of the name.
func TestRefusedTemporaryNameIsWrittenStraight(t *testing.T) {
	for code, straight := range map[int]bool{
		http.StatusBadRequest: true, http.StatusForbidden: true, http.StatusMethodNotAllowed: true,
		http.StatusUnsupportedMediaType: true, http.StatusUnprocessableEntity: true,
		http.StatusInsufficientStorage: false,
	} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, move: true}
			m := &methods{Handler: fake}
			hs := httptest.NewServer(m)
			defer hs.Close()
			bg := context.Background()
			twoComputers(t, hs)
			fake.mu.Lock()
			fake.refuse, fake.refuseCode = tempExt, code
			fake.mu.Unlock()
			last, moves := onServer(fake, backupFile), m.count("MOVE")
			err := Now(bg)
			if !straight {
				if err == nil || string(onServer(fake, backupFile)) != string(last) {
					t.Fatalf("a full server: err %v, backup changed %v", err, string(onServer(fake, backupFile)) != string(last))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Chat: "https://example.com/v1", Key: "k"})
			puts, asked := fake.puts, m.count("PUT")
			if err := Now(bg); err != nil {
				t.Fatal(err)
			}
			if m.count("MOVE") != moves || fake.puts != puts+1 || m.count("PUT") != asked+1 {
				t.Fatalf("%d MOVEs, %d writes of the backup, %d PUTs; want 0, 1, 1", m.count("MOVE")-moves, fake.puts-puts, m.count("PUT")-asked)
			}
			if st, _ := os.ReadFile(path("sync-state.json")); !strings.Contains(string(st), `"noMove": true`) {
				t.Fatalf("the server's refusal wasn't kept: %s", st)
			}
			if got := providerIDs(opened(t, onServer(fake, backupFile))); strings.Join(got, ",") != "deepseek,kimi,zhipu" {
				t.Fatalf("the server's file holds %v", got)
			}
		})
	}
}

// The temporary file a write left when magpie was killed in the middle of it,
// before the update, under the name it had then: the first sync after the
// update removes it. (A magpie that quits removes its own as it goes.)
func TestOldTemporaryFileIsRemoved(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, move: true}
	srv := &cutPUT{fakeDAV: fake}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	bg := context.Background()
	twoComputers(t, hs)
	stateFile := path("sync-state.json")
	var atCut []byte
	ctx, quit := context.WithCancel(bg)
	defer quit()
	srv.arm(quit, func() { atCut, _ = os.ReadFile(stateFile) })
	if err := Now(ctx); err == nil {
		t.Fatal("a write cut off was told as done")
	}
	if !strings.HasSuffix(srv.cutAt, tempExt) || !strings.Contains(string(atCut), `"sending"`) {
		t.Fatalf("the write was cut at %s, with the state %s", srv.cutAt, atCut)
	}
	// as a kill leaves it: the state saved as the write began, and the file
	if err := os.WriteFile(stateFile, atCut, 0o600); err != nil {
		t.Fatal(err)
	}
	old := strings.TrimSuffix(srv.cutAt, tempExt) + oldTempExt
	fake.mu.Lock()
	fake.files[old], fake.etags[old] = srv.cutKept, `"old"`
	fake.mu.Unlock()
	if err := Now(bg); err != nil {
		t.Fatal(err)
	}
	if p := partsOn(fake); len(p) != 0 {
		t.Fatalf("temporary files left on the server: %v", p)
	}
}
