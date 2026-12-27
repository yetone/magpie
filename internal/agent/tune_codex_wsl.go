package agent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// TuneCodex is a Codex in a WSL distro, its config.toml as tune reads and
// changes it: the distro's own, never this computer's (#8174).
type TuneCodex struct {
	ID      string // codex@wsl:<distro>
	path    string // the distro's config.toml as Windows opens it
	syncKey string // where Codex sync kept what it wrote in that file
	at      place  // its distro's home and Codex version
}

// TuneWSLCodexes are the Codex installs of the WSL distros running now,
// found as the gateway's stand-ins find them. A stopped distro is never
// opened, as that would start it.
func TuneWSLCodexes() []TuneCodex {
	var out []TuneCodex
	for _, d := range wslReady("codex") {
		n := d.Name
		d.Running, d.up = true, func() bool { return wslUp(n) }
		a := wslAgent(wslKindOf("codex").served(), d)
		if a.Path == "" {
			continue
		}
		at := d.place(a.ID)
		out = append(out, TuneCodex{ID: a.ID, path: a.Path, syncKey: at.key("codex.async"), at: at})
	}
	return out
}

func (c TuneCodex) compactPlace() tunePlace {
	return tunePlace{
		path:   c.path,
		key:    codexCompactKey,
		toml:   true,
		number: true,
		id:     c.ID,
	}
}

func (c TuneCodex) tuneStashKey(knob string) string {
	return tuneKey(c.ID, knob, "")
}

func (c TuneCodex) fileStashKey() string {
	return "tune." + c.ID + ".compact_file"
}

// TuneRead is how this WSL Codex has a setting now. Its own config.toml
// comes first. Otherwise Long conversations, which magpie owns and Sync
// writes into every Codex, is the value.
func (c TuneCodex) TuneRead(knob, model string) (TuneSetting, error) {
	switch knob {
	case TuneAsync:
		return asyncReadAt(c.path, c.syncKey, c.tuneStashKey(TuneAsync)), nil
	case TuneCompact:
		p := c.compactPlace()
		if v, ok := p.get(); ok {
			_, take := codexOwnLimitAt(p)
			return TuneSetting{
				Value:  strings.Trim(v, `"'`),
				Source: "settings",
				Locked: codexCompactKey,
				Take:   take,
			}, nil
		}
		st := settings.Load()
		return TuneSetting{
			Value:  longValue(st.ForAgent("codex")),
			Source: TuneLong,
			Ours:   longOurs(st, "codex"),
		}, nil
	default:
		return TuneSetting{}, fmt.Errorf("codex has no setting %q tune can put in", knob)
	}
}

// TuneApply changes this WSL Codex's setting. A value in its own
// config.toml stays the user's. Long conversations and background
// compaction are magpie settings shared by its Codex installs, so changing
// either on this card changes magpie's setting, with Undo kept for this
// card.
func (c TuneCodex) TuneApply(knob, model, value string) error {
	cur, _ := c.TuneRead(knob, model)
	if cur.Locked != "" {
		return fmt.Errorf("%s=%s is set and comes before the setting: take it out first", cur.Locked, cur.Value)
	}
	if knob == TuneAsync {
		return asyncApplyAt(c.path, c.syncKey, c.tuneStashKey(TuneAsync), value)
	}
	if knob != TuneCompact {
		return fmt.Errorf("codex has no setting %q tune can put in", knob)
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return fmt.Errorf("%q is no token count", value)
	}
	return longApply("codex", n)
}

// TuneUndo puts back what magpie had before this WSL Codex's card changed
// its setting.
func (c TuneCodex) TuneUndo(knob, model string) error {
	if knob == TuneAsync {
		return asyncUndoAt(c.path, c.syncKey, c.tuneStashKey(TuneAsync))
	}
	if knob != TuneCompact {
		return fmt.Errorf("codex has no setting %q tune can undo", knob)
	}
	cur, _ := c.TuneRead(knob, model)
	if cur.Source == TuneLong {
		return c.longUndo()
	}
	return tuneUndoAt(c.compactPlace(), "codex", knob, model)
}

// TuneTakeOver takes what this distro's config.toml owns into magpie's
// Long conversations and Background compaction. The original values are
// stashed under this distro's id, apart from the other installs.
func (c TuneCodex) TuneTakeOver() error {
	p := c.compactPlace()
	raw, _ := p.get()
	n, limit := codexOwnLimitAt(p)
	_, _, async := asyncTakeableAt(c.path, c.syncKey)
	if !limit && !async {
		return fmt.Errorf("Codex in WSL sets nothing magpie can take over")
	}
	if limit {
		if err := longApply("codex", codexLongTakes(n)); err != nil {
			return err
		}
		stash(map[string]string{c.fileStashKey(): raw})
		if err := edit.DelTOMLTop(p.path, p.key); err != nil {
			return err
		}
	}
	if async {
		return asyncTakeOverAt(c.path, c.syncKey, c.tuneStashKey(TuneAsync))
	}
	return nil
}

func (c TuneCodex) longUndo() error {
	key := c.fileStashKey()
	raw := stashShared()[key]
	return codexLongUndoAt(c.compactPlace(), key, raw)
}

// TuneKept is what this WSL Codex's own file still holds from a change
// made for this card.
func (c TuneCodex) TuneKept() []TuneKnob {
	return tuneKeptOf(c.ID, c.TuneRead)
}

// TuneAsyncHeld is this distro's Codex when its version keeps magpie's
// background compaction table out of config.toml.
func (c TuneCodex) TuneAsyncHeld() []CodexReader {
	return codexAsyncBlocked(codexReaders(c.at))
}

func codexOwnLimitAt(p tunePlace) (int, bool) {
	v, ok := p.get()
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(compactValue(strings.Trim(v, `"'`)))
	return n, err == nil && n > 0
}

func codexLongUndoAt(p tunePlace, key, raw string) error {
	ours := longOurs(settings.Load(), "codex")
	if err := longUndo("codex"); err != nil {
		return err
	}
	if raw == "" {
		return nil
	}
	defer forget(key)
	if _, has := p.get(); !ours || has {
		return nil
	}
	return edit.SetTOMLTop(p.path, edit.KV{Path: p.key, Value: tomlRaw(compactValue(strings.Trim(raw, `"'`)))})
}

func codexAsyncOwnAt(path, syncKey string) string {
	feature, _, err := codexAsyncNow(path)
	if err != nil || feature == nil {
		return ""
	}
	var st codexAsyncStash
	if raw := stashShared()[syncKey]; raw != "" {
		json.Unmarshal([]byte(raw), &st)
	}
	bare := "features.async_compaction"
	switch f := feature.(type) {
	case bool:
		if f && st.Bool {
			return ""
		}
		return bare
	case map[string]any:
		if t, err := edit.GetTOMLTable(path, codexAsyncTable); err != nil || t == nil {
			return bare
		}
		if e, has := f["enabled"]; has {
			if on, _ := e.(bool); !on {
				return codexAsyncTable + ".enabled"
			}
		}
		if p, has := f[codexAsyncPercent]; has {
			if n, _ := p.(int64); st.Percent == 0 || int64(st.Percent) != n {
				return codexAsyncTable + "." + codexAsyncPercent
			}
		}
		return ""
	}
	return bare
}

func asyncReadAt(path, syncKey, stashKey string) TuneSetting {
	out := TuneSetting{Source: TuneAsyncSource}
	if own := codexAsyncOwnAt(path, syncKey); own != "" {
		out.Locked = own
		_, _, out.Take = asyncTakeableAt(path, syncKey)
		return out
	}
	s := settings.Load()
	if s.CodexAsyncCompact {
		p := s.CodexAsyncCompactPercent
		if p == 0 {
			p = codexcat.AsyncPercent
		}
		out.Value = strconv.Itoa(p)
	}
	out.Ours = asyncOursAt(s, stashKey)
	return out
}

func asyncApplyAt(path, syncKey, stashKey, value string) error {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 100 {
		return fmt.Errorf("Codex compacts in the background past 1 to 100%% of a model's window, not %q", value)
	}
	if own := codexAsyncOwnAt(path, syncKey); own != "" {
		return fmt.Errorf("Codex's config.toml sets %s, which comes before magpie's: take it out first", own)
	}
	s := settings.Load()
	st, ok := asyncStashedAt(stashKey)
	if !ok {
		st = tuneAsyncStash{On: s.CodexAsyncCompact, Percent: s.CodexAsyncCompactPercent}
	}
	st.Set = n
	b, _ := json.Marshal(st)
	stash(map[string]string{stashKey: string(b)})
	return provider.SetCodexAsyncCompact(true, n)
}

func asyncUndoAt(path, syncKey, stashKey string) error {
	st, ok := asyncStashedAt(stashKey)
	if !ok {
		return fmt.Errorf("magpie didn't set Codex's background compaction")
	}
	defer forget(stashKey)
	if !asyncOursAt(settings.Load(), stashKey) {
		return nil
	}
	if err := provider.SetCodexAsyncCompact(st.On, st.Percent); err != nil {
		return err
	}
	if st.Own > 0 {
		return asyncGiveBackAt(path, syncKey, st)
	}
	return nil
}

func asyncTakeableAt(path, syncKey string) (n int, enabled, ok bool) {
	if codexAsyncOwnAt(path, syncKey) != codexAsyncTable+"."+codexAsyncPercent {
		return 0, false, false
	}
	feature, _, err := codexAsyncNow(path)
	t, _ := feature.(map[string]any)
	p, isInt := t[codexAsyncPercent].(int64)
	if err != nil || !isInt || p < 1 || p > 100 {
		return 0, false, false
	}
	var cs codexAsyncStash
	if raw := stashShared()[syncKey]; raw != "" {
		json.Unmarshal([]byte(raw), &cs)
	}
	e, _ := t["enabled"].(bool)
	return int(p), e && !cs.Enabled, true
}

func asyncTakeOverAt(path, syncKey, stashKey string) error {
	n, enabled, ok := asyncTakeableAt(path, syncKey)
	if !ok {
		return fmt.Errorf("Codex's config.toml sets no background compaction threshold magpie can take over")
	}
	s := settings.Load()
	st, had := asyncStashedAt(stashKey)
	if !had {
		st = tuneAsyncStash{On: s.CodexAsyncCompact, Percent: s.CodexAsyncCompactPercent}
	}
	st.Set, st.Own, st.OwnEnabled = n, n, enabled
	b, _ := json.Marshal(st)
	stash(map[string]string{stashKey: string(b)})
	var cs codexAsyncStash
	if raw := stashShared()[syncKey]; raw != "" {
		json.Unmarshal([]byte(raw), &cs)
	}
	cs.Percent = n
	if enabled {
		cs.Enabled = true
	}
	b, _ = json.Marshal(cs)
	stash(map[string]string{syncKey: string(b)})
	return provider.SetCodexAsyncCompact(true, n)
}

func asyncGiveBackAt(path, syncKey string, st tuneAsyncStash) error {
	var cs codexAsyncStash
	if raw := stashShared()[syncKey]; raw != "" {
		json.Unmarshal([]byte(raw), &cs)
	}
	feature, _, err := codexAsyncNow(path)
	if err != nil {
		return err
	}
	if feature != nil {
		if _, isTable := feature.(map[string]any); !isTable {
			return nil
		}
	}
	t, _ := feature.(map[string]any)
	if cur, has := t[codexAsyncPercent]; has && (cs.Percent == 0 || cur != int64(cs.Percent)) {
		return nil
	}
	if err := edit.SetTOMLKey(path, codexAsyncTable, codexAsyncPercent, st.Own); err != nil {
		return err
	}
	cs.Percent = 0
	if st.OwnEnabled {
		if t["enabled"] == nil {
			if err := edit.SetTOMLKey(path, codexAsyncTable, "enabled", true); err != nil {
				return err
			}
		}
		cs.Enabled = false
	}
	if cs == (codexAsyncStash{}) {
		forget(syncKey)
		return nil
	}
	b, _ := json.Marshal(cs)
	stash(map[string]string{syncKey: string(b)})
	return nil
}
