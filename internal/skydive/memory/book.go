package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// Book has everyone's memory, a file for each in one folder.
type Book struct {
	mu     sync.Mutex
	stores map[string]*Store
	tasks  map[string]*Tasks
}

func dir() string { return appdir.Join(appdir.Config(), "skydive-memory") }

// Store is ChatGPT's memory of what these words name together: whose it
// is, and the account it is with.
func (b *Book) Store(of ...string) *Store {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	p := name("chatgpt-", of) + ".jsonl"
	if b.stores[p] == nil {
		b.stores[p] = Open(p)
	}
	return b.stores[p]
}

// Tasks are what another vendor's models were asked, as Store is.
func (b *Book) Tasks(of ...string) *Tasks {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	p := name("tasks-", of) + ".json"
	if b.tasks[p] == nil {
		b.tasks[p] = OpenTasks(p)
	}
	return b.tasks[p]
}

func name(kind string, of []string) string {
	sum := sha256.Sum256([]byte(strings.Join(of, "\x00")))
	return filepath.Join(dir(), kind+hex.EncodeToString(sum[:12]))
}

// open takes away, the first time, what nobody has added to in as long as
// anything is kept.
func (b *Book) open() {
	if b.stores != nil {
		return
	}
	b.stores, b.tasks = map[string]*Store{}, map[string]*Tasks{}
	l, _ := os.ReadDir(dir())
	for _, e := range l {
		if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > Days*24*time.Hour {
			_ = os.Remove(filepath.Join(dir(), e.Name()))
		}
	}
}

// Kept is whether anything is remembered, of anyone.
func Kept() bool {
	l, _ := os.ReadDir(dir())
	return len(l) > 0
}

// Forget takes away all that is remembered, of everyone. A session that is
// open keeps what it has until it is over, and leaves none of it.
func Forget() error { return os.RemoveAll(dir()) }
