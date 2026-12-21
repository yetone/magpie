package agent

import (
	"slices"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// omp compacts a long conversation itself, a summary its own model writes,
// unless a model's remoteCompaction has it ask the provider (OipsAnthony on
// X: a provider set to compact natively, "Codex 在此服务商上原生压缩", left
// omp summarising on its own). With v2StreamingEnabled omp asks as Codex
// does: its turn's Responses body to baseUrl/responses, with a
// compaction_trigger last in input, and it takes the one compaction item
// the stream gives back, then replays it in place of the history
// (pi-agent-core compaction-v2-streaming.ts, omp 16.2.13 to 19.8.6). With
// enabled alone, or when that fails, it posts to baseUrl/responses/compact
// (compaction/openai.ts). Both are on openai-responses only: on
// anthropic-messages enabled asks Anthropic's own compaction, which the
// gateway doesn't relay. The gateway relays the trigger to a provider that
// compacts natively and gives its sealed item back, and makes the summary
// itself for one that doesn't (TestOmpRemoteCompactionV2Served,
// TestOmpRemoteCompactionV2AfterNativeOff, on the bodies a real omp 19.8.6
// sent from a models.yml written so; without it the same omp had its
// model write a summary).
//
// So magpie writes it on each model asked on openai-responses whose
// provider compacts natively (provider.NativeCompactionOf: a group's every
// member), and on no other: elsewhere omp's own summary stays as it was. In
// models.yml a model's remoteCompaction comes before the provider's, key by
// key (pi-coding-agent custom-models.ts mergeRemoteCompactionConfig), so a
// key the user set in magpie's provider block is left out of the model's,
// and theirs holds; modelOverrides come after both and hold on their own.

// ompRemoteCompactionSince is the first omp whose models.yml takes
// remoteCompaction.v2StreamingEnabled (pi-coding-agent 16.2.13,
// models-config-schema.ts); 16.2.12's has no V2.
const ompRemoteCompactionSince = "16.2.13"

// ompRemoteCompaction is a model's remoteCompaction in omp's models.yml
// (RemoteCompactionSchema): the keys magpie writes, each left out where
// the user's provider block sets it.
type ompRemoteCompaction struct {
	Enabled            *bool `yaml:"enabled,omitempty"`
	V2StreamingEnabled *bool `yaml:"v2StreamingEnabled,omitempty"`
}

func ompRemoteCompactionOn() *ompRemoteCompaction {
	on := true
	return &ompRemoteCompaction{Enabled: &on, V2StreamingEnabled: &on}
}

// ompCompactsNatively says which of magpie's models an omp at version is
// to ask for remote compaction, nil for none: an omp before
// ompRemoteCompactionSince, or one whose version isn't known, as
// ompTakesMax, or no provider set to compact natively.
func ompCompactsNatively(version string) func(id string) bool {
	if version == "" || Newer(ompRemoteCompactionSince, version) {
		return nil
	}
	return provider.NativeCompactionOf()
}

// ompRemoteCompactionKept is e with remoteCompaction only on the models
// asked on openai-responses, after the protocol picked and an api the user
// typed for the provider (ompOn, ompAPIKept), less each key the user set in
// magpie's provider block of the models.yml at path.
func ompRemoteCompactionKept(path string, e ompProviderEntry) ompProviderEntry {
	if !slices.ContainsFunc(e.Models, func(m ompModel) bool { return m.RemoteCompaction != nil }) {
		return e
	}
	theirs := ompUsersRemoteCompaction(path)
	e.Models = slices.Clone(e.Models)
	for i := range e.Models {
		m := &e.Models[i]
		if m.RemoteCompaction == nil {
			continue
		}
		api := m.API
		if api == "" {
			api = e.API
		}
		if api != "openai-responses" {
			m.RemoteCompaction = nil
			continue
		}
		rc := *m.RemoteCompaction
		if _, ok := theirs["enabled"]; ok {
			rc.Enabled = nil
		}
		if _, ok := theirs["v2StreamingEnabled"]; ok {
			rc.V2StreamingEnabled = nil
		}
		if rc.Enabled == nil && rc.V2StreamingEnabled == nil {
			m.RemoteCompaction = nil
		} else {
			m.RemoteCompaction = &rc
		}
	}
	return e
}

// ompUsersRemoteCompaction is the remoteCompaction in magpie's provider
// block of the models.yml at path: the user's, as magpie writes none
// there. A file that can't be read or parsed is taken as holding every
// key, so magpie writes none over what it couldn't see.
func ompUsersRemoteCompaction(path string) map[string]any {
	every := map[string]any{"enabled": nil, "v2StreamingEnabled": nil}
	raw, err := edit.Read(path)
	if err != nil {
		return every
	}
	if raw == nil {
		return nil
	}
	var doc struct {
		Providers map[string]struct {
			RemoteCompaction any `yaml:"remoteCompaction"`
		} `yaml:"providers"`
	}
	if yaml.Unmarshal(raw, &doc) != nil {
		return every
	}
	switch rc := doc.Providers[magpieID].RemoteCompaction.(type) {
	case nil:
		return nil
	case map[string]any:
		return rc
	}
	// not a mapping: omp turns the file away; it is the user's to mend
	return every
}
