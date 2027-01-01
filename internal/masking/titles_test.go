package masking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

// titlesHome is a home of its own with st saved and the local model m.
func titlesHome(t *testing.T, st settings.Settings, m pii.Model) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	wasPicked, wasChosen, wasFetch, wasDisk := picked, chosen, fetch, onDisk
	picked = func(settings.Settings) pii.Model { return m }
	chosen, fetch, onDisk = picked, func(pii.Model, bool) {}, m.Installed
	t.Cleanup(func() { picked, chosen, fetch, onDisk = wasPicked, wasChosen, wasFetch, wasDisk })
}

const titleKey = "sk-ant-api03-" + "Zq8Lr2Vx9Tn4Wb7Kc1Mf6Hd3Js5Pg0Ya"

// A session's title is masked before it goes to the user's other computers
// (cheez_ai on X), whatever the masking of requests is set to: turned off,
// off for personal data, or a kind only warned of. One with a value of a
// kind the user blocks doesn't go, and the others with it do.
func TestTitlesAreMasked(t *testing.T) {
	in := []string{"use " + titleKey + " for the relay", "write to someone.else@corp-mail.com about it", "tidy up the release notes"}
	for name, st := range map[string]settings.Settings{
		"masking off":     {},
		"secrets only":    {Redact: true, RedactModelOff: true},
		"kinds warned of": {Redact: true, RedactPersonal: true, RedactModelOff: true, RedactActions: map[string]string{"EMAIL": redact.Warn, "API_KEY": redact.Warn}},
	} {
		t.Run(name, func(t *testing.T) {
			titlesHome(t, st, fake{})
			out, err := Titles(context.Background(), in)
			if err != nil || len(out) != 3 {
				t.Fatalf("%q, %v", out, err)
			}
			if strings.Contains(out[0], "Zq8L") || !strings.HasPrefix(out[0], "use ") || !strings.HasSuffix(out[0], " for the relay") {
				t.Errorf("the key: %q", out[0])
			}
			if strings.Contains(out[1], "someone.else") || !strings.HasSuffix(out[1], " about it") {
				t.Errorf("the address: %q", out[1])
			}
			if out[2] != in[2] {
				t.Errorf("nothing in it to mask: %q", out[2])
			}
		})
	}
	t.Run("a kind blocked", func(t *testing.T) {
		titlesHome(t, settings.Settings{Redact: true, RedactModelOff: true, RedactActions: map[string]string{"EMAIL": redact.Block, "API_KEY": redact.Block}}, fake{})
		out, err := Titles(context.Background(), in)
		if err != nil || !slices.Equal(out, []string{"", "", in[2]}) {
			t.Fatalf("%q, %v", out, err)
		}
	})
}

// No title goes where the masking the settings ask for wasn't done: the
// local model isn't here yet, fails, doesn't finish or panics, or the
// settings can't be read. Not one masked by the rules alone, either.
func TestTitlesAllOrNone(t *testing.T) {
	on := settings.Settings{Redact: true, RedactPersonal: true, RedactModel: true, RedactModelName: pii.AstrLinkGuard}
	in := []string{"ask Liu Xiang", "tidy up the release notes"}
	none := func(t *testing.T, want error) {
		t.Helper()
		out, err := Titles(context.Background(), in)
		if out != nil || err == nil || want != nil && !errors.Is(err, want) {
			t.Fatalf("%q, %v", out, err)
		}
	}
	t.Run("not ready", func(t *testing.T) {
		titlesHome(t, on, fake{})
		none(t, ErrModelNotReady)
		// nor does what was masked before it was asked for hold
		if _, err := TitlesPrint(); !errors.Is(err, ErrModelNotReady) {
			t.Fatalf("a print without the model: %v", err)
		}
	})
	t.Run("failing", func(t *testing.T) { titlesHome(t, on, fake{installed: true, fails: true}); none(t, nil) })
	t.Run("panicking", func(t *testing.T) { titlesHome(t, on, panics{fake{installed: true}}); none(t, nil) })
	t.Run("unfinished", func(t *testing.T) { titlesHome(t, on, unread{fake{installed: true}}); none(t, nil) })
	t.Run("settings unreadable", func(t *testing.T) {
		titlesHome(t, on, fake{installed: true})
		b, err := os.ReadFile(settings.Path())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settings.Path(), b[:len(b)/2], 0o600); err != nil {
			t.Fatal(err)
		}
		none(t, nil)
		if _, err := TitlesPrint(); err == nil {
			t.Fatal("a print of settings that can't be read")
		}
	})
	t.Run("ready", func(t *testing.T) {
		titlesHome(t, on, reads{fake{installed: true}})
		out, err := Titles(context.Background(), in)
		if err != nil || len(out) != 2 || strings.Contains(out[0], "Liu") || out[1] != in[1] {
			t.Fatalf("%q, %v", out, err)
		}
	})
}

// unread read only some of the texts.
type unread struct{ fake }

func (unread) Find(_ context.Context, texts []string) ([][]redact.Found, error) {
	return make([][]redact.Found, len(texts)), &pii.Partial{Missing: 1, Of: len(texts), Err: context.DeadlineExceeded}
}

// reads finds a name where it is.
type reads struct{ fake }

func (reads) Find(_ context.Context, texts []string) ([][]redact.Found, error) {
	out := make([][]redact.Found, len(texts))
	for i, s := range texts {
		if k := strings.Index(s, "Liu Xiang"); k >= 0 {
			out[i] = []redact.Found{{Start: k, End: k + 9, Label: "private_person", Score: 0.95}}
		}
	}
	return out, nil
}

// How the titles were masked is another once the settings are, so what was
// masked before is masked again.
func TestTitlesPrintFollowsTheSettings(t *testing.T) {
	titlesHome(t, settings.Settings{Redact: true, RedactModelOff: true}, fake{})
	a, err := TitlesPrint()
	if err != nil || a == "" {
		t.Fatal(a, err)
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactModelOff: true, RedactActions: map[string]string{"EMAIL": redact.Block}}); err != nil {
		t.Fatal(err)
	}
	if b, err := TitlesPrint(); err != nil || b == a {
		t.Fatalf("the same print with a kind blocked: %q, %v", b, err)
	}
}

// Titles always wait for the whole model, so holding requests back for it
// changes none of them, and none is made again.
func TestTitlesPrintSameWithRequestsHeldBack(t *testing.T) {
	titlesHome(t, settings.Settings{Redact: true, RedactModel: true}, fake{installed: true})
	a, err := TitlesPrint()
	if err != nil || a == "" {
		t.Fatal(a, err)
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactModel: true, RedactModelStrict: true}); err != nil {
		t.Fatal(err)
	}
	if b, err := TitlesPrint(); err != nil || b != a {
		t.Fatalf("another print: %q, was %q, %v", b, a, err)
	}
}

// What a title was cut short in goes too: the start of a key or an address
// is not known for what it is.
func TestTitlesLeaveOutTheCutWord(t *testing.T) {
	for in, want := range map[string]string{
		"a whole title":                                "a whole title",
		"set the key to sk-ant-api03-Zq8L…":            "set the key to…",
		"write to someone.el…":                         "write to…",
		"someone.el…":                                  "",
		"把密钥改成 sk-ant-api0…":                           "把密钥改成…",
		"对比三种路由策略…":                                    "对比三种路由策略…",
		"load -----BEGIN RSA PRIVATE KEY----- MIIEow…": "load",
	} {
		if got := wholeWords(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	titlesHome(t, settings.Settings{}, fake{})
	if out, err := Titles(context.Background(), []string{"set the key to sk-ant-api03-Zq8L…"}); err != nil || !slices.Equal(out, []string{"set the key to…"}) {
		t.Errorf("as it goes: %q, %v", out, err)
	}
}
