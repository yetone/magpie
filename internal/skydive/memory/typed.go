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
	// typedMost is how many of the words typed are kept, and typedBytes how
	// much in all: the newest are there whatever their length.
	typedMost  = 100
	typedBytes = 64 << 10
)

// said is something the user typed.
type said struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

var typedMu sync.Mutex

func typedPath() string { return filepath.Join(dir(), "typed.json") }

// Typed is what the user typed to any model, the newest first, each once.
func Typed(now time.Time) []string {
	typedMu.Lock()
	defer typedMu.Unlock()
	l, _ := typed(now)
	var texts []string
	for _, s := range slices.Backward(l) {
		texts = append(texts, s.Text)
	}
	return texts
}

func typed(now time.Time) ([]said, error) {
	b, err := os.ReadFile(typedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var l []said
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(l, func(s said) bool { return now.Sub(s.At) > Days*24*time.Hour }), nil
}

// AddTyped keeps text, for the user to bring back. What couldn't be read
// before isn't written over.
func AddTyped(text string, now time.Time) error {
	typedMu.Lock()
	defer typedMu.Unlock()
	l, err := typed(now)
	if err != nil {
		return err
	}
	l = append(slices.DeleteFunc(l, func(s said) bool { return s.Text == text }), said{now, text})
	from, size := len(l)-1, len(text)
	for from > 0 && len(l)-from < typedMost && size+len(l[from-1].Text) <= typedBytes {
		from--
		size += len(l[from].Text)
	}
	b, err := json.Marshal(l[from:])
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir(), 0o700); err != nil {
		return err
	}
	return steady.WriteFile(typedPath(), b, 0o600)
}
