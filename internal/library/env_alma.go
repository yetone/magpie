package library

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/yetone/magpie/internal/agent"
)

// Alma (alviezhang on X) has no settings file for variables: it keeps them
// as Secrets (Settings › Secrets), in its database, reached through its
// API while it runs (agent/alma_secrets.go). Each secret whose env is on is
// in the environment of every shell Alma's agent starts and of its ACP
// agents, so a library variable for Alma is one of those, its note
// almaEnvNote.
//
// Alma never gives a value back, only when each secret last changed. So
// what magpie wrote is recorded with that time (EnvEntry.At): a secret
// listed with another time, or with env turned off, was changed in Alma
// and is the user's from then on. A secret magpie has no record of is the
// user's, never written over, whatever its value.

// almaEnvAt is where the Variables tab says Alma keeps them.
const almaEnvAt = "Alma › Settings › Secrets"

// almaEnvNote is the note a secret magpie set has in Alma's list.
const almaEnvNote = "From magpie's Library"

// almaSecrets is Alma's API for its secrets; a test fakes it.
var almaSecrets = struct {
	list func() ([]agent.AlmaSecret, error)
	set  func(name, value, note string) (agent.AlmaSecret, error)
	del  func(name string) error
}{agent.AlmaSecrets, agent.AlmaSetSecret, agent.AlmaDeleteSecret}

// syncAlmaEnv is syncEnv for Alma: want is the variables it is to have,
// a.Env what magpie set there before.
func (l *Library) syncAlmaEnv(t *Target, a *Applied, want map[string]string, res *Result) {
	id := t.Agent.ID
	cur, err := almaSecrets.list()
	if err != nil {
		if t.Gone {
			// Alma uninstalled: its secrets went with it, or come back
			// with it, and the record waits for that
			return
		}
		for _, n := range slices.Sorted(maps.Keys(want)) {
			res.fail(id, "env:"+n, err)
		}
		if len(want) == 0 {
			res.fail(id, "env", err)
		}
		return
	}
	at := map[string]string{} // when each secret Alma gives its runs last changed
	have := map[string]bool{}
	for _, s := range cur {
		have[s.Name] = true
		if s.Env {
			at[s.Name] = s.UpdatedAt
		}
	}
	var kept []EnvEntry
	mine := map[string]bool{} // names whose record stands, or that magpie set now
	changed := false
	for _, rec := range a.Env {
		w, wanted := want[rec.Name]
		switch {
		case rec.At == "" || at[rec.Name] != rec.At:
			// gone, turned off or changed in Alma: the user's now
		case wanted && w == rec.Value:
			kept = append(kept, rec)
			mine[rec.Name] = true
		case wanted:
			s, err := almaSecrets.set(rec.Name, w, almaEnvNote)
			if err != nil {
				res.fail(id, "env:"+rec.Name, err)
				kept = append(kept, rec)
				mine[rec.Name] = true
				continue
			}
			kept = append(kept, EnvEntry{Name: rec.Name, Value: w, At: s.UpdatedAt})
			mine[rec.Name] = true
			changed = true
		default:
			if err := almaSecrets.del(rec.Name); err != nil {
				res.fail(id, "env", fmt.Errorf("taking %s out of Alma's secrets: %w", rec.Name, err))
				kept = append(kept, rec)
				continue
			}
			changed = true
		}
	}
	for _, n := range slices.Sorted(maps.Keys(want)) {
		if mine[n] {
			continue
		}
		if why := agent.AlmaSecretName(n); why != "" {
			res.unfit(id, "env:"+n, errors.New(why))
			continue
		}
		if have[n] {
			res.fail(id, "env:"+n, fmt.Errorf("Alma already has a secret called %s: magpie leaves it as it is", n))
			continue
		}
		if t.Gone {
			continue
		}
		s, err := almaSecrets.set(n, want[n], almaEnvNote)
		if err != nil {
			res.fail(id, "env:"+n, err)
			continue
		}
		kept = append(kept, EnvEntry{Name: n, Value: want[n], At: s.UpdatedAt})
		changed = true
	}
	if changed {
		res.changed(id)
	}
	a.Env = kept
}
