package davsync

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #8129 (little3tar, LuckyEVER on Discord): magpie 0.1.4794 on Windows was
// writing a 52.7 MB backup to a fnOS WebDAV server when it quit to update
// itself. The log said `Put ".../magpie/magpie.magpie-backup": context
// canceled`, then "gateway: ending after 2s with requests still in flight";
// the server kept the 13,631,488 bytes that had come, under the real name,
// and every sync after, on every computer, stopped on "is a magpie backup cut
// short or damaged (13631488 bytes)" until `magpie webdav upload` was run by
// hand. The check after a write never ran, for the write never ended, and
// the rebuild from the cached copy didn't take the half file: it is a cut of
// the write this computer was sending, not of the copy it last read.

// cutPUT is a WebDAV server that takes the next write in magpie's folder
// only halfway, keeps what came of it under the name it went to as fnOS
// did, and then the magpie writing it quits: its context ends mid-upload,
// as an update's does. keep, when set, is how much of the write it keeps
// instead of half: Koofr keeps nothing, an empty file.
type cutPUT struct {
	*fakeDAV
	mu    sync.Mutex
	armed bool
	quit  context.CancelFunc
	onCut func() // as the write is cut, before magpie quits
	keep  func(size int64) int64
	// cutAt is where the last cut write went, and cutKept what of it stayed
	cutAt   string
	cutKept []byte
}

func (s *cutPUT) arm(quit context.CancelFunc, onCut func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.armed, s.quit, s.onCut = true, quit, onCut
}

func (s *cutPUT) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	armed := s.armed && r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/dav/magpie/") && !strings.Contains(r.URL.Path, "/usage/")
	if armed {
		s.fakeDAV.mu.Lock()
		if m := r.Header.Get("If-Match"); m != "" && m != s.etags[r.URL.Path] {
			armed = false // refused as changed meanwhile, as fakeDAV does
		}
		s.fakeDAV.mu.Unlock()
	}
	quit, onCut, keep := s.quit, s.onCut, s.keep
	if armed {
		s.armed = false
	}
	s.mu.Unlock()
	if !armed {
		s.fakeDAV.ServeHTTP(w, r)
		return
	}
	n := r.ContentLength / 2
	if keep != nil {
		n = keep(r.ContentLength)
	}
	half := make([]byte, n)
	if _, err := io.ReadFull(r.Body, half); err != nil {
		panic(err)
	}
	s.mu.Lock()
	s.cutAt, s.cutKept = r.URL.Path, half
	s.mu.Unlock()
	s.fakeDAV.mu.Lock()
	s.fakeDAV.n++
	s.files[r.URL.Path], s.etags[r.URL.Path] = half, fmt.Sprintf(`"%d"`, s.fakeDAV.n)
	s.fakeDAV.mu.Unlock()
	if onCut != nil {
		onCut()
	}
	quit()
	// no answer ever comes: magpie hangs up first, as a quit does, and
	// the server sees the connection go only once the body is read
	io.Copy(io.Discard, r.Body)
	<-r.Context().Done()
}

func opened(t *testing.T, sealed []byte) backup.Bundle {
	t.Helper()
	b, err := backup.Open(sealed, "horse")
	if err != nil {
		t.Fatalf("the server's file doesn't open: %v", err)
	}
	return b
}

func providerIDs(b backup.Bundle) []string {
	var out []string
	for _, p := range b.Providers {
		out = append(out, p.ID)
	}
	slices.Sort(out)
	return out
}

// damagedKept is how many half files the computer in use kept aside.
func damagedKept() int {
	kept, _ := filepath.Glob(filepath.Join(path("sync"), "*-server-damaged"+backup.Ext))
	return len(kept)
}

// A's write over B's newer version is cut off as magpie quits. When A runs
// again it rebuilds the file: the merge it was writing is made again, B's
// change to another part in it, and the half file kept aside. B, which didn't write the
// half file, still never rebuilds it. "killed": the quit came before the
// sync saved its state at the end, so only what was saved as the write
// began is on disk.
//
// The server here can't move a file over another, so the write goes to the
// real name and the cut is left there; one that can never has it there
// (TestCutUploadKeepsTheLastBackup).
func TestSyncHealsAWriteCutOffByQuitting(t *testing.T) {
	for _, killed := range []bool{false, true} {
		t.Run(map[bool]string{false: "quit", true: "killed"}[killed], func(t *testing.T) {
			fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
			srv := &cutPUT{fakeDAV: fake}
			hs := httptest.NewServer(srv)
			defer hs.Close()
			bg := context.Background()
			cfg := Config{URL: hs.URL + "/dav/", User: "me", Password: "pw", Passphrase: "horse", Keys: true, Agents: true}

			a, b := newComputer(t), newComputer(t)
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
			// B changes another part: the providers stay A's to change
			settings.Save(settings.Settings{Theme: "dark"})
			if err := Now(bg); err != nil {
				t.Fatal(err)
			}

			// A adds a provider and syncs; magpie quits halfway through the write
			a.use(t)
			provider.Save(provider.Provider{ID: "zhipu", Name: "Zhipu", Chat: "https://open.bigmodel.cn/api/paas/v4", Key: "k3"})
			stateFile := path("sync-state.json")
			var atCut []byte
			ctx, quit := context.WithCancel(bg)
			defer quit()
			srv.arm(quit, func() { atCut, _ = os.ReadFile(stateFile) })
			if err := Now(ctx); err == nil {
				t.Fatal("a write cut off by quitting was told as done")
			}
			if killed {
				if err := os.WriteFile(stateFile, atCut, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			half := onServer(fake, backupFile)
			if _, err := backup.Open(half, "horse"); err == nil {
				t.Fatal("the server didn't keep a half file")
			}

			// B didn't write the half file: it can't tell what it held, so
			// it never writes over it
			b.use(t)
			if err := Now(bg); err == nil || !strings.Contains(err.Error(), "cut short") {
				t.Fatalf("B, which didn't write the half file, synced over it: %v", err)
			}
			if string(onServer(fake, backupFile)) != string(half) {
				t.Fatal("B wrote over a half file it didn't write")
			}

			// A runs again, after the update
			a.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("the write cut off by quitting stopped every sync after: %v", err)
			}
			if v := Status(); v.Error != "" {
				t.Fatalf("the rebuild left an error: %q", v.Error)
			}
			rebuilt := opened(t, onServer(fake, backupFile))
			if got := providerIDs(rebuilt); strings.Join(got, ",") != "deepseek,zhipu" {
				t.Fatalf("the rebuilt file's providers are %v", got)
			}
			if rebuilt.Settings == nil || rebuilt.Settings.Theme != "dark" {
				t.Fatalf("the rebuilt file lost B's settings: %+v", rebuilt.Settings)
			}
			if damagedKept() == 0 {
				t.Fatal("the half file wasn't kept aside")
			}
			if st, _ := os.ReadFile(stateFile); strings.Contains(string(st), `"sending"`) {
				t.Fatal("the write that ended is still told as under way")
			}

			// and B syncs on, taking A's provider
			b.use(t)
			if err := Now(bg); err != nil {
				t.Fatalf("B still stopped after A rebuilt the file: %v", err)
			}
			if !strings.Contains(strings.Join(ids(), ","), "zhipu=k3") {
				t.Fatalf("B didn't take A's provider: %v", ids())
			}
		})
	}
}

// The first write to an empty server, cut off by quitting: nothing was there
// before it, so the next run makes it again over the half file.
func TestSyncHealsAFirstWriteCutOffByQuitting(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := &cutPUT{fakeDAV: fake}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	bg := context.Background()
	cfg := Config{URL: hs.URL + "/dav/", User: "me", Password: "pw", Passphrase: "horse", Keys: true, Agents: true}

	a := newComputer(t)
	a.use(t)
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	ctx, quit := context.WithCancel(bg)
	defer quit()
	srv.arm(quit, nil)
	if err := Now(ctx); err == nil {
		t.Fatal("a write cut off by quitting was told as done")
	}
	if _, err := backup.Open(onServer(fake, backupFile), "horse"); err == nil {
		t.Fatal("the server didn't keep a half file")
	}
	if err := Now(bg); err != nil {
		t.Fatalf("the first write cut off by quitting stopped every sync after: %v", err)
	}
	if got := providerIDs(opened(t, onServer(fake, backupFile))); strings.Join(got, ",") != "deepseek" {
		t.Fatalf("the file made again holds %v", got)
	}
	if damagedKept() == 0 {
		t.Fatal("the half file wasn't kept aside")
	}
}
