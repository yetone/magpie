package masking

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/settings"
)

// plugins#1749: a request whose texts the local model hadn't read when
// its wait ran out went with the rules' masking alone, and only the log
// said so. WithUnread counts those texts for the request, as masked
// exactly as before: the rules still mask what the model didn't read.
func TestUnreadTextsAreCounted(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true, RedactModelAuto: true, RedactModelName: pii.AstrLinkGuard}); err != nil {
		t.Fatal(err)
	}
	m := hangs{fake{installed: true}, make(chan struct{}, 8), make(chan struct{})}
	t.Cleanup(func() { close(m.release) })
	var use pii.Model = m
	wasPicked, wasFetch, wasDisk, wasWait := picked, fetch, onDisk, defaultWait
	picked = func(settings.Settings) pii.Model { return use }
	fetch = func(pii.Model, bool) {}
	onDisk = func() bool { return true }
	defaultWait = 100 * time.Millisecond
	t.Cleanup(func() { picked, fetch, onDisk, defaultWait = wasPicked, wasFetch, wasDisk, wasWait })

	body := []byte(`{"input":[{"role":"user","content":"key sk-ant-api03-` + strings.Repeat("a", 40) + `"}]}`)
	ctx, unread := WithUnread(context.Background())
	b, hits := Masker{}.JSONHitsContext(ctx, body)
	if strings.Contains(string(b), "aaaa") || len(hits) == 0 {
		t.Fatalf("the rules didn't mask: %s", b)
	}
	if n := unread(); n != 1 {
		t.Fatalf("a request the model never read counted %d unread texts", n)
	}

	// read in full, nothing is unread
	use = fake{installed: true}
	ctx, unread = WithUnread(context.Background())
	Masker{}.JSONHitsContext(ctx, body)
	if n := unread(); n != 0 {
		t.Fatalf("a request the model read counted %d unread texts", n)
	}
}
