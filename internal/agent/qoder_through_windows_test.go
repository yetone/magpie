//go:build windows

package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"golang.org/x/sys/windows"
)

// A running Qoder can lock settings.json against replacement: return the
// error and keep its bytes, then allow the same switch after it releases it.
func TestQoderBiliLockedSettings(t *testing.T) {
	for _, build := range []qoderBuild{qoderGlobal, qoderChina} {
		t.Run(build.id, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("QODER_CONFIG_DIR", "")
			t.Setenv("QODERCN_CONFIG_DIR", "")
			if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"pro"}}); err != nil {
				t.Fatal(err)
			}
			a := qoderSite(home, build)
			if err := os.MkdirAll(filepath.Dir(a.Path), 0o700); err != nil {
				t.Fatal(err)
			}
			before := []byte(`{"model":{"name":"magpie/deepseek/pro"},"providers":{"magpie":{"baseUrl":"` + gatewayV1() + `","apiKey":"` + gateway.TokenFor(build.id) + `"}}}`)
			if err := os.WriteFile(a.Path, before, 0o600); err != nil {
				t.Fatal(err)
			}
			name, err := windows.UTF16PtrFromString(a.Path)
			if err != nil {
				t.Fatal(err)
			}
			h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if h != windows.InvalidHandle {
					windows.CloseHandle(h)
				}
			})
			const prefix = "http://127.0.0.1:8787/bili/"
			if err := QoderThrough(a, prefix); err == nil {
				t.Fatal("writing locked settings unexpectedly succeeded")
			}
			if got, err := os.ReadFile(a.Path); err != nil || !bytes.Equal(got, before) {
				t.Fatalf("failed write changed settings: %v\n%s", err, got)
			}
			if err := windows.CloseHandle(h); err != nil {
				t.Fatal(err)
			}
			h = windows.InvalidHandle
			if err := QoderThrough(a, prefix); err != nil {
				t.Fatal(err)
			}
			if got := QoderURL(a); got != prefix+gatewayV1() {
				t.Fatalf("retry baseUrl = %q", got)
			}
		})
	}
}
