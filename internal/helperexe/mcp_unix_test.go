//go:build darwin || linux

package helperexe

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/ownmcp"
)

// The small program itself, run as an agent runs `magpie mcp memory`: it
// finds the gateway by the settings, and turns back into magpie where it
// can't read them.
func TestSmallProgramServesMCP(t *testing.T) {
	small := filepath.Join(t.TempDir(), "magpie")
	build := exec.Command("go", "build", "-o", small, "./cmd")
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var asked atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked.Store(r.URL.Path + " " + r.Header.Get("Authorization") + " " + string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	home := t.TempDir()
	set := filepath.Join(home, ".config", "magpie", "settings.json")
	if err := os.MkdirAll(filepath.Dir(set), 0o700); err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(home, "full")
	if err := os.WriteFile(full, []byte("#!/bin/sh\necho \"full: $*, $MAGPIE_MCP_FULL\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(settings string, args ...string) (string, string, error) {
		if err := os.WriteFile(set, []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(small, args...)
		cmd.Dir = home
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", ownmcp.Env + "=" + full}
		cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
		var out, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errs
		err := cmd.Run()
		return out.String(), errs.String(), err
	}
	out, errs, err := run(fmt.Sprintf(`{"port":%s}`, u.Port()), "mcp", "memory")
	if err != nil || out != `{"jsonrpc":"2.0","id":1,"result":{}}`+"\n" || errs != "" {
		t.Errorf("%q, %q, %v", out, errs, err)
	}
	if got, want := asked.Load(), `/mcp/magpie/memory Bearer magpie {"jsonrpc":"2.0","id":1,"method":"ping"}`; got != want {
		t.Errorf("asked %q, want %q", got, want)
	}
	if out, _, err = run(`{"port":`, "mcp", "memory"); err != nil || out != "full: mcp memory, "+full+"\n" {
		t.Errorf("with settings it can't read: %q, %v", out, err)
	}
	if out, errs, err = run("{}", "mcp", "image"); err == nil || out != "" || !strings.Contains(errs, "no MCP server") {
		t.Errorf("a server it hasn't: %q, %q, %v", out, errs, err)
	}
}
