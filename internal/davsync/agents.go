package davsync

// The agents each computer has (立夏 on Discord): with the library synced,
// each computer puts its agents, and where each keeps its instructions,
// MCP servers, skills and subagents (library.Mine), at
// magpie/usage/<id>.magpie-agents beside the shared usage, sealed with the
// passphrase alike, and brings the others' in for the Library to list
// (library.SetElsewhere). A computer writes and deletes its own record
// alone, so none erases another's; one that follows the server (never
// writing the backup file) puts its own all the same, as it does its
// usage. The record is nothing of the backup, nor of what is hashed to
// tell whether it changed: what is ticked for another computer's agent
// goes in the library as any tick does. With the library not synced, a
// computer takes its record off the server and lists none of the
// others'.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/usage"
)

const agentsExt = ".magpie-agents"

// agentsEvery is how often a sync looks at the agents, here and on the
// others; a sync asked for (SyncNow) looks whatever the time. agentsAgain
// is how long a record not changed waits to be put up again, so the
// others can tell a computer still syncing from one gone
// (library.elsewhereFor).
var (
	agentsEvery = 15 * time.Minute
	agentsAgain = 7 * 24 * time.Hour
)

// agentsSkipped leaves the agents out of a sync: the package's tests that
// count a sync's requests count the backup's and usage's (main_test.go).
var agentsSkipped bool

// agentsState is what was put and brought in, kept with the sync's state.
type agentsState struct {
	At time.Time `json:"at,omitzero"`
	// Sent is this computer's record as last put, hashed (its time left
	// out), and SentAt when
	Sent   string    `json:"sent,omitempty"`
	SentAt time.Time `json:"sentAt,omitzero"`
	// Got are the other computers' records brought in, each at the
	// version listed
	Got map[string]string `json:"got,omitempty"`
	// Off is the library's parts this computer left out at the last look
	Off   []string `json:"off,omitempty"`
	Error string   `json:"error,omitempty"`
}

// shareAgents puts this computer's agents on the server and brings the
// others' in. Its failure is kept apart from the sync's, as usage's is.
func shareAgents(ctx context.Context, c Config, st *state, force bool) {
	if agentsSkipped {
		return
	}
	if !c.library() {
		if a := st.Agents; a != nil && a.Sent != "" {
			if fs, ok := filesOf(c); ok {
				id, _ := usage.Computer()
				if err := fs.remove(ctx, id+agentsExt); err != nil {
					log.Printf("davsync: taking this computer's agents off the server: %v", err)
				}
			}
		}
		st.Agents = nil
		if err := library.SetElsewhere(nil, nil); err != nil {
			log.Printf("davsync: %v", err)
		}
		return
	}
	a := st.Agents
	if a == nil {
		a = &agentsState{}
		st.Agents = a
	}
	// a part turned off or on here changes what the others' agents are
	// offered at once
	if !force && time.Since(a.At) < agentsEvery && slices.Equal(a.Off, c.libOff()) {
		return
	}
	fs, ok := filesOf(c)
	if !ok {
		return
	}
	a.Error = ""
	if err := agentsWith(ctx, c, a, fs); err != nil {
		a.Error = err.Error()
		return
	}
	a.At, a.Off = time.Now(), c.libOff()
}

func filesOf(c Config) (files, bool) {
	r, err := newRemote(c)
	if err != nil {
		return nil, false
	}
	fs, ok := r.(files)
	return fs, ok
}

func agentsWith(ctx context.Context, c Config, a *agentsState, fs files) error {
	id, name := usage.Computer()
	mine := library.Computer{ID: id, Name: name, Off: c.libOff(), Agents: library.Mine()}
	plain, err := json.Marshal(mine)
	if err != nil {
		return err
	}
	if h := sum(plain); a.Sent != h || time.Since(a.SentAt) > agentsAgain {
		mine.At = time.Now()
		if plain, err = json.Marshal(mine); err != nil {
			return err
		}
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		w.Write(plain)
		w.Close()
		sealed, err := backup.SealData(z.Bytes(), c.Passphrase)
		if err != nil {
			return err
		}
		if err := fs.write(ctx, id+agentsExt, sealed); err != nil {
			return err
		}
		a.Sent, a.SentAt = h, mine.At
	}
	listed, err := fs.list(ctx)
	if err != nil {
		return err
	}
	kept := map[string]library.Computer{}
	for _, k := range library.ElsewhereKept() {
		kept[k.ID] = k
	}
	if a.Got == nil {
		a.Got = map[string]string{}
	}
	var others []library.Computer
	var errs []error
	for f, ver := range listed {
		who, ok := strings.CutSuffix(f, agentsExt)
		if !ok || who == id || !usage.ValidComputer(who) {
			continue
		}
		if k, ok := kept[who]; ok && ver != "" && a.Got[f] == ver {
			others = append(others, k)
			continue
		}
		b, err := readSealed(ctx, fs, f, c.Passphrase)
		var rec library.Computer
		if err == nil {
			err = json.Unmarshal(b, &rec)
		}
		if err == nil && rec.ID != who { // named for another: left alone
			err = fmt.Errorf("%s holds the agents of %s", f, rec.ID)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reading %s: %w", f, err))
			delete(a.Got, f)
			continue
		}
		others = append(others, rec)
		a.Got[f] = ver
	}
	for f := range a.Got {
		if _, ok := listed[f]; !ok {
			delete(a.Got, f)
		}
	}
	if err := library.SetElsewhere(c.libOff(), others); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
