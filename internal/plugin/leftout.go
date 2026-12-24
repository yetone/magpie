package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// A plugin that calls process.exit is stopped in the host (refuse in
// host.js). One that ends it some other way as it loads, a native module
// crashing or a signal from a program it runs, still ends every plugin's
// process, and no plugin started for as long as it was installed
// (meetingzw on X). The host is then started without it (startWithout).

// leftOutPath is plugin-left-out.json: the plugins the host died loading,
// by spec. It is a file, so magpie's next start doesn't run the crash
// again, and every magpie on this computer knows them. A plugin on it is
// tried again once what is installed or Bun isn't what it died with
// (leftOutKey), or the user switches it off and on, updates it or adds it
// again (letIn).
func leftOutPath() string { return filepath.Join(settings.Dir(), "plugin-left-out.json") }

var leftOutMu = filelock.Mutex{Path: func() string { return leftOutPath() + ".lock" }}

// leftOutAs is one of them: why it is left out, and what was installed.
type leftOutAs struct {
	Key string `json:"key"`
	Why string `json:"why"`
}

// leftOuts is what plugin-left-out.json has. One that can't be read says
// nothing of any plugin: each is loaded, and found again if it still
// crashes.
func leftOuts() map[string]leftOutAs {
	var m map[string]leftOutAs
	if b, err := steady.ReadFile(leftOutPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// changeLeftOut writes leftOuts as change leaves it, when it changes it.
func changeLeftOut(change func(m map[string]leftOutAs)) {
	leftOutMu.Lock()
	defer leftOutMu.Unlock()
	was := leftOuts()
	m := maps.Clone(was)
	if m == nil {
		m = map[string]leftOutAs{}
	}
	change(m)
	if maps.Equal(was, m) {
		return
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err == nil {
		err = writeWhole(leftOutPath(), append(b, '\n'))
	}
	if err != nil {
		log.Printf("plugins left out: noting them: %v", err)
	}
}

// leftOutKey is what the plugin at spec is loaded from and on: another
// one is another try.
func leftOutKey(spec, bun string) string {
	root := Target(spec)
	h := sha256.New()
	fmt.Fprintln(h, bun)
	if IsPath(spec) {
		files, _ := onPath(root, "walk", func() (string, error) {
			var w strings.Builder
			stampPath(&w, root)
			return w.String(), nil
		})
		fmt.Fprintln(h, files)
	} else {
		fmt.Fprintln(h, Version(spec))
		if fi, err := os.Stat(filepath.Join(root, "package.json")); err == nil {
			fmt.Fprintln(h, fi.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// leftOutFor is why the plugin at spec isn't given to a host on bun, ""
// when it is.
func leftOutFor(spec, bun string) string {
	was, ok := leftOuts()[spec]
	if !ok || was.Key != leftOutKey(spec, bun) {
		return ""
	}
	return was.Why
}

// letIn has the next host load the plugins at specs again.
func letIn(specs ...string) {
	was := leftOuts()
	if !slices.ContainsFunc(specs, func(s string) bool { _, ok := was[s]; return ok }) {
		return
	}
	changeLeftOut(func(m map[string]leftOutAs) {
		for _, s := range specs {
			delete(m, s)
		}
	})
}

// keepLeftOut drops those no longer on, whichever magpie switched them
// off: one switched on again is tried again. A list that can't be read
// drops none.
func keepLeftOut() {
	if len(leftOuts()) == 0 {
		return
	}
	l, err := LoadNow()
	if err != nil {
		return
	}
	changeLeftOut(func(m map[string]leftOutAs) {
		maps.DeleteFunc(m, func(s string, _ leftOutAs) bool {
			return !slices.ContainsFunc(l.Plugins, func(e Entry) bool { return e.Spec == s && !e.Off })
		})
	})
}

// loadDeath is the error of a host that died loading its plugins: spec is
// the one whose load it was, "" when they loaded side by side.
type loadDeath struct {
	spec string
	err  error
}

func (d *loadDeath) Error() string { return d.err.Error() }
func (d *loadDeath) Unwrap() error { return d.err }

// whileLoading is err, a loadDeath when h died once its plugins' loads
// had begun.
func (h *host) whileLoading(err error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.loading) == 0 {
		return err
	}
	return &loadDeath{h.loading[len(h.loading)-1], err}
}

// crashSearch is startWithout's, as far as it has got: the plugins to
// load first, and why each one found is left out.
type crashSearch struct {
	ahead []string
	out   map[string]string
}

// suspects are the plugins the host died loading in a search that didn't
// end. Under hostMu, as every start of the host is.
var suspects []string

// startWithout starts the host without the plugins it dies loading. They
// load one at a time, so the one whose load it died in is known. That one
// is loaded first the next time, before any other's, and left out only
// when the host dies in its load again: what killed it can be what
// another's load began, or nothing of the plugins at all (the system out
// of memory), and one left out stays out (leftOutPath).
//
// The caller's time can run out on the way, a gateway request's hooks
// having only its own: the next search goes on with the suspects this one
// had, or none would ever get to its end.
func startWithout(ctx context.Context, bun string) (*host, error) {
	s := &crashSearch{ahead: suspects, out: map[string]string{}}
	defer func() { suspects = s.ahead }()
	for {
		h, crashed, err := startWith(ctx, bun, s)
		var d *loadDeath
		if err == nil {
			s.ahead = nil
			changeLeftOut(func(m map[string]leftOutAs) {
				for spec, why := range s.out {
					m[spec] = leftOutAs{leftOutKey(spec, bun), why}
				}
			})
			return h, nil
		}
		if !crashed || !errors.As(err, &d) || d.spec == "" || ctx.Err() != nil {
			return nil, err
		}
		if !slices.Contains(s.ahead, d.spec) {
			s.ahead = append([]string{d.spec}, s.ahead...)
			continue
		}
		s.out[d.spec] = fmt.Sprintf("%s ended the process every plugin runs in while it loaded (%s), so the others were started without it. Update it, switch it off and on to try again, or remove it on Plugins › Installed.", d.spec, d.err)
	}
}
