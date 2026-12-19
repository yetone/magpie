package masking

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
)

type ruleTestModel struct {
	pii.Model
	min  float64
	find func(context.Context, []string) ([][]redact.Found, error)
}

func (m ruleTestModel) MinScore() float64 {
	if m.min == 0 {
		return pii.Floor
	}
	return m.min
}

func (m ruleTestModel) Find(ctx context.Context, texts []string) ([][]redact.Found, error) {
	return m.find(ctx, texts)
}

func heldBack(f func()) (recovered bool) {
	defer func() { recovered = recover() != nil }()
	f()
	return false
}

// A rule pack is fail-closed: an error, an incomplete answer, a timeout or
// the wrong number of results holds the request back instead of falling
// through to the built-in rules alone.
func TestRuleModelFailuresHoldTheRequestBack(t *testing.T) {
	was := strictWait
	strictWait = 30 * time.Millisecond
	t.Cleanup(func() { strictWait = was })
	errModel := ruleTestModel{find: func(context.Context, []string) ([][]redact.Found, error) {
		return nil, errors.New("launcher failed")
	}}
	partialModel := ruleTestModel{find: func(context.Context, []string) ([][]redact.Found, error) {
		return nil, &pii.Partial{Missing: 1, Of: 1, Err: context.DeadlineExceeded}
	}}
	timeoutModel := ruleTestModel{find: func(ctx context.Context, _ []string) ([][]redact.Found, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	shortModel := ruleTestModel{find: func(context.Context, []string) ([][]redact.Found, error) {
		return nil, nil
	}}
	longModel := ruleTestModel{find: func(context.Context, []string) ([][]redact.Found, error) {
		return [][]redact.Found{{}, {}}, nil
	}}
	for name, m := range map[string]pii.Model{
		"error": errModel, "partial": partialModel, "timeout": timeoutModel,
		"short": shortModel, "long": longModel,
	} {
		t.Run(name, func(t *testing.T) {
			if !heldBack(func() { ruleModel(context.Background(), m)([]string{"Alice"}) }) {
				t.Fatal("the rule pack failure was not held back")
			}
		})
	}
}

// A rule pack's own threshold still drops spans it is not sure of, while
// being behind never shortens its wait or lets a partial answer through.
func TestRuleModelKeepsThresholdAndFullWait(t *testing.T) {
	wasWait, wasDefault := strictWait, defaultWait
	strictWait, defaultWait = 80*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { strictWait, defaultWait = wasWait, wasDefault })
	behind.Store(time.Now().UnixNano())
	t.Cleanup(func() { behind.Store(0) })

	m := ruleTestModel{
		min: 0.5,
		find: func(ctx context.Context, texts []string) ([][]redact.Found, error) {
			select {
			case <-time.After(35 * time.Millisecond):
				return [][]redact.Found{{
					{Start: 0, End: 1, Label: "PERSON", Score: 0.2},
					{Start: 0, End: 1, Label: "PERSON", Score: 0.9},
				}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	got := ruleModel(context.Background(), m)([]string{"A"})
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Score != 0.9 {
		t.Fatalf("ruleModel kept %+v, want only the span above its threshold", got)
	}

	timeout := ruleTestModel{find: func(ctx context.Context, _ []string) ([][]redact.Found, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	if !heldBack(func() { ruleModel(context.Background(), timeout)([]string{"A"}) }) {
		t.Fatal("being behind let a rule pack answer incompletely")
	}
}

func writePluginState(t *testing.T, entries []plugin.Entry) {
	t.Helper()
	l, err := json.Marshal(plugin.List{Plugins: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	before := plugin.ListStamp()
	for plugin.ListStamp() == before {
		if err := os.WriteFile(plugin.ListPath(), l, 0o600); err != nil {
			t.Fatal(err)
		}
		if plugin.ListStamp() == before {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func rulePackFixture(t *testing.T, name string) (dir string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	// the command is the exact file, and Windows runs one only by an
	// executable extension, as a real Windows rule pack names it
	command := "rules"
	if runtime.GOOS == "windows" {
		command += ".exe"
	}
	launcher := filepath.Join(dir, command)
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, b, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := map[string]any{
		"name": name, "version": "1.0.0",
		"magpie": map[string]any{"privacyRules": map[string]any{
			"command": command, "name": "Rules",
			"categories": []any{map[string]any{"id": "uscc", "name": "USCC", "label": "USCC", "on": true}},
		}},
	}
	manifest, _ := json.Marshal(pkg)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func pluginKindByCategory(o redact.Options, category string) (redact.PluginKind, bool) {
	for _, kind := range o.PluginKinds {
		if kind.Cat == category {
			return kind, true
		}
	}
	return redact.PluginKind{}, false
}

// A rule pack reaches options() and the fingerprint when on, and leaves
// both when off. With masking off, Preview still asks for the active pack
// so the preview shows what turning masking on would do.
func TestRulePackOptionsFingerprintAndPreview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv(fakeRuleVar, "1")
	t.Setenv(fakeRuleValue, "USCC1234567890AB")
	t.Setenv(fakeRuleLabel, "USCC")
	dir := rulePackFixture(t, "rules-masking-test")
	writePluginState(t, []plugin.Entry{{Spec: dir}})
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		pii.RulePacks()
	})

	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	o := options()
	if len(o.ExtraModels) != 1 || o.ModelGeneration == "" {
		t.Fatalf("active rule pack options: models %d, generation %q, kinds %+v", len(o.ExtraModels), o.ModelGeneration, o.PluginKinds)
	}
	if kind, ok := pluginKindByCategory(o, "plugin:rules-masking-test:uscc"); !ok || kind.Off {
		t.Fatalf("active rule pack kind missing or off: %+v", kind)
	}
	if !o.CatOn["plugin:rules-masking-test:uscc"] {
		t.Fatalf("default category switch not carried: %+v", o.CatOn)
	}
	fpOn := Fingerprint(settings.Settings{RedactPersonal: true})

	// masking off: Preview turns personal data on and loads the active pack
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	out, hits, off := Preview("id USCC1234567890AB")
	if !off || len(hits) == 0 || !strings.Contains(out, "{{USCC_") {
		t.Fatalf("Preview with masking off: off=%v hits=%d out=%q", off, len(hits), out)
	}

	writePluginState(t, []plugin.Entry{{Spec: dir, Off: true}})
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	o = options()
	if len(o.ExtraModels) != 0 || o.ModelGeneration != "" {
		t.Fatalf("off rule pack still added models %d / generation %q", len(o.ExtraModels), o.ModelGeneration)
	}
	if kind, ok := pluginKindByCategory(o, "plugin:rules-masking-test:uscc"); !ok || !kind.Off {
		t.Fatalf("off rule pack kind not marked off: %+v", kind)
	}
	if fpOn == Fingerprint(settings.Settings{RedactPersonal: true}) {
		t.Fatal("turning the rule pack off did not change the fingerprint")
	}
}
