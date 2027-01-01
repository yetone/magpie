package masking

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// part is a model that reads the first text it is asked for and has no
// time for the others, as one on a slow CPU; whole says whether it was
// asked for all of them (pii.Full).
type part struct {
	fake
	late *int
}

func (p part) Find(ctx context.Context, texts []string) ([][]redact.Found, error) {
	if *p.late == 0 || len(texts) < 2 {
		return make([][]redact.Found, len(texts)), nil
	}
	<-ctx.Done()
	return make([][]redact.Found, len(texts)), &pii.Partial{Missing: *p.late, Of: len(texts), Err: ctx.Err()}
}

// #12019: a request goes with the rules' masking alone for what the local
// model had no time to read, unless the user holds it back
// (RedactModelStrict): then nothing goes until the model has read all of
// it, whether the user turned the model on or it is on by default, while
// it is behind, and while it isn't on this computer at all.
func TestModelStrictHoldsBackWhatItHasntRead(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	late := 1
	var use pii.Model = part{fake{installed: true}, &late}
	fetched := 0
	wasPicked, wasFetch, wasDisk, wasWait, wasStrict := picked, fetch, onDisk, defaultWait, strictWait
	picked = func(settings.Settings) pii.Model { return use }
	fetch = func(pii.Model, bool) { fetched++ }
	onDisk = func() bool { return false }
	defaultWait, strictWait = 30*time.Millisecond, 60*time.Millisecond
	t.Cleanup(func() {
		picked, fetch, onDisk, defaultWait, strictWait = wasPicked, wasFetch, wasDisk, wasWait, wasStrict
		behind.Store(0)
	})
	body := []byte(`{"input":[{"role":"user","content":"Zhang Wei lives here"},{"role":"user","content":"key sk-ant-api03-` + strings.Repeat("b", 40) + `"}]}`)
	send := func() (string, error) {
		return gwmw.Safely(func() string {
			b, _ := Masker{}.JSONHitsContext(context.Background(), body)
			return string(b)
		})
	}
	for name, st := range map[string]settings.Settings{
		"turned on":     {Redact: true, RedactPersonal: true, RedactModel: true, RedactModelName: pii.AstrLinkGuard},
		"on by default": {Redact: true, RedactPersonal: true},
	} {
		t.Run(name, func(t *testing.T) {
			save := func(strict bool) {
				t.Helper()
				st.RedactModelStrict = strict
				if err := settings.Save(st); err != nil {
					t.Fatal(err)
				}
			}
			use = part{fake{installed: true}, &late}
			save(false)
			late = 1
			b, err := send()
			if err != nil || strings.Contains(b, "bbbb") || !strings.Contains(b, "Zhang Wei") {
				t.Fatalf("not held back by default: %v, %s", err, b)
			}

			save(true)
			// behind or not, it is waited for and the request held back
			for range 2 {
				b, err = send()
				if b != "" || err == nil {
					t.Fatalf("a request the model hadn't read in full went: %v, %q", err, b)
				}
				if !strings.Contains(err.Error(), "didn't finish reading 1 of 2 texts in 60ms") || !strings.Contains(err.Error(), "send the request again") {
					t.Errorf("says %v", err)
				}
				behind.Store(time.Now().UnixNano())
			}

			// read in full, it goes masked
			late = 0
			if b, err = send(); err != nil || b == "" || strings.Contains(b, "bbbb") {
				t.Fatalf("a request the model read in full: %v, %s", err, b)
			}

			// not on this computer yet: its download starts, and nothing
			// goes before it is there
			use = absent{}
			n := fetched
			if b, err = send(); b != "" || err == nil || !strings.Contains(err.Error(), "isn't ready on this computer") {
				t.Fatalf("a request with no model to read it went: %v, %q", err, b)
			}
			if fetched == n {
				t.Error("the model's download wasn't started")
			}
			save(false)
			if b, err = send(); err != nil || b == "" {
				t.Fatalf("no model yet, not held back: %v, %q", err, b)
			}

			// turned off, there is nothing to wait for
			st.RedactModel, st.RedactModelOff = false, true
			save(true)
			if b, err = send(); err != nil || b == "" || strings.Contains(b, "bbbb") {
				t.Fatalf("held back for a model that is off: %v, %q", err, b)
			}
		})
	}
}

// absent is the model before it is downloaded, under an id of its own:
// installed remembers what it is asked by id.
type absent struct{ fake }

func (absent) ID() string { return "absent-model" }

// The choice goes in the copied set and comes back from it, and a set
// without it, or from before there was this, imports with it off.
func TestSetModelStrict(t *testing.T) {
	was := chosen
	chosen = func(settings.Settings) pii.Model { return fake{installed: true} }
	t.Cleanup(func() { chosen = was })
	for _, strict := range []bool{true, false} {
		text := ExportText(settings.Settings{Redact: true, RedactModel: true, RedactModelStrict: strict})
		if strings.Contains(text, `"images": {`) && strings.Contains(text[strings.Index(text, `"model"`):strings.Index(text, `"images"`)], "strict") != strict {
			t.Errorf("strict %v: %s", strict, text)
		}
		s, err := ParseSet([]byte(text))
		if err != nil {
			t.Fatalf("strict %v: %v in %s", strict, err, text)
		}
		got := settings.Settings{RedactModelStrict: !strict}
		s.Apply(&got)
		if got.RedactModelStrict != strict {
			t.Errorf("strict %v came back as %v", strict, got.RedactModelStrict)
		}
	}
}
