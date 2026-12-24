package agent

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// Ante's files are written once each: catalog.json's provider before the
// settings.json that asks for it, and settings.json first when magpie goes,
// by Disconnect or by a model of Ante's own picked.
func TestAnteFilesInOrder(t *testing.T) {
	home, catalog, settings := anteHome(t)
	a := ante(home)
	was, wasCatalog := readFile(settings), readFile(catalog)
	names := []string{"catalog.json", "settings.json"}
	if got := writeOrder(t, func() error { return a.Apply("model", "deepseek/pro") }, names...); !slices.Equal(got, names) {
		t.Errorf("connecting wrote %v", got)
	}
	if a.Check() != "" || a.Field("provider").Get() != magpieID {
		t.Fatalf("not connected: %q\n%s", a.Check(), readFile(settings))
	}
	if got := writeOrder(t, func() error { return a.Apply("model", "deepseek/flash") }, names...); !slices.Equal(got, names) {
		t.Errorf("another model wrote %v", got)
	}
	if got := writeOrder(t, a.Disconnect, names...); !slices.Equal(got, []string{"settings.json", "catalog.json"}) {
		t.Errorf("Disconnect wrote %v", got)
	}
	if !sameJSONText(t, readFile(settings), was) || !sameJSONText(t, readFile(catalog), wasCatalog) {
		t.Errorf("the files are\n%s\n%s", readFile(settings), readFile(catalog))
	}
	if err := a.Apply("model", "deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if got := writeOrder(t, func() error { return a.Apply("model", "claude-opus-5-5") }, names...); !slices.Equal(got, []string{"settings.json", "catalog.json"}) {
		t.Errorf("a model of Ante's own wrote %v", got)
	}
}

// What Ante saves in settings.json while magpie connects stays in it, and
// so does the connect.
func TestAnteSavedMeanwhileIsKept(t *testing.T) {
	home, _, settings := anteHome(t)
	a, saved := ante(home), false
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if !saved && filepath.Base(p) == "catalog.json" {
			saved = true
			writeFile(t, settings, strings.Replace(readFile(settings), `"theme": "default"`, `"theme": "light"`, 1))
		}
		return data
	}, func() error { return a.Apply("model", "deepseek/pro") }); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "theme"); !saved || v != "light" || a.Check() != "" || a.Field("provider").Get() != magpieID {
		t.Errorf("saved: %v, Check: %q, settings.json is\n%s", saved, a.Check(), readFile(settings))
	}
}
