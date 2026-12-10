//go:build darwin || linux

package filememo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// BenchmarkWatchOthersFolderWrites is a write to a file beside the
// followed ones, as magpie makes every few seconds in ~/.config/magpie
// (affinity, warm-ups, balances): written whole into a folder of 120
// files, six of them followed. cpu-ns/op is the whole process's, the
// watcher's included.
func BenchmarkWatchOthersFolderWrites(b *testing.B) {
	dir := b.TempDir()
	for i := range 114 {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("other-%03d.json", i)), []byte("{}"), 0o600)
	}
	var followed []string
	for _, n := range []string{"settings.json", "providers.json", "plugins.json", "plugin-tools.json", "caller-keys.json", "plugins.yml"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("{}"), 0o600)
		followed = append(followed, p)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Watch(ctx, followed...); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); OthersEvery() != othersWatched; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			b.Fatal("the watch never started")
		}
	}
	// written beside the folder and renamed into it: fsnotify's kqueue
	// watcher, looking at a temp file in the folder after it was renamed
	// away, gives up the watch on the lstat that fails, now and then on a
	// real ~/.config/magpie and every time here
	other, tmp := filepath.Join(dir, "affinity.json"), filepath.Join(b.TempDir(), "affinity.json.tmp")
	cpu := func() time.Duration {
		var ru syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	b.ReportAllocs()
	b.ResetTimer()
	start := cpu()
	for i := 0; i < b.N; i++ {
		os.WriteFile(tmp, []byte(fmt.Sprintf(`{"n":%d}`, i)), 0o600)
		os.Rename(tmp, other)
		// as far apart as the watcher needs to see each on its own
		time.Sleep(200 * time.Microsecond)
	}
	// every write above is seen once a followed file's change, made after
	// them, is told
	w := Written()
	os.WriteFile(followed[0], []byte(`{"end":1}`), 0o600)
	select {
	case <-w:
	case <-time.After(30 * time.Second):
		b.Fatal("a followed file's change woke nothing")
	}
	b.ReportMetric(float64(cpu()-start)/float64(b.N), "cpu-ns/op")
}
