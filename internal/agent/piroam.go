package agent

// Pi Roam (@earendil-works/pi-roam, a server a person's browsers and phone
// open their Pi sessions from; iwege on X) runs one or more named Pis, each
// with a config folder of its own. It asks no compatible endpoint which
// models it has: magpie added by hand in its Settings lists none, and says
// nothing, with /v1 or without. An endpoint's models come from its
// configuration alone, the Pi's models.json, in Pi's own words but for a
// closed root:
//
//	{"providers": {"magpie": {"name", "baseUrl", "api", "apiKey", "compat",
//	  "models": [{"id", "name", "reasoning", "contextWindow", …}]}}}
//
// So magpie writes providers.magpie there, as it does for Pi
// (piProviderOn), and Roam, which reads the file live, lists the models in
// its picker. An entry whose name is no provider of pi-ai's is a compatible
// endpoint; one with no models is refused (plugins/providers/
// check-config.ts, 1.12.0), so none is written while magpie has no model
// for it. The model a session runs on is Roam's own to keep.
//
// A Pi's folders (dist/src/files.js, pi-env's piFoldersOn):
//
//	config  ~/.config/pi/server/<name> on macOS and Windows, which read no
//	        variable; $XDG_CONFIG_HOME/pi/server/<name> elsewhere
//	data    ~/Library/Application Support/Pi/pis/<name> on macOS,
//	        %LOCALAPPDATA%\Pi\pis\<name>, $XDG_DATA_HOME/pi/pis/<name>
//
// A Pi is there when either is: the server makes both, and Roam lists its
// Pis by the second. One started with --dir keeps everything in that
// folder, which nothing names, so magpie can't find it.
//
// Every Pi there is gets the entry on Connect, and one added later on the
// next sync, while Pi Roam is connected. The stash keeps that it is
// (piRoamState) and in which Pis the entry is magpie's (piRoamPis): one the
// user takes out by hand stays out. Disconnect takes it out of each, and a
// file that says nothing else than before is put back byte for byte. A
// models.json that can't be read (half written, a slip in it) is left as it
// is, and the row says so: the next sync that can read it does what was
// missed, the entry put in or taken out.
//
// Roam won't read a config others can write (config/trust.js), so the
// folder is made 0700 and the file 0600. Its requests say what Pi's own do,
// "pi/1.12.0 (…)": pi-ai adds "pi-roam" for pi.dev alone. So its key names
// it, and its requests aren't counted as Pi's.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

const (
	piRoamID = "pi-roam"
	// piRoamEntry is magpie's provider in a Pi's models.json.
	piRoamEntry = "providers." + magpieID
	// the stash's: "on" once connected, "off" once disconnected; the Pis
	// whose entry is magpie's; those whose models.json magpie made
	piRoamState = piRoamID + ".state"
	piRoamPis   = piRoamID + ".pis"
	piRoamMade  = piRoamID + ".made"
)

// what the row says of a models.json magpie left alone (notice.go)
var (
	noticePiRoamBadJSON = newNotice("magpie can't read Pi Roam's {file}, so it left it alone: line {line} isn't valid JSON.")
	noticePiRoamUnread  = newNotice("magpie can't read Pi Roam's {file}, so it left it alone: {error}")
)

// piRoamPi is a Pi of Pi Roam's: its name and its models.json.
type piRoamPi struct{ name, path string }

// file is the Pi's models.json as the user is told of it.
func (p piRoamPi) file() string { return p.name + "/models.json" }

// piRoamRoots are the folders Pi Roam keeps its Pis' folders in, config and
// data, on goos.
func piRoamRoots(home, goos string) (config, data string) {
	abs := func(v, or string) string {
		if d := appdir.Getenv(v); filepath.IsAbs(d) {
			return d
		}
		return or
	}
	switch goos {
	case "darwin":
		return filepath.Join(home, ".config", "pi", "server"), filepath.Join(home, "Library", "Application Support", "Pi", "pis")
	case "windows":
		return filepath.Join(home, ".config", "pi", "server"), filepath.Join(abs("LOCALAPPDATA", filepath.Join(home, "AppData", "Local")), "Pi", "pis")
	}
	return filepath.Join(abs("XDG_CONFIG_HOME", filepath.Join(home, ".config")), "pi", "server"),
		filepath.Join(abs("XDG_DATA_HOME", filepath.Join(home, ".local", "share")), "pi", "pis")
}

// piRoamNamed says name can be a Pi's: /^[a-z0-9][a-z0-9_-]{0,31}$/.
func piRoamNamed(name string) bool {
	if name == "" || len(name) > 32 || name[0] == '-' || name[0] == '_' {
		return false
	}
	return strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_-") == ""
}

// piRoamFound are the Pis there are, "default" first; an error when a
// folder of theirs can't be listed, so which there are isn't known.
func piRoamFound(home string) ([]piRoamPi, error) {
	config, data := piRoamRoots(home, runtime.GOOS)
	var names []string
	for _, root := range []string{config, data} {
		es, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range es {
			if n := e.Name(); piRoamNamed(n) && !slices.Contains(names, n) && isDir(filepath.Join(root, n)) {
				names = append(names, n)
			}
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if (a == "default") != (b == "default") {
			if a == "default" {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	pis := make([]piRoamPi, 0, len(names))
	for _, n := range names {
		pis = append(pis, piRoamPi{n, filepath.Join(config, n, "models.json")})
	}
	return pis, nil
}

// errPiRoamEmpty is a models.json with nothing in it: one being written, as
// far as magpie can tell.
var errPiRoamEmpty = errors.New("the file is empty")

// fault is why the Pi's models.json can't be edited, nil when it can or
// isn't there.
func (p piRoamPi) fault() error {
	raw, err := edit.Read(p.path)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && raw == nil:
		return nil
	case err != nil:
		return err
	case len(bytes.TrimSpace(raw)) == 0:
		return errPiRoamEmpty
	}
	if err := edit.JSONFault(p.path, false); err != nil {
		return err
	}
	root := gjson.ParseBytes(jsonc.ToJSON(raw))
	if !root.IsObject() {
		return errors.New("it isn't a JSON object")
	}
	if ps := root.Get("providers"); ps.Exists() && !ps.IsObject() {
		return errors.New(`"providers" isn't a JSON object`)
	}
	return nil
}

// say is a fault in the user's words.
func (p piRoamPi) say(fault error) string {
	var bad *edit.BadJSON
	if errors.As(fault, &bad) {
		return noticePiRoamBadJSON.say("file", p.file(), "line", strconv.Itoa(bad.Line))
	}
	why := fault.Error()
	var at *fs.PathError
	if errors.As(fault, &at) {
		why = at.Err.Error() // without the whole path
	}
	return noticePiRoamUnread.say("file", p.file(), "error", why)
}

func piRoamKey() string { return agentKeyAt(piRoamID, gateway.URL()) }

// block is magpie's provider as the Pi's models.json is given it.
func (p piRoamPi) block() func() any {
	return piBlockKept(p.path, func() any {
		b := piProviderOn(piRoamID, magpieModels(piRoamID), gateway.URL(), "")
		b["apiKey"] = piRoamKey()
		return b
	})
}

// has says the Pi's models.json has an entry of magpie's: one the stash
// says it wrote, or with the key it gives Pi Roam alone. Another provider
// the user named magpie is theirs.
func (p piRoamPi) has(ours []string) bool {
	if !edit.HasJSON(p.path, piRoamEntry) {
		return false
	}
	if slices.Contains(ours, p.name) {
		return true
	}
	k, _ := edit.GetJSON(p.path, piRoamEntry+".apiKey")
	return k == piRoamKey() && strings.HasSuffix(k, "-"+piRoamID)
}

// copied is where the Pi's models.json is kept as it was before magpie.
func (p piRoamPi) copied() string { return p.path + ".before-magpie" }

// put writes magpie's entry into the Pi's models.json, made when there is
// none (made says so), a file of the user's copied aside first.
func (p piRoamPi) put() (made bool, err error) {
	raw, err := os.ReadFile(p.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		os.Remove(p.copied())
		if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
			return false, err
		}
		if err := os.WriteFile(p.path, []byte("{}\n"), 0o600); err != nil {
			return false, err
		}
		made = true
	case err != nil:
		return false, err
	default:
		os.Remove(p.copied())
		if err := os.WriteFile(p.copied(), raw, 0o600); err != nil {
			return false, err
		}
	}
	return made, edit.SetJSON(p.path, edit.KV{Path: piRoamEntry, Value: p.block()()})
}

// takeOut takes magpie's entry out of the Pi's models.json: a file magpie
// made goes when nothing else is in it, and one of the user's that says
// what it did before is put back as it was, a provider of theirs named
// magpie with it.
func (p piRoamPi) takeOut(made bool) error {
	if err := edit.DelJSON(p.path, piRoamEntry); err != nil {
		return err
	}
	cur, err := os.ReadFile(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		os.Remove(p.copied())
		return nil
	} else if err != nil {
		return err
	}
	// what the same edit leaves of a file
	left := func(raw []byte) []byte {
		out, err := edit.PatchJSON(raw, []edit.KV{{Path: piRoamEntry, Value: map[string]any{"name": magpieID}}}, []string{piRoamEntry})
		if err != nil {
			return nil
		}
		return out
	}
	was, err := os.ReadFile(p.copied())
	switch {
	case err == nil && bytes.Equal(cur, left(was)):
		err = edit.WriteAtomic(p.path, was)
	case err == nil:
		// changed while connected: it stays, but for a provider of the
		// user's own magpie's took the place of, and the empty object
		// magpie's leaves
		if own, ok := edit.GetJSONRaw(p.copied(), piRoamEntry); ok {
			err = edit.SetJSON(p.path, edit.KV{Path: piRoamEntry, Value: json.RawMessage(own)})
		} else if !edit.HasJSON(p.copied(), "providers") {
			err = p.dropEmpty()
		}
	case made && bytes.Equal(cur, left([]byte("{}\n"))) && !edit.IsLink(p.path) && !edit.IsHardLink(p.path):
		err = edit.Remove(p.path)
	case made:
		err = p.dropEmpty()
	default:
		err = nil
	}
	if err != nil {
		return err
	}
	os.Remove(p.copied())
	return nil
}

// dropEmpty takes out a providers with nothing in it.
func (p piRoamPi) dropEmpty() error {
	if v, ok := edit.GetJSON(p.path, "providers"); !ok || len(gjson.Parse(v).Map()) > 0 {
		return nil
	}
	return edit.DelJSON(p.path, "providers")
}

// piRoamNames are the Pis the stash names under key.
func piRoamNames(key string) []string { return strings.Fields(stashShared()[key]) }

func piRoam(home string) *Agent {
	// which there are is asked again by each change and sync; these are for
	// where they are looked at and put back
	found, _ := piRoamFound(home)
	config, _ := piRoamRoots(home, runtime.GOOS)
	path := filepath.Join(config, "default", "models.json")
	var paths []string
	for _, p := range found {
		paths = append(paths, p.path)
	}
	if len(paths) > 0 {
		path = paths[0]
	}
	// connected: an entry in one of them, or in one whose file can't be
	// read now. One a Disconnect couldn't take out of such a file is on its
	// way out
	wired := func() bool {
		ours, state := piRoamNames(piRoamPis), stashShared()[piRoamState]
		return slices.ContainsFunc(found, func(p piRoamPi) bool {
			mine := slices.Contains(ours, p.name)
			if state == "off" && mine {
				return false
			}
			return p.has(ours) || state == "on" && mine && p.fault() != nil
		})
	}
	// keep records what was done: the state, the Pis whose entry is
	// magpie's and those whose file it made
	keep := func(state string, ours, made []string) {
		kv := map[string]string{piRoamState: state, piRoamPis: strings.Join(ours, " "), piRoamMade: strings.Join(made, " ")}
		now := stashShared()
		for k, v := range kv {
			if now[k] == v {
				delete(kv, k)
			}
		}
		if len(kv) > 0 {
			stash(kv)
		}
	}
	// off takes the entry out of every Pi magpie put it in, but for a file
	// it can't read: that Pi stays recorded, for a sync that can
	off := func(pis []piRoamPi) error {
		ours, made := piRoamNames(piRoamPis), piRoamNames(piRoamMade)
		var left, leftMade []string
		for _, p := range pis {
			mine := slices.Contains(ours, p.name)
			if p.fault() != nil {
				if mine {
					left = append(left, p.name)
					if slices.Contains(made, p.name) {
						leftMade = append(leftMade, p.name)
					}
				}
				continue
			}
			if p.has(ours) {
				if err := p.takeOut(slices.Contains(made, p.name)); err != nil {
					return err
				}
			}
		}
		keep("off", left, leftMade)
		return nil
	}
	a := &Agent{
		ID: piRoamID, Name: "Pi Roam", Icon: "pi-roam-color", Bin: piRoamID,
		Aliases: []string{"roam", "piroam"},
		Dir:     config, Path: path,
		// a Pi of its own, not the command alone: there is nowhere to
		// write before Pi Roam first starts
		detect: func() bool { return len(found) > 0 },
		Notice: func() string {
			for _, p := range found {
				if err := p.fault(); err != nil {
					return p.say(err)
				}
			}
			return ""
		},
		Check: func() string {
			ours := piRoamNames(piRoamPis)
			for _, p := range found {
				if err := p.fault(); err != nil {
					return p.say(err)
				}
				if !p.has(ours) {
					continue
				}
				if s := wiringOff("Pi Roam", p.path, func(k string) (string, bool) { return edit.GetJSON(p.path, piRoamEntry+"."+k) },
					"baseUrl", gateway.URL()+"/v1", "apiKey", piRoamKey()); s != "" {
					return s
				}
			}
			return ""
		},
		// its picker lists the models picked for it (#1508)
		ListsModels: true, MenuLive: true,
	}
	a.Sync = func() error {
		ours := piRoamNames(piRoamPis)
		state := stashShared()[piRoamState]
		if state == "" && !wired() {
			return nil
		}
		pis, err := piRoamFound(home)
		if err != nil {
			return nil // which there are isn't known
		}
		if state == "off" && len(ours) > 0 {
			return off(pis) // what a Disconnect couldn't read
		}
		if len(sharedModels(piRoamID)) == 0 {
			return nil // Pi Roam refuses an entry with none
		}
		on, known := false, true
		for _, p := range pis {
			on = on || p.has(ours)
			if slices.Contains(ours, p.name) && p.fault() != nil {
				known = false
			}
		}
		// every entry taken out by hand: the user's switch-off. A Pi that
		// is gone took its own with it, which is none
		gone := !slices.ContainsFunc(pis, func(p piRoamPi) bool { return slices.Contains(ours, p.name) })
		add := state == "on" && !a.Disconnected() && (on || known && gone)
		var now, made []string
		for _, p := range pis {
			mine := slices.Contains(ours, p.name)
			switch {
			case p.fault() != nil:
			case p.has(ours):
				if err := syncJSON(p.path, piRoamEntry, p.block()); err != nil {
					return err
				}
				mine = true
			case add && !mine:
				m, err := p.put()
				if err != nil {
					return err
				}
				if mine = true; m {
					made = append(made, p.name)
				}
			}
			if mine {
				now = append(now, p.name)
				if slices.Contains(piRoamNames(piRoamMade), p.name) && !slices.Contains(made, p.name) {
					made = append(made, p.name)
				}
			}
		}
		if state == "on" {
			keep("on", now, made)
		}
		return nil
	}
	a.Fields = []Field{{
		// what a new session starts on is Roam's own: its session
		// defaults, in its database or pi.json, not models.json
		Key: "provider", Label: "provider", Wire: true,
		Get: func() string {
			if wired() {
				return magpieID
			}
			return ""
		},
		Set: func(v string) error {
			pis, err := piRoamFound(home)
			if err != nil {
				return err
			}
			if v == "" {
				return off(pis)
			}
			if len(sharedModels(piRoamID)) == 0 {
				return &NoModelsError{Agent: "Pi Roam"}
			}
			ours, had := piRoamNames(piRoamPis), piRoamNames(piRoamMade)
			var now, made []string
			var fault error
			for _, p := range pis {
				if err := p.fault(); err != nil {
					// left alone; the others don't wait for it
					if fault == nil {
						fault = errors.New(p.say(err))
					}
					if slices.Contains(ours, p.name) {
						now = append(now, p.name)
						if slices.Contains(had, p.name) {
							made = append(made, p.name)
						}
					}
					continue
				}
				m := slices.Contains(had, p.name)
				if p.has(ours) {
					err = syncJSON(p.path, piRoamEntry, p.block())
				} else {
					m, err = p.put()
				}
				if err != nil {
					return err
				}
				now = append(now, p.name)
				if m {
					made = append(made, p.name)
				}
			}
			if !slices.ContainsFunc(pis, func(p piRoamPi) bool { return p.fault() == nil && slices.Contains(now, p.name) }) {
				if fault == nil {
					fault = errors.New("Pi Roam has no Pi yet: start it once (pi-roam), then try again")
				}
				return fault
			}
			keep("on", now, made)
			return nil
		},
		Options: func(map[string]string) []Option {
			return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in Pi Roam's model picker"}}
		},
	}}
	return atomic(a, paths...)
}
