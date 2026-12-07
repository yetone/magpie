package davsync

import (
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
)

// A11enChanne1 on X: a Mac that can't run a local model and a Windows PC
// that runs Ollama share one sync. A provider on the PC's loopback (the
// Ollama preset, no box ticked) stays on the PC: it never reaches the Mac,
// the Mac's syncs never remove it from the PC, the PC still takes the
// Mac's changes in, and a group that names it keeps its member on both.
func TestLoopbackProviderStaysOnItsComputer(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
	pc, mac := newComputer(t), newComputer(t)
	sync := func(c computer) {
		t.Helper()
		c.use(t)
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
	}
	server := func() backup.Bundle {
		t.Helper()
		b, err := backup.Open(onServer(fake, backupFile), cfg.Passphrase)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	has := func(ps []provider.Provider, id string) bool {
		return slices.ContainsFunc(ps, func(p provider.Provider) bool { return p.ID == id })
	}
	members := func() []string {
		t.Helper()
		gs, err := provider.StoredGroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range gs {
			if g.ID == "mix" {
				return g.Members
			}
		}
		return nil
	}
	mix := []string{"ollama/qwen3", "deepseek/deepseek-chat"}

	pc.use(t)
	noErr(t, provider.Save(provider.Provider{ID: "ollama", Name: "Ollama", Preset: "ollama", Chat: "http://localhost:11434/v1", Models: []string{"qwen3"}}))
	noErr(t, provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1", Models: []string{"deepseek-chat"}}))
	noErr(t, provider.SetOrder([]string{"ollama", "deepseek"}))
	noErr(t, provider.SaveGroup(provider.Group{ID: "mix", Name: "Mix", Members: mix}))
	noErr(t, Configure(cfg))
	sync(pc)
	if b := server(); has(b.Providers, "ollama") || slices.Contains(b.Order, "ollama") || !has(b.Providers, "deepseek") {
		t.Fatalf("the PC sent its Ollama out: %d providers, order %v", len(b.Providers), b.Order)
	}

	mac.use(t)
	noErr(t, Configure(cfg))
	sync(mac)
	if got := ids(); !slices.Equal(got, []string{"deepseek=k1"}) {
		t.Fatalf("the Mac after joining: %v", got)
	}
	if got := members(); !slices.Equal(got, mix) {
		t.Fatalf("the Mac's group: %v", got)
	}

	// the Mac adds one and drops another: the PC takes both changes in and
	// keeps its Ollama, in its place
	noErr(t, provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Chat: "https://api.moonshot.cn/v1", Key: "k2"}))
	sync(mac)
	sync(pc)
	if got := ids(); !slices.Equal(got, []string{"deepseek=k1", "kimi=k2", "ollama="}) {
		t.Fatalf("the PC after the Mac added Kimi: %v", got)
	}
	mac.use(t)
	noErr(t, provider.Delete("deepseek"))
	sync(mac)
	sync(pc)
	if got := ids(); !slices.Equal(got, []string{"kimi=k2", "ollama="}) {
		t.Fatalf("the PC after the Mac dropped DeepSeek: %v", got)
	}
	if got, _ := provider.StoredOrder(); len(got) == 0 || got[0] != "ollama" {
		t.Errorf("the PC's Ollama lost its place: %v", got)
	}
	if got := members(); !slices.Contains(got, "ollama/qwen3") {
		t.Errorf("the PC's group lost its Ollama member: %v", got)
	}

	// the PC changes its Ollama: nothing goes out, and the Mac still has none
	noErr(t, provider.Save(provider.Provider{ID: "ollama", Name: "Ollama", Preset: "ollama", Chat: "http://localhost:11434/v1", Models: []string{"qwen3", "gemma4"}}))
	sync(pc)
	sync(mac)
	if got := ids(); !slices.Equal(got, []string{"kimi=k2"}) {
		t.Fatalf("the Mac after the PC's Ollama changed: %v", got)
	}
	if got := members(); !slices.Contains(got, "ollama/qwen3") {
		t.Errorf("the Mac's group lost the PC's member: %v", got)
	}
	sync(pc)
	if got := ids(); !slices.Equal(got, []string{"kimi=k2", "ollama="}) {
		t.Fatalf("the PC after the Mac's syncs: %v", got)
	}

	// settled: syncs with nothing changed write nothing, on either side
	sync(mac)
	sync(pc)
	fake.mu.Lock()
	puts := fake.puts
	fake.mu.Unlock()
	for range 2 {
		sync(mac)
		sync(pc)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.puts != puts {
		t.Errorf("syncs with nothing changed wrote %d times", fake.puts-puts)
	}
}

// A loopback provider a magpie before this one sent (no SyncLocal, no
// ThisDevice) is not taken in, and a computer's own push carries it up as
// it was, with its icon and place: the computer that sent it, still on
// the old magpie, keeps it. One under the id of a provider kept here, sent
// on purpose (SyncLocal), goes up as it was too.
func TestServersLoopbackProvidersGoBackUp(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
	c := newComputer(t)
	c.use(t)
	sync := func() {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
	}
	noErr(t, provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"}))
	noErr(t, provider.Save(provider.Provider{ID: "ollama", Name: "My Ollama", Chat: "http://127.0.0.1:11434/v1"}))
	noErr(t, Configure(cfg))
	sync()

	// an older magpie elsewhere sends its LM Studio, and another computer
	// its Ollama on purpose
	b, err := backup.Open(onServer(fake, backupFile), cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	b.Providers = append(b.Providers,
		provider.Provider{ID: "lmstudio", Name: "LM Studio", Chat: "http://localhost:1234/v1", Icon: "file:lm.png"},
		provider.Provider{ID: "ollama", Name: "Their Ollama", Chat: "http://localhost:11434/v1", SyncLocal: true})
	if b.Icons == nil {
		b.Icons = map[string][]byte{}
	}
	b.Icons["lm.png"] = []byte("png")
	b.Order = []string{"lmstudio", "deepseek", "ollama"}
	sealed, err := backup.Seal(b, cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.n++
	fake.files[backupFile], fake.etags[backupFile] = sealed, fmt.Sprintf(`"old-%d"`, fake.n)
	fake.mu.Unlock()

	sync()
	if got := ids(); !slices.Equal(got, []string{"deepseek=k1", "ollama="}) {
		t.Fatalf("taken in: %v", got)
	}
	if p, err := provider.Find("ollama"); err != nil || p.Name != "My Ollama" {
		t.Fatalf("this computer's Ollama replaced: %+v, %v", p, err)
	}
	// a change here goes up with theirs in it
	noErr(t, provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Chat: "https://api.moonshot.cn/v1", Key: "k2"}))
	sync()
	got, err := backup.Open(onServer(fake, backupFile), cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	var lm, theirs *provider.Provider
	for i, p := range got.Providers {
		switch p.ID {
		case "lmstudio":
			lm = &got.Providers[i]
		case "ollama":
			theirs = &got.Providers[i]
		}
	}
	if lm == nil || theirs == nil || theirs.Name != "Their Ollama" {
		t.Fatalf("the server's loopback providers didn't go back up: %+v", got.Providers)
	}
	if string(got.Icons["lm.png"]) != "png" {
		t.Errorf("LM Studio's icon lost: %v", got.Icons)
	}
	if i, j := slices.Index(got.Order, "lmstudio"), slices.Index(got.Order, "deepseek"); i < 0 || i > j || !slices.Contains(got.Order, "ollama") {
		t.Errorf("order on the server: %v", got.Order)
	}
	fake.mu.Lock()
	puts := fake.puts
	fake.mu.Unlock()
	sync()
	sync()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.puts != puts {
		t.Errorf("syncs with nothing changed wrote %d times", fake.puts-puts)
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
