package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A plugin that runs its vendor's CLI says how to install it (auth.cli):
// it is listed with the CLI's name and manual, magpie asks whether it is
// there and has the plugin install it, and gives up an install it no
// longer waits for (niuniu_8964 on X: agy in magpie's container).
func TestPluginInstallsItsCLI(t *testing.T) {
	sandbox(t)
	home := os.Getenv("HOME")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, name := range []string{"cliinstall", "importer"} {
		abs, _ := filepath.Abs("testdata/" + name)
		if _, err := Add(ctx, abs); err != nil {
			t.Fatal(err)
		}
	}
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cli, other *Provider
	for i := range ps {
		switch ps[i].ID {
		case "cliinstall":
			cli = &ps[i]
		case "importer":
			other = &ps[i]
		}
	}
	if cli == nil || other == nil {
		t.Fatalf("providers = %+v", ps)
	}
	if cli.CLI == nil || cli.CLI.Name != "Fake CLI" || cli.CLI.Manual != "curl -fsSL https://fake.invalid/install.sh | bash" {
		t.Fatalf("cliinstall's CLI = %+v", cli.CLI)
	}
	if other.CLI != nil {
		t.Errorf("a plugin with no auth.cli names one: %+v", other.CLI)
	}
	if _, err := CLIInstalled(ctx, "importer"); err == nil {
		t.Error("a plugin with no auth.cli answered whether its CLI is installed")
	}

	if in, err := CLIInstalled(ctx, "cliinstall"); err != nil || in {
		t.Fatalf("before the install: %v, %v", in, err)
	}
	os.WriteFile(filepath.Join(home, "cli-mode"), []byte("fail"), 0o600)
	if err := InstallCLI(ctx, "cliinstall"); err == nil || !strings.Contains(err.Error(), "the download was refused") {
		t.Fatalf("a failing install = %v", err)
	}

	// given up, the plugin's install hears of it and the call returns
	os.WriteFile(filepath.Join(home, "cli-mode"), []byte("hang"), 0o600)
	hctx, hcancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- InstallCLI(hctx, "cliinstall") }()
	time.Sleep(200 * time.Millisecond)
	hcancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a cancelled install returned no error")
		}
	case <-ctx.Done():
		t.Fatal("a cancelled install never returned")
	}
	for range 200 {
		if _, err := os.Stat(filepath.Join(home, "cli-aborted")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(home, "cli-aborted")); err != nil {
		t.Error("the plugin's install never heard it was given up")
	}

	// what the install says of its download reaches the caller, its
	// first and last always, nothing that isn't a count of bytes
	// (tmr11235 on X: OpenCode's 113 MB showed a spinner alone)
	os.Remove(filepath.Join(home, "cli-mode"))
	var mu sync.Mutex
	var told [][2]int64
	if err := InstallCLIProgress(ctx, "cliinstall", func(done, total int64) {
		mu.Lock()
		told = append(told, [2]int64{done, total})
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := append([][2]int64(nil), told...)
	mu.Unlock()
	if len(got) < 2 || got[0] != [2]int64{0, 300} || got[len(got)-1] != [2]int64{300, 300} {
		t.Fatalf("progress told = %v, want [0 300] first and [300 300] last", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i][0] < got[i-1][0] || got[i][1] != 300 {
			t.Fatalf("progress told = %v", got)
		}
	}
	cliProgress.Lock()
	left := len(cliProgress.m)
	cliProgress.Unlock()
	if left != 0 {
		t.Errorf("%d providers still listen for progress after the install", left)
	}
	if in, err := CLIInstalled(ctx, "cliinstall"); err != nil || !in {
		t.Fatalf("after the install: %v, %v", in, err)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("ran out of time")
	}
}
