package gateway

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// DoctorAgents is what the Agents page says of each agent on magpie, and
// DoctorAgentModels the model each of its fields is set to, for the
// fingerprint. The agent package reads their files, and the commands set
// both to it.
var (
	DoctorAgents      func() []Finding
	DoctorAgentModels func() map[string]map[string]string
)

// diskLow is where the usage log's disk is as good as full.
const diskLow = 100 << 20

// diskFree is appdir.DiskFree, for a test to stand in for.
var diskFree = appdir.DiskFree

// DoctorUsage is whether usage.jsonl can be written, and what its disk has
// left. The log is opened as an append opens it, and nothing is put in it.
func DoctorUsage() Finding {
	path := usage.Path()
	f := Finding{Check: "usage", About: filepath.Base(path), State: DoctorOK}
	h, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	switch {
	case err == nil:
		_ = h.Close()
	case errors.Is(err, fs.ErrNotExist):
		f.State, f.Why = DoctorUnknown, "nothing has been written to it yet"
	default:
		// the path would name the user's home folder
		if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
			err = pe.Err
		}
		f.State, f.Why = DoctorProblem, "it can't be written, so requests go uncounted: "+err.Error()
		return f
	}
	free, ok := diskFree(filepath.Dir(path))
	left := "what its disk has left isn't known"
	if ok {
		left = sizeWords(free) + " free on its disk"
	}
	if ok && free < diskLow {
		f.State, left = DoctorProblem, "only "+left
	}
	if f.Why != "" {
		left = f.Why + "; " + left
	}
	f.Why = left
	return f
}

func sizeWords(n int64) string {
	switch {
	case n >= 10<<30:
		return fmt.Sprintf("%d GB", n>>30)
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}

// fingerprintCovers is what the fingerprint is made of, said with it.
const fingerprintCovers = "covers the providers with their addresses, routing and how many accounts or keys are on, the models listed, the routing groups, the gateway's address and the models agents are set to. A changed key, an account's name or a sign-in doesn't change it"

// doctorConfig is a fingerprint of what this magpie is set to: the same on
// two reads when none of it moved, for telling whether a setup changed
// between two reports. It is made of ids and settings alone. Of a key, an
// account's name or email it holds nothing, and of accounts only how many.
func doctorConfig(on []provider.Provider, entries []provider.Entry) Finding {
	bare := func(ids []string) []string {
		out := []string{} // [] and not null, whichever way it is empty
		for _, id := range ids {
			id, _ = provider.MemberAccount(id)
			out = append(out, id)
		}
		return out
	}
	var ps, gs []map[string]any
	for _, p := range on {
		var at []string
		for _, u := range slices.Concat(p.SendsTo(), p.Addresses) {
			at = append(at, provider.OriginOf(u))
		}
		slices.Sort(at)
		seats := len(p.KeysOn())
		if p.Account != nil {
			seats = len(p.AccountsOn())
		}
		ps = append(ps, map[string]any{"id": p.ID, "preset": p.Preset, "addresses": bare(at), "seats": seats, "fallback": bare(p.Fallback),
			"routing": p.Routing, "sink": p.Sink, "useFirst": p.UseFirst, "noStandIn": p.NoStandIn, "affinity": p.Affinity, "onlyAgents": bare(p.OnlyAgents)})
	}
	for _, g := range provider.Groups() {
		if g.Disabled || g.Hidden {
			continue
		}
		var weights []string
		for id, w := range g.Weights {
			id, _ = provider.MemberAccount(id)
			weights = append(weights, fmt.Sprintf("%s=%d", id, w))
		}
		slices.Sort(weights)
		gs = append(gs, map[string]any{"id": g.ID, "routing": g.Routing, "affinity": g.Affinity, "members": bare(g.Members), "off": bare(g.Off), "ruleOnly": bare(g.RuleOnly),
			"weights": bare(weights), "noReroute": g.NoReroute, "sink": g.Sink, "noSink": g.NoSink})
	}
	byID := func(a, b map[string]any) int { return cmp.Compare(a["id"].(string), b["id"].(string)) }
	slices.SortStableFunc(ps, byID)
	slices.SortStableFunc(gs, byID)
	models := []string{}
	for _, e := range entries {
		models = append(models, e.ID)
	}
	slices.Sort(models)
	agents := map[string]map[string]string{}
	if DoctorAgentModels != nil {
		agents = DoctorAgentModels()
	}
	b, err := json.Marshal(map[string]any{"providers": ps, "groups": gs, "models": models, "agents": agents,
		"gateway": map[string]any{"addr": Addr(), "lan": settings.Ref().LAN}})
	if err != nil {
		return Finding{Check: "config", State: DoctorUnknown, Why: err.Error()}
	}
	sum := sha256.Sum256(b)
	return Finding{Check: "config", About: "sha256:" + hex.EncodeToString(sum[:]), State: DoctorOK, Why: fingerprintCovers}
}
