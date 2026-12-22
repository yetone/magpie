package masking

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/imgmask"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// offBody carries a key, an email, the user's own word "Northwind" and an
// image whose text is an email, in a message and in a tool call's
// arguments.
func offBody(data string) []byte {
	return []byte(`{"messages":[{"role":"user","content":[` +
		`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + data + `"}},` +
		`{"type":"text","text":"key sk-ant-api03-` + strings.Repeat("a", 40) + ` mail li.wei@example-corp.io at Northwind"}]},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"run","input":{"cmd":"echo Northwind li.wei@example-corp.io"}}]}]}`)
}

// hgk0x on X: masking had no one switch, and the user's own words masked
// whatever Settings said. Masking turned off as a whole (MaskingOff)
// masks nothing, the words neither, in text, tool arguments and images,
// asks neither the local model nor a plugin's rule pack, and names no
// fingerprint; every choice under it is kept and masks again once it is
// on.
func TestMaskingOffMasksNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv(fakeRuleVar, "1")
	t.Setenv(fakeRuleValue, "USCC1234567890AB")
	t.Setenv(fakeRuleLabel, "USCC")
	dir := rulePackFixture(t, "rules-off-test")
	writePluginState(t, []plugin.Entry{{Spec: dir}})
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		pii.RulePacks()
	})
	m := fake{installed: true}
	var fetches []bool
	wasPicked, wasFetch, wasDisk := picked, fetch, onDisk
	picked = func(settings.Settings) pii.Model { return m }
	fetch = func(_ pii.Model, on bool) { fetches = append(fetches, on) }
	onDisk = func() bool { return true }
	t.Cleanup(func() { picked, fetch, onDisk = wasPicked, wasFetch, wasDisk })
	r := &reader{}
	t.Cleanup(imgmask.SetEngine(r))
	data := whitePNG(t)
	body := offBody(data)

	on := settings.Settings{Redact: true, RedactPersonal: true, RedactWords: []string{"Northwind"}, RedactModel: true, RedactModelName: pii.AstrLinkGuard}
	off := on
	off.MaskingOff = true
	if err := settings.Save(off); err != nil {
		t.Fatal(err)
	}
	if Wanted(off) {
		t.Error("masking off is wanted")
	}
	if fp := Fingerprint(off); fp != "" {
		t.Errorf("masking off has fingerprint %q", fp)
	}
	o := options()
	if o.Secrets || o.Personal || len(o.Words) > 0 || o.Model != nil || len(o.ExtraModels) > 0 || len(fetches) > 0 {
		t.Fatalf("masking off: secrets %v, personal %v, words %v, model %v, rule packs %d, downloads %v", o.Secrets, o.Personal, o.Words, o.Model != nil, len(o.ExtraModels), fetches)
	}
	out, hits := Masker{}.JSONHitsContext(context.Background(), body)
	if string(out) != string(body) || len(hits) > 0 {
		t.Errorf("masking off changed the request (%d hits): %s", len(hits), out)
	}
	if out, n := (Masker{}).JSON(body); string(out) != string(body) || n != 0 {
		t.Errorf("masking off: JSON masked %d: %s", n, out)
	}
	if s, hits := (Masker{}).TextHitsContext(context.Background(), "search Northwind li.wei@example-corp.io"); s != "search Northwind li.wei@example-corp.io" || len(hits) > 0 {
		t.Errorf("masking off masked a search query: %q", s)
	}
	if n := r.reads.Load(); n != 0 {
		t.Errorf("masking off read %d images", n)
	}
	got, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Redact || !got.RedactPersonal || !slices.Equal(got.RedactWords, []string{"Northwind"}) {
		t.Errorf("masking off lost the choices under it: %+v", got)
	}

	// on again: each choice masks as before
	if err := settings.Save(on); err != nil {
		t.Fatal(err)
	}
	if !Wanted(on) || Fingerprint(on) == "" {
		t.Error("masking on again is not wanted")
	}
	o = options()
	if !o.Secrets || !o.Personal || len(o.Words) != 1 || o.Model == nil || len(o.ExtraModels) != 1 {
		t.Fatalf("masking on again: secrets %v, personal %v, words %v, model %v, rule packs %d", o.Secrets, o.Personal, o.Words, o.Model != nil, len(o.ExtraModels))
	}
	out, _ = Masker{}.JSONHitsContext(context.Background(), body)
	for _, v := range []string{"aaaaaaaaaa", "li.wei@example-corp.io", "Northwind", data} {
		if strings.Contains(string(out), v) {
			t.Errorf("masking on again sent %.20q as written: %s", v, out)
		}
	}
	if r.reads.Load() == 0 {
		t.Error("masking on again read no image")
	}
}

// A user who masks only their own words, both switches off, keeps
// masking them, as before there was one switch: the switch is on for
// them, and nothing else is masked.
func TestOwnWordsAloneStillMask(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	st := settings.Settings{RedactWords: []string{"Northwind"}, RedactModelOff: true}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if !Wanted(st) || Fingerprint(st) == "" {
		t.Fatal("own words alone are not masked")
	}
	t.Cleanup(imgmask.SetEngine(nil))
	out, _ := Masker{}.JSONHitsContext(context.Background(), offBody(whitePNG(t)))
	if strings.Contains(string(out), "Northwind") {
		t.Errorf("own word sent as written: %s", out)
	}
	if !strings.Contains(string(out), "li.wei@example-corp.io") {
		t.Errorf("an email was masked with personal data off: %s", out)
	}
}

// A key or an agent held to masking (WithForced) still masks with
// masking turned off as a whole: as the choices under the switch say,
// the user's words with them, or by the defaults where there are none.
func TestForcedMasksWithMaskingOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := settings.Save(settings.Settings{MaskingOff: true, Redact: true, RedactWords: []string{"Northwind"}, RedactModelOff: true}); err != nil {
		t.Fatal(err)
	}
	if o := optionsCtx(WithForced(context.Background())); !o.Secrets || o.Personal || !slices.Equal(o.Words, []string{"Northwind"}) {
		t.Errorf("forced with masking off: secrets %v, personal %v, words %v", o.Secrets, o.Personal, o.Words)
	}
	if err := settings.Save(settings.Settings{MaskingOff: true, RedactModelOff: true}); err != nil {
		t.Fatal(err)
	}
	if o := optionsCtx(WithForced(context.Background())); !o.Secrets || !o.Personal {
		t.Errorf("forced with nothing chosen: secrets %v, personal %v", o.Secrets, o.Personal)
	}
}
