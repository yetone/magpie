package agent

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

const stepcodeOwnConfig = `# mine
defaultProvider = "native"
defaultModel = "test"
enabledModels = ["native/test"]
theme = "dark"
`

const stepcodeOwnModels = `{"providers":{"native":{"name":"Native"}}}`

func stepcodeOwnFiles(t *testing.T) (a *Agent, config, models string) {
	t.Helper()
	home, _ := museHome(t)
	dir := filepath.Join(home, ".stepcode")
	config, models = filepath.Join(dir, "config.toml"), filepath.Join(dir, "models.json")
	stepcodeWriteTestFile(t, config, stepcodeOwnConfig)
	stepcodeWriteTestFile(t, models, stepcodeOwnModels)
	return stepcode(home), config, models
}

// StepCode's files are written once each: models.json's provider before the
// config.toml that asks for it, and config.toml first when magpie goes, by
// Disconnect or by a model of its own picked.
func TestStepCodeFilesInOrder(t *testing.T) {
	a, config, models := stepcodeOwnFiles(t)
	names := []string{"models.json", "config.toml"}
	back := []string{"config.toml", "models.json"}
	if got := writeOrder(t, func() error { return a.Apply("model", "magpie/deepseek/pro") }, names...); !slices.Equal(got, names) {
		t.Errorf("connecting wrote %v", got)
	}
	if a.Check() != "" || a.Field("model").Get() != "magpie/deepseek/pro" {
		t.Fatalf("not connected: %q\n%s", a.Check(), readFile(config))
	}
	if got := writeOrder(t, a.Disconnect, names...); !slices.Equal(got, back) {
		t.Errorf("Disconnect wrote %v", got)
	}
	// the scope put back is written as toml writes one, in single quotes
	if got := strings.ReplaceAll(readFile(config), "'", `"`); got != stepcodeOwnConfig || !sameJSONText(t, readFile(models), stepcodeOwnModels) {
		t.Errorf("the files are\n%s\n%s", got, readFile(models))
	}
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if got := writeOrder(t, func() error { return a.Apply("model", "native/test") }, names...); !slices.Equal(got, back) {
		t.Errorf("a model of StepCode's own wrote %v", got)
	}
}

// A connect whose config.toml can't be written leaves StepCode as it was.
func TestStepCodeConnectFailsWhole(t *testing.T) {
	a, config, models := stepcodeOwnFiles(t)
	injected, err := failRestoreOnce(t, config, "deepseek/pro", func() error { return a.Apply("model", "magpie/deepseek/pro") })
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; the change said %v", injected, err)
	}
	if strings.Contains(err.Error(), "\x00") {
		t.Errorf("the error names a file in memory: %q", err)
	}
	if readFile(config) != stepcodeOwnConfig || readFile(models) != stepcodeOwnModels {
		t.Errorf("the files are\n%s\n%s", readFile(config), readFile(models))
	}
	if st := stashShared(); st["stepcode.wiring"] != "" {
		t.Errorf("the stash holds %v", st)
	}
}

// What StepCode saves in config.toml while magpie connects stays in it, and
// so does the connect.
func TestStepCodeSavedMeanwhileIsKept(t *testing.T) {
	a, config, _ := stepcodeOwnFiles(t)
	saved := false
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if !saved && filepath.Base(p) == "models.json" {
			saved = true
			writeFile(t, config, strings.Replace(stepcodeOwnConfig, `theme = "dark"`, `theme = "light"`, 1))
		}
		return data
	}, func() error { return a.Apply("model", "magpie/deepseek/pro") }); err != nil {
		t.Fatal(err)
	}
	if got := readFile(config); !saved || !strings.Contains(got, `theme = "light"`) || a.Check() != "" || a.Field("model").Get() != "magpie/deepseek/pro" {
		t.Errorf("saved: %v, Check: %q, config.toml is\n%s", saved, a.Check(), got)
	}
}
