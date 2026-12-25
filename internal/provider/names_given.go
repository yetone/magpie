package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// WorkBuddy is given its models' names as their ids (buddyIDs in
// internal/agent), and a conversation keeps the id it was started with. A
// name is not an id, though: it carries the provider's, which the user may
// change (a subscription's display name, a provider's own name), and
// Provider in model names puts it in or takes it out. So every name given
// is kept with the model it was given for, and AgentNamed takes a former
// one back to that model.

// namesGivenMost is how many names are kept for an agent before those of
// models it is given no longer go.
var namesGivenMost = 4000

func namesGivenPath() string { return filepath.Join(settings.Dir(), "names-given.json") }

// namesGivenMu keeps the file to one writer at a time, across the magpies
// on the computer too.
var namesGivenMu = filelock.Mutex{Path: func() string { return namesGivenPath() + ".lock" }}

// readNamesGiven is the file's names: agent, then name, then the catalog
// id of the model it was given for. None yet is none; a file that can't be
// read or parsed is an error, never taken for none.
func readNamesGiven() (map[string]map[string]string, error) {
	all, err := filememo.Read("names given", namesGivenPath(), func(b []byte) (map[string]map[string]string, error) {
		var all map[string]map[string]string
		if err := json.Unmarshal(b, &all); err != nil {
			return nil, fmt.Errorf("%s: %w", namesGivenPath(), err)
		}
		return all, nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return all, err
}

// NoteNamesGiven keeps names, each with the catalog id of the model agent
// was given it for, beside the ones it was given before.
func NoteNamesGiven(agent string, names map[string]string) error {
	if len(names) == 0 {
		return nil
	}
	namesGivenMu.Lock()
	defer namesGivenMu.Unlock()
	all, err := readNamesGiven()
	if err != nil {
		return err
	}
	had := all[agent]
	now := maps.Clone(had)
	if now == nil {
		now = map[string]string{}
	}
	maps.Copy(now, names)
	if len(now) > namesGivenMost {
		here := map[string]bool{}
		for _, id := range names {
			here[id] = true
		}
		maps.DeleteFunc(now, func(_, id string) bool { return !here[id] })
	}
	if maps.Equal(had, now) {
		return nil
	}
	out := maps.Clone(all) // all is filememo's, read by others
	if out == nil {
		out = map[string]map[string]string{}
	}
	out[agent] = now
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
		return err
	}
	return writeChanged(namesGivenPath(), append(b, '\n'), 0o600)
}

// NameGiven is the catalog id of the model agent was last given name for,
// "" when it wasn't, or when the file can't be read.
func NameGiven(agent, name string) string {
	all, err := readNamesGiven()
	if err != nil {
		return ""
	}
	return all[agent][name]
}
