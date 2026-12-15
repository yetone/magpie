package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// optionsBodyOf is a request that sets spec's options to {"data": value}.
func optionsBodyOf(spec, value string) string {
	s, _ := json.Marshal(spec)
	return `{"spec":` + string(s) + `,"options":{"data":"` + value + `"}}`
}

// forgetPageSet lets spec's page set its options again at once.
func forgetPageSet(t *testing.T, spec string) {
	t.Cleanup(func() {
		pageSets.Lock()
		delete(pageSets.at, spec)
		pageSets.Unlock()
	})
}

// A page keeps more than 64 KiB of options, up to plugin.MaxOptions, and
// has them back after the host starts again (#5688, Threo9_ on X;
// skygunner's test).
func TestPluginPageLargeOptions(t *testing.T) {
	// {"data":"…"} is the value and 11 bytes
	for _, size := range []int{70 << 10, plugin.MaxOptions - 11} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			on, _ := pagePlugins(t)
			forgetPageSet(t, on)
			h := pageMux()
			value := strings.Repeat("x", size)
			w := do(h, httptest.NewRequest("POST", "/api/plugin-pages/options", strings.NewReader(optionsBodyOf(on, value))))
			if w.Code != http.StatusOK {
				t.Fatalf("save %d bytes: %d %.300s", size, w.Code, w.Body)
			}
			b, err := os.ReadFile(plugin.ListPath())
			if err != nil {
				t.Fatal(err)
			}
			var disk plugin.List
			if err := json.Unmarshal(b, &disk); err != nil || len(disk.Plugins) == 0 || disk.Plugins[0].Options["data"] != value {
				t.Fatalf("plugins.json doesn't keep them: %v", err)
			}
			plugin.Restart()
			spec, _ := json.Marshal(on)
			w = do(h, httptest.NewRequest("POST", "/api/plugin-pages/options", strings.NewReader(`{"spec":`+string(spec)+`}`)))
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got["data"] != value {
				t.Fatalf("read back: %d, same %v, %v", w.Code, got["data"] == value, err)
			}
		})
	}
}

// Over plugin.MaxOptions a page is told so with a code it can act on and
// words to show, never Go's "http: request body too large"; options under
// the request's limit and over MaxOptions are refused the same way.
func TestPluginPageOptionsOverTheLimit(t *testing.T) {
	for name, size := range map[string]int{
		"options": plugin.MaxOptions - 10, // 1 byte over, the request within
		"request": optionsBody + 1<<10,    // the request cut off unread
	} {
		t.Run(name, func(t *testing.T) {
			on, _ := pagePlugins(t)
			forgetPageSet(t, on)
			w := do(pageMux(), httptest.NewRequest("POST", "/api/plugin-pages/options", strings.NewReader(optionsBodyOf(on, strings.Repeat("x", size)))))
			overLimit(t, w)
			if b, err := os.ReadFile(plugin.ListPath()); err == nil && strings.Contains(string(b), `"data"`) {
				t.Error("options over the limit were saved")
			}
		})
	}
}

// The Plugins page's Options editor takes what a page can set, and is
// refused in the same words over it: it read 64 KiB and answered
// "unexpected EOF".
func TestPluginOptionsEditorTakesWhatAPageCan(t *testing.T) {
	on, _ := pagePlugins(t)
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	value := strings.Repeat("y", 70<<10)
	w := do(mux, httptest.NewRequest("POST", "/api/plugins/options", strings.NewReader(`{"Spec":`+jsonOf(on)+`,"Options":{"data":"`+value+`"}}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("70 KiB from the editor: %d %.300s", w.Code, w.Body)
	}
	if e := entryOf(on); e == nil || e.Options["data"] != value {
		t.Fatal("the editor's options weren't saved")
	}
	for _, size := range []int{plugin.MaxOptions, optionsBody} {
		w := do(mux, httptest.NewRequest("POST", "/api/plugins/options", strings.NewReader(`{"Spec":`+jsonOf(on)+`,"Options":{"data":"`+strings.Repeat("z", size)+`"}}`)))
		overLimit(t, w)
	}
	if e := entryOf(on); e == nil || e.Options["data"] != value {
		t.Error("a refused set changed the options")
	}
}

// A page's read past its 64 KiB is said in words, not Go's.
func TestPluginPageReadTooLargeSaid(t *testing.T) {
	on, _ := pagePlugins(t)
	body := `{"spec":` + jsonOf(on) + `,"read":"usage:summary","params":{"x":"` + strings.Repeat("x", 70<<10) + `"}}`
	w := do(pageMux(), httptest.NewRequest("POST", "/api/plugin-pages/read", strings.NewReader(body)))
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got["code"] != "too_large" || got["said"] != tooLargeSaid || got["limit"] != "64 KiB" {
		t.Fatalf("an oversize read: %d %s", w.Code, w.Body)
	}
}

// What the page says for either is a key i18n.js has in every language.
func TestTooLargeSaidIsTranslated(t *testing.T) {
	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{optionsTooLargeSaid, tooLargeSaid} {
		key, _ := json.Marshal(said)
		if n := strings.Count(string(words), string(key)+":"); n != 5 {
			t.Errorf("i18n.js has %q in %d languages, want zh, zh-TW, ja, de and ko", said, n)
		}
	}
	for n, want := range map[int64]string{64 << 10: "64 KiB", 1 << 20: "1 MiB", 3 << 19: "1.5 MiB", 100: "100 bytes"} {
		if got := sizeName(n); got != want {
			t.Errorf("sizeName(%d) = %q, want %q", n, got, want)
		}
	}
}

func overLimit(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusRequestEntityTooLarge || got["code"] != "options_too_large" || got["said"] != optionsTooLargeSaid || got["limit"] != "1 MiB" {
		t.Fatalf("over the limit: %d %.300s", w.Code, w.Body)
	}
	if strings.Contains(got["error"], "http:") {
		t.Errorf("Go's words: %q", got["error"])
	}
}

func jsonOf(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func entryOf(spec string) *plugin.Entry {
	for _, e := range plugin.Load().Plugins {
		if e.Spec == spec {
			return &e
		}
	}
	return nil
}
