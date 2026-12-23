package steady

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// onWindows has files behave as Windows' do: a rename over a file held
// open is refused. Its open says a reader is in the file until the func it
// gives is called, and its refused is how many renames were.
func onWindows(t *testing.T) (open func() func(), refused func() int) {
	t.Helper()
	var mu sync.Mutex
	in, no := 0, 0
	open = func() func() {
		mu.Lock()
		defer mu.Unlock()
		in++
		return func() { mu.Lock(); defer mu.Unlock(); in-- }
	}
	windows = true
	rename = func(from, to string) error {
		mu.Lock()
		defer mu.Unlock()
		if in > 0 {
			no++
			return errors.New("access is denied")
		}
		return os.Rename(from, to)
	}
	was := readInto
	t.Cleanup(func() {
		windows, rename, readFile, readInto = false, os.Rename, os.ReadFile, was
	})
	return open, func() int { mu.Lock(); defer mu.Unlock(); return no }
}

// A write isn't refused by this process's own readers of the file: it
// waits for the ones in it and goes before the ones that come after. It
// was tried 50 times and given up, with somebody reading each time, and
// the sign-in being saved was lost.
func TestRenameWaitsForOwnReaders(t *testing.T) {
	reads := map[string]func(string) error{
		"ReadFile":      func(p string) error { _, err := ReadFile(p); return err },
		"ReadThere":     func(p string) error { _, err := ReadThere(p); return err },
		"ReadThereInto": func(p string) error { _, err := ReadThereInto(p, nil); return err },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			open, refused := onWindows(t)
			p := filepath.Join(t.TempDir(), "logins.json")
			os.WriteFile(p, []byte("old"), 0o600)
			opened, let := make(chan struct{}), make(chan struct{})
			var once sync.Once
			held := func() {
				defer open()()
				once.Do(func() { close(opened); <-let })
			}
			readFile = func(p string) ([]byte, error) { held(); return os.ReadFile(p) }
			readInto = func(p string, buf []byte) ([]byte, error) { held(); return os.ReadFile(p) }
			got := make(chan error, 1)
			go func() { got <- read(p) }()
			<-opened
			wrote := make(chan error, 1)
			go func() { wrote <- WriteFile(p, []byte("new"), 0o600) }()
			// the reader is in the file until the write is refused, or is
			// at the gate behind it
			for {
				gatesMu.Lock()
				g := gates[filepath.Clean(p)]
				waiting := g != nil && g.users == 2 && !g.TryRLock()
				if g != nil && g.users == 2 && !waiting {
					g.RUnlock()
				}
				gatesMu.Unlock()
				if waiting || refused() > 0 {
					break
				}
				time.Sleep(time.Millisecond)
			}
			close(let)
			if err := <-wrote; err != nil {
				t.Fatal(err)
			}
			if err := <-got; err != nil {
				t.Fatal(err)
			}
			if n := refused(); n != 0 {
				t.Errorf("the write was refused %d times by magpie's own reader", n)
			}
			if b, _ := os.ReadFile(p); string(b) != "new" {
				t.Errorf("the file holds %q", b)
			}
			gatesMu.Lock()
			defer gatesMu.Unlock()
			if len(gates) != 0 {
				t.Errorf("%d gates kept with nobody at them", len(gates))
			}
		})
	}
}

// Another program holding the file keeps a write trying, not the readers
// here waiting: the gate is held for a try alone.
func TestReadersPassAWriteAnotherProgramRefuses(t *testing.T) {
	open, refused := onWindows(t)
	p := filepath.Join(t.TempDir(), "logins.json")
	os.WriteFile(p, []byte("old"), 0o600)
	letGo := open() // another program's: not at the gate
	wrote := make(chan error, 1)
	go func() { wrote <- WriteFile(p, []byte("new"), 0o600) }()
	for refused() == 0 {
		time.Sleep(time.Millisecond)
	}
	// read while the write is still refused, or it would have gone through
	if b, err := ReadFile(p); err != nil || string(b) != "old" {
		t.Errorf("read %q, %v", b, err)
	}
	letGo()
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if b, err := ReadFile(p); err != nil || string(b) != "new" {
		t.Errorf("read after it %q, %v", b, err)
	}
}
