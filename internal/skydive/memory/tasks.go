package memory

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/steady"
)

const (
	// tasksMost is how many tasks a model that keeps nothing itself is
	// told of, and wordsMost how much of what was said of each.
	tasksMost = 10
	wordsMost = 300
)

// Task is one that was done, as a model that keeps nothing itself is told
// of it.
type Task struct {
	At    time.Time `json:"at"`    // it ended
	Asked string    `json:"asked"` // the user's words
	Said  string    `json:"said"`  // the model's last
	Ended string    `json:"ended"` // how, "" when it was done
}

// Tasks are the last ones one person had one vendor's models do.
type Tasks struct {
	path string
	mu   sync.Mutex
	ram  []Task // those of a Tasks without a file
}

// OpenTasks gives the tasks kept in the file at path, which need not be
// there; "" keeps them as long as the Tasks.
func OpenTasks(path string) *Tasks { return &Tasks{path: path} }

// Last are the tasks still told of, the oldest first.
func (t *Tasks) Last(now time.Time) []Task {
	t.mu.Lock()
	defer t.mu.Unlock()
	l, _ := t.last(now)
	return l
}

func (t *Tasks) last(now time.Time) ([]Task, error) {
	l := slices.Clone(t.ram)
	if t.path != "" {
		b, err := os.ReadFile(t.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err == nil {
			err = json.Unmarshal(b, &l)
		}
		if err != nil {
			return nil, err
		}
	}
	l = slices.DeleteFunc(l, func(k Task) bool { return now.Sub(k.At) > Days*24*time.Hour })
	return l[max(0, len(l)-tasksMost):], nil
}

// Add keeps k. One that couldn't be read before isn't written over.
func (t *Tasks) Add(k Task) error {
	k.Asked, k.Said = short(k.Asked), short(k.Said)
	t.mu.Lock()
	defer t.mu.Unlock()
	l, err := t.last(k.At)
	if err != nil {
		return err
	}
	l = append(l, k)
	l = l[max(0, len(l)-tasksMost):]
	if t.path == "" {
		t.ram = l
		return nil
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o700); err != nil {
		return err
	}
	return steady.WriteFile(t.path, b, 0o600)
}

func short(s string) string {
	if r := []rune(s); len(r) > wordsMost {
		return string(r[:wordsMost]) + "…"
	}
	return s
}
