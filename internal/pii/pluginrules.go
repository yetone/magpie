package pii

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/redact"
)

const (
	rulesStamp           = "rules"
	ruleWatchEvery       = time.Second
	ruleFilesMax         = 50000
	ruleDepthMax         = 128
	ruleBytesMax         = 512 << 20
	rulePackRefreshTries = 3
)

var (
	// ruleLabel is a valid placeholder kind: what goes in {{...}}.
	ruleLabel = lazyre.New(`^[A-Z][A-Z0-9_]{0,23}$`)
	// rulePackageName is what can be in a pack's id without colliding
	// with another pack's category ids.
	rulePackageName = lazyre.New(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)
)

// RuleCategory is one switch a plugin's rule pack adds under
// Settings › Privacy & Security, with the id its setting is saved under.
type RuleCategory struct {
	ID      string
	Name    plugin.Localized
	Summary plugin.Localized
	// Label is the span label the launcher writes, and the placeholder
	// kind it becomes.
	Label string
	On    bool
}

// RulePack is a plugin's own rules: a launcher whose spans go under its
// categories' switches, beside magpie's own, without being picked as the
// local model.
type RulePack struct {
	ID         string
	Name       plugin.Localized
	Summary    plugin.Localized
	Categories []RuleCategory
	// Off is a pack whose plugin is turned off, or which was retired after
	// its plugin was removed: its groups are hidden and none of its
	// categories is on.
	Off bool

	// err says why a declared pack whose plugin is on can't run. While it
	// is set, Covers is true whenever personal data is masked and Model
	// returns the error: fail-closed, never quietly dropped.
	err        error
	generation string
	spec       string
	model      *externalModel
}

// Model is the pack's launcher as the masking pipeline asks it.
func (p *RulePack) Model() Model {
	if p.err != nil {
		return brokenRuleModel{err: fmt.Errorf("privacy rules from %s are invalid: %w", p.ID, p.err)}
	}
	if p.Off || p.model == nil {
		return brokenRuleModel{err: fmt.Errorf("privacy rules from %s are unavailable", p.ID)}
	}
	return p.model
}

// Err says why the pack can't run, nil while it can (or is only off).
func (p *RulePack) Err() error { return p.err }

// Generation is which build of the pack this is.
func (p *RulePack) Generation() string {
	if p.generation != "" {
		return p.generation
	}
	if p.model != nil {
		return p.model.Generation()
	}
	return ""
}

// Covers says any of the pack's categories is on. A broken pack covers
// every request that masks personal data, so it fails closed whichever
// switches are known.
func (p *RulePack) Covers(kinds map[string]bool) bool {
	if p.Off {
		return false
	}
	if p.err != nil {
		return true
	}
	for _, c := range p.Categories {
		if on, ok := kinds[c.ID]; ok {
			if on {
				return true
			}
		} else if c.On {
			return true
		}
	}
	return false
}

type brokenRuleModel struct{ err error }

func (m brokenRuleModel) ID() string           { return "" }
func (m brokenRuleModel) Supported() bool      { return false }
func (m brokenRuleModel) Installed() bool      { return false }
func (m brokenRuleModel) ManagesWeights() bool { return false }
func (m brokenRuleModel) Generation() string   { return "" }
func (m brokenRuleModel) Size() int64          { return 0 }
func (m brokenRuleModel) MinScore() float64    { return Floor }
func (m brokenRuleModel) Cancel()              {}
func (m brokenRuleModel) Warm()                {}
func (m brokenRuleModel) Stop()                {}
func (m brokenRuleModel) Remove() error        { return nil }
func (m brokenRuleModel) Download(func()) error {
	return m.err
}
func (m brokenRuleModel) Now() Status {
	if m.err == nil {
		return Status{}
	}
	return Status{Failed: m.err.Error()}
}
func (m brokenRuleModel) Find(context.Context, []string) ([][]redact.Found, error) {
	return nil, m.err
}

var rulePacks struct {
	sync.Mutex
	reload     sync.Mutex
	ver        uint64
	stamp      string
	list       []*RulePack
	loadFailed bool
	loadErr    string
}

// ruleWatch caches the rule folders' metadata, separately from the host's
// path stamp: rule data can live in hidden folders, dependencies, or
// symlinked folders the host does not load as modules.
var ruleWatch struct {
	sync.Mutex
	at    time.Time
	key   string
	stamp string
}

// ruleDirWatch is one rule folder's content stamp, or why it can't be read.
type ruleDirWatch struct {
	sum string
	err error
}

// ruleSnapshot is one installed plugin as a refresh saw it. The manifest is
// read fresh, beside a content stamp of a declared pack's folder, so the
// build and the stamp published with it describe the same bytes.
type ruleSnapshot struct {
	entry    plugin.Entry
	dir      string
	info     plugin.PrivacyInfo
	err      error
	isDir    bool
	watch    ruleDirWatch
	hasWatch bool
}

// afterRulePackBuild runs between building packs and checking that their
// inputs stayed the same, so a test can reproduce a mid-build edit.
var (
	afterRulePackBuild = func() {}
	ruleNow            = time.Now
)

func init() {
	// A pack turned off, updated, removed or made invalid stops before
	// SetOff/Remove/Update returns, not at the next request.
	plugin.OnChangeNow(func() { RulePacks() })
}

// RulePacks are the rule packs the installed plugins declare, read again
// when the plugin store or a path plugin's files change. One whose plugin
// is off, or which was removed, stays listed (Off) so its kinds are still
// known, but it starts nothing and covers none of its categories. A pack
// that declares invalid rules while its plugin is on stays listed with an
// error and fails closed.
func RulePacks() []*RulePack {
	rulePacks.Lock()
	list, stamp, failed, ver := rulePacks.list, rulePacks.stamp, rulePacks.loadFailed, rulePacks.ver
	rulePacks.Unlock()
	seen := plugin.SeenStamp()
	if !failed {
		watch := rulePackWatchStamp(list, false)
		rulePacks.Lock()
		if rulePacks.ver == ver && !rulePacks.loadFailed && rulePacks.stamp == stamp && stamp == seen+"|rules|"+watch {
			list = rulePacks.list
			rulePacks.Unlock()
			return list
		}
		rulePacks.Unlock()
	}
	return refreshRulePacks()
}

// refreshRulePacks rebuilds the list one caller at a time. Scanning plugin
// folders and building packs happens outside rulePacks, so requests reading
// the current list are not held up by a reload.
func refreshRulePacks() []*RulePack {
	rulePacks.reload.Lock()
	defer rulePacks.reload.Unlock()

	rulePacks.Lock()
	previous, stamp, failed, ver := rulePacks.list, rulePacks.stamp, rulePacks.loadFailed, rulePacks.ver
	rulePacks.Unlock()
	seen := plugin.SeenStampNow()
	if !failed {
		watch := rulePackWatchStamp(previous, false)
		rulePacks.Lock()
		if rulePacks.ver == ver && !rulePacks.loadFailed && rulePacks.stamp == stamp && stamp == seen+"|rules|"+watch {
			list := rulePacks.list
			rulePacks.Unlock()
			return list
		}
		rulePacks.Unlock()
	}

	prevBySpec := make(map[string]*RulePack, len(previous))
	prevByID := make(map[string]*RulePack, len(previous))
	for _, p := range previous {
		if p.spec != "" {
			if _, ok := prevBySpec[p.spec]; !ok {
				prevBySpec[p.spec] = p
			}
		}
		if p.ID != "" {
			if _, ok := prevByID[p.ID]; !ok {
				prevByID[p.ID] = p
			}
		}
	}
	var unstable error
	for range rulePackRefreshTries {
		// One clock reading for before and after so an unchanged file
		// crossing ruleStampSettle mid-build keeps the same revision
		// form ("h:..." vs "c:...") and never trips a false errRuleChanged
		// (#10941). A file actually modified mid-build gets ctime >= now
		// (never settled relative to now) and a new content hash/mtime.
		now := ruleNow()
		l, err := plugin.LoadChecked()
		if err != nil {
			return failRulePacks(ver, err)
		}
		before := captureRuleSnapshot(l, prevBySpec, now)
		var current []*RulePack
		changed := false
		for _, snap := range before {
			if errors.Is(snap.watch.err, errRuleChanged) {
				changed = true
				break
			}
			p, err := rulesFromSnapshot(snap, prevBySpec, prevByID)
			if err != nil {
				if !errors.Is(err, errRuleChanged) {
					unstable = err
				} else {
					changed = true
				}
				break
			}
			if p != nil {
				current = append(current, p)
			}
		}
		if changed {
			unstable = errRuleChanged
			continue
		}
		current = resolveRuleConflicts(current)
		currentIDs := make(map[string]bool, len(current))
		for _, p := range current {
			currentIDs[p.ID] = true
		}
		final := make([]*RulePack, 0, len(current)+len(previous))
		final = append(final, current...)
		// Keep labels of a pack whose plugin is gone Off, so a known value of
		// one isn't taken for an arbitrary secret's later in this process.
		retired := make(map[string]bool)
		for _, p := range previous {
			if p.ID == "" || currentIDs[p.ID] || retired[p.ID] {
				continue
			}
			retired[p.ID] = true
			final = append(final, retiredRulePack(p))
		}
		slices.SortFunc(final, func(a, b *RulePack) int {
			if c := strings.Compare(a.ID, b.ID); c != 0 {
				return c
			}
			if a.Off == b.Off {
				return 0
			}
			if a.Off {
				return 1
			}
			return -1
		})
		afterRulePackBuild()
		afterSeen := plugin.SeenStampNow()
		lAfter, err := plugin.LoadChecked()
		if err != nil {
			unstable = err
			continue
		}
		after := captureRuleSnapshot(lAfter, prevBySpec, now)
		// seen isn't compared: it changes with every plugin, so one that has
		// no rules, turned on or edited meanwhile, left no request masked
		// and none sent (#12054). What changes after afterSeen gives the
		// next request another stamp.
		if !sameRuleSnapshots(ruledSnapshots(before), ruledSnapshots(after)) {
			unstable = errRuleChanged
			continue
		}
		reused := map[*externalModel]bool{}
		for _, p := range final {
			if p.model != nil && !p.Off && p.err == nil {
				reused[p.model] = true
			}
		}
		var stop []*externalModel
		seenStop := map[*externalModel]bool{}
		for _, p := range previous {
			if p.model != nil && !reused[p.model] && !seenStop[p.model] {
				seenStop[p.model] = true
				stop = append(stop, p.model)
			}
		}
		nextStamp := afterSeen + "|rules|" + rulePackWatchStampFrom(final, before, now)
		rulePacks.Lock()
		if rulePacks.ver != ver {
			list := rulePacks.list
			rulePacks.Unlock()
			return list
		}
		for _, model := range stop {
			model.retired.Store(true)
		}
		rulePacks.stamp = nextStamp
		rulePacks.list = final
		rulePacks.loadFailed, rulePacks.loadErr = false, ""
		rulePacks.ver++
		rulePacks.Unlock()
		for _, m := range stop {
			m.Stop()
		}
		return final
	}
	if unstable == nil {
		unstable = errRuleChanged
	}
	return failRulePacks(ver, unstable)
}

// failRulePacks records that the installed rules couldn't be read steadily,
// stops every launcher already running, and returns a pack that fails closed.
func failRulePacks(ver uint64, err error) []*RulePack {
	var stop []*externalModel
	seenStop := map[*externalModel]bool{}
	rulePacks.Lock()
	if rulePacks.ver != ver {
		list := rulePacks.list
		rulePacks.Unlock()
		return list
	}
	rulePacks.loadFailed = true
	if rulePacks.loadErr != err.Error() {
		log.Printf("privacy rules: %v", err)
		rulePacks.loadErr = err.Error()
	}
	for _, p := range rulePacks.list {
		if p.model != nil && !seenStop[p.model] {
			p.model.retired.Store(true)
			seenStop[p.model] = true
			stop = append(stop, p.model)
		}
	}
	rulePacks.ver++
	list := unreadableRulePacks(err)
	rulePacks.Unlock()
	for _, m := range stop {
		m.Stop()
	}
	return list
}

func unreadableRulePacks(err error) []*RulePack {
	const id = "unreadable-plugins.json"
	why := fmt.Errorf("can't read the installed plugin list: %w", err)
	return []*RulePack{{
		ID: id,
		Name: plugin.Localized{Text: map[string]string{
			"en": "Privacy rules",
			"zh": "隐私规则",
		}},
		Summary: plugin.Localized{Text: map[string]string{
			"en": "The installed plugin list can't be read.",
			"zh": "无法读取已安装插件列表。",
		}},
		err: why, generation: brokenGeneration(id, why),
	}}
}

func retiredRulePack(old *RulePack) *RulePack {
	return &RulePack{
		ID: old.ID, Name: old.Name, Summary: old.Summary,
		Categories: slices.Clone(old.Categories),
		Off:        true, generation: old.Generation(), spec: old.spec,
	}
}

func resolveRuleConflicts(packs []*RulePack) []*RulePack {
	if len(packs) < 2 {
		return packs
	}
	byID := make(map[string][]*RulePack, len(packs))
	var order []string
	for _, p := range packs {
		if _, ok := byID[p.ID]; !ok {
			order = append(order, p.ID)
		}
		byID[p.ID] = append(byID[p.ID], p)
	}
	out := make([]*RulePack, 0, len(order))
	for _, id := range order {
		group := byID[id]
		if len(group) == 1 {
			out = append(out, group[0])
			continue
		}
		var active, off []*RulePack
		for _, p := range group {
			if p.Off {
				off = append(off, p)
			} else {
				active = append(active, p)
			}
		}
		switch len(active) {
		case 0:
			out = append(out, mergedOffRulePack(id, group))
			continue
		case 1:
			out = append(out, active[0])
			// A switched-off copy still names its labels, so a known value of
			// one isn't taken for a secret's while its plugin is off.
			if len(off) > 0 {
				out = append(out, mergedOffRulePack(id, off))
			}
		default:
			err := fmt.Errorf("more than one plugin declares rule pack %q", id)
			log.Printf("privacy rules: %v", err)
			out = append(out, &RulePack{
				ID: id, Name: group[0].Name, Summary: group[0].Summary,
				Categories: mergeRuleCategories(group), spec: group[0].spec,
				err: err, generation: brokenGeneration(id, err),
			})
		}
	}
	byCat := make(map[string][]*RulePack)
	var catOrder []string
	for _, p := range out {
		if p.Off {
			continue
		}
		seen := map[string]bool{}
		for _, c := range p.Categories {
			if seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			if _, ok := byCat[c.ID]; !ok {
				catOrder = append(catOrder, c.ID)
			}
			byCat[c.ID] = append(byCat[c.ID], p)
		}
	}
	conflicts := map[*RulePack]error{}
	for _, id := range catOrder {
		group := byCat[id]
		if len(group) < 2 {
			continue
		}
		for _, p := range group {
			if conflicts[p] != nil {
				continue
			}
			conflicts[p] = fmt.Errorf("rule category %q is declared by more than one plugin", id)
		}
	}
	if len(conflicts) == 0 {
		return out
	}
	for i, p := range out {
		err := conflicts[p]
		if err == nil {
			continue
		}
		log.Printf("privacy rules: %v", err)
		out[i] = &RulePack{
			ID: p.ID, Name: p.Name, Summary: p.Summary,
			Categories: slices.Clone(p.Categories), spec: p.spec,
			err: err, generation: brokenGeneration(p.ID, err),
		}
	}
	return out
}

func mergedOffRulePack(id string, group []*RulePack) *RulePack {
	cats := mergeRuleCategories(group)
	name, summary := group[0].Name, group[0].Summary
	return &RulePack{
		ID: id, Name: name, Summary: summary, Categories: cats,
		Off: true, spec: group[0].spec,
		generation: "off:" + ruleSignature(id, name, summary, cats, nil, ""),
	}
}

func mergeRuleCategories(group []*RulePack) []RuleCategory {
	seenID, seenLabel := map[string]bool{}, map[string]bool{}
	var out []RuleCategory
	for _, p := range group {
		for _, c := range p.Categories {
			if seenID[c.ID] || seenLabel[c.Label] {
				continue
			}
			seenID[c.ID], seenLabel[c.Label] = true, true
			out = append(out, c)
		}
	}
	return out
}

// captureRuleSnapshot reads every plugin's manifest fresh, before any pack is
// built. A declared pack also gets its folder's content stamp here, so the
// same snapshot can later be compared with one taken after the build.
func captureRuleSnapshot(l plugin.List, prevBySpec map[string]*RulePack, now time.Time) []ruleSnapshot {
	out := make([]ruleSnapshot, len(l.Plugins))
	for i, entry := range l.Plugins {
		dir := plugin.Target(entry.Spec)
		snap := ruleSnapshot{entry: entry, dir: dir}
		st, err := plugin.OnPathFresh(dir, func() (fs.FileInfo, error) { return os.Stat(dir) })
		switch {
		case err != nil:
			snap.err = err
		case !st.IsDir():
			// A single-file plugin has no package.json and cannot declare rules.
		default:
			snap.isDir = true
			snap.info, snap.err = plugin.ReadPrivacyInfoFresh(dir)
		}
		// Keep watching a previously known pack even when its path is gone
		// or no longer a folder, so the broken pack and the watch stamp use
		// the same failure and do not force a reload on every request.
		if prevBySpec[entry.Spec] != nil || snap.isDir && (snap.info.Rules != nil || snap.info.DeclaredRules) {
			snap.hasWatch = true
			snap.watch.sum, snap.watch.err = plugin.OnPathFresh(dir, func() (string, error) {
				return ruleDirStampAt(dir, now)
			})
		}
		out[i] = snap
	}
	return out
}

// ruledSnapshots are the plugins of snaps a pack is built from: one that
// declares privacy rules, or had some at the last look. Any other plugin
// builds none, whatever is read of it.
func ruledSnapshots(snaps []ruleSnapshot) []ruleSnapshot {
	var out []ruleSnapshot
	for _, snap := range snaps {
		if snap.hasWatch {
			out = append(out, snap)
		}
	}
	return out
}

func sameRuleSnapshots(a, b []ruleSnapshot) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.dir != y.dir || x.isDir != y.isDir || x.hasWatch != y.hasWatch ||
			x.watch.sum != y.watch.sum || !sameRuleErr(x.err, y.err) ||
			!sameRuleErr(x.watch.err, y.watch.err) ||
			!reflect.DeepEqual(x.entry, y.entry) || !reflect.DeepEqual(x.info, y.info) {
			return false
		}
	}
	return true
}

func sameRuleErr(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Error() == b.Error()
}

func rulesFromSnapshot(snap ruleSnapshot, prevBySpec, prevByID map[string]*RulePack) (*RulePack, error) {
	entry := snap.entry
	prev := prevBySpec[entry.Spec]
	if !snap.isDir {
		return unreadableRulePack(snap, prev, snap.err), nil
	}
	if snap.err != nil {
		return unreadableRulePack(snap, prev, snap.err), nil
	}
	info := snap.info
	if info.Rules == nil {
		return nil, nil
	}
	pkg := rulePackage(entry, info.Package)
	id := "plugin:" + pkg
	prev = prevByID[id]
	if entry.Off {
		return offRulePack(entry, info, pkg, id, prev), nil
	}
	if snap.watch.err != nil {
		return unreadableRulePack(snap, prev, snap.watch.err), nil
	}
	pack, err := buildRulePack(entry, info, pkg, id, prev)
	if err != nil {
		if errors.Is(err, errRuleChanged) {
			return nil, errRuleChanged
		}
		log.Printf("privacy rules from %s: %v", entry.Spec, err)
		var cats []RuleCategory
		if prev != nil && prev.ID == id {
			cats = slices.Clone(prev.Categories)
		}
		return &RulePack{
			ID: id, Name: rulePackName(info.Rules, pkg), Summary: info.Rules.Summary,
			Categories: cats, spec: entry.Spec, err: err,
			generation: brokenGeneration(id, err),
		}, nil
	}
	return pack, nil
}

// unreadableRulePack keeps a declared pack that was known before, or whose
// manifest declared rules before failing to parse, failing closed. An
// ordinary plugin that cannot be read is skipped rather than breaking
// personal-data masking for every request.
func unreadableRulePack(snap ruleSnapshot, prev *RulePack, readErr error) *RulePack {
	entry := snap.entry
	if entry.Off {
		if prev != nil {
			return retiredRulePack(prev)
		}
		return nil
	}
	if prev == nil && !snap.info.DeclaredRules {
		return nil
	}
	var why error
	switch {
	case !snap.isDir && readErr == nil:
		why = errors.New("its plugin path is not a directory")
	case !snap.isDir:
		why = fmt.Errorf("its plugin folder can't be read: %w", readErr)
	case snap.err == nil && snap.watch.err != nil:
		why = fmt.Errorf("its rule files can't be read: %w", readErr)
	case readErr != nil:
		why = fmt.Errorf("can't read its package.json: %w", readErr)
	default:
		why = errors.New("its privacy rules can't be read")
	}
	log.Printf("privacy rules from %s: %v", entry.Spec, why)
	if prev != nil {
		return &RulePack{
			ID: prev.ID, Name: prev.Name, Summary: prev.Summary,
			Categories: slices.Clone(prev.Categories), spec: entry.Spec,
			err: why, generation: brokenGeneration(prev.ID, why),
		}
	}
	pkg := rulePackage(entry, snap.info.Package)
	id := "plugin:" + pkg
	return &RulePack{
		ID: id, Name: plugin.Localized{Text: map[string]string{"en": pkg}},
		spec: entry.Spec, err: why, generation: brokenGeneration(id, why),
	}
}

func rulePackage(entry plugin.Entry, manifestName string) string {
	name := strings.TrimSpace(manifestName)
	if rulePackageName.MatchString(name) {
		return name
	}
	if !plugin.IsPath(entry.Spec) {
		if name := plugin.Name(entry.Spec); rulePackageName.MatchString(name) {
			return name
		}
	}
	sum := sha256.Sum256([]byte(plugin.Target(entry.Spec)))
	return fmt.Sprintf("path-%x", sum[:8])
}

func rulePackName(rules *plugin.PrivacyRulePack, pkg string) plugin.Localized {
	name := rules.Name
	if name.Pick("en") == "" {
		name = plugin.Localized{Text: map[string]string{"en": pkg}}
	}
	return name
}

func offRulePack(entry plugin.Entry, info plugin.PrivacyInfo, pkg, id string, prev *RulePack) *RulePack {
	cats, err := ruleCategories(info.Rules, pkg)
	if err != nil {
		log.Printf("privacy rules from %s (off): %v", entry.Spec, err)
		cats = nil
		if prev != nil && prev.ID == id {
			cats = slices.Clone(prev.Categories)
		}
	}
	name := rulePackName(info.Rules, pkg)
	return &RulePack{
		ID: id, Name: name, Summary: info.Rules.Summary, Categories: cats,
		Off: true, spec: entry.Spec,
		generation: "off:" + ruleSignature(id, name, info.Rules.Summary, cats, nil, ""),
	}
}

func buildRulePack(entry plugin.Entry, info plugin.PrivacyInfo, pkg, id string, prev *RulePack) (*RulePack, error) {
	rules := info.Rules
	dir := plugin.Target(entry.Spec)
	command := strings.TrimSpace(rules.Command)
	if command == "" {
		return nil, errors.New("it has no launcher command")
	}
	rel := filepath.ToSlash(command)
	launcher, ok := plugin.RealFileIn(dir, rel)
	if !ok {
		return nil, fmt.Errorf("launcher %q must be a file inside the plugin", command)
	}
	digest, err := launcherDigest(dir)
	if err != nil {
		return nil, fmt.Errorf("can't read launcher %q: %w", command, err)
	}
	cats, err := ruleCategories(rules, pkg)
	if err != nil {
		return nil, err
	}
	name := rulePackName(rules, pkg)
	summary := rules.Summary
	baseRevision := info.Version
	if plugin.IsGit(entry.Spec) {
		baseRevision += "@" + plugin.GitCommit(entry.Spec)
	}
	args := slices.Clone(rules.Args)
	signature := ruleSignature(id, name, summary, cats, args, digest)
	packageRevision := "rules:" + signature
	if baseRevision != "" {
		packageRevision = baseRevision + "@" + packageRevision
	}
	launch := externalLaunch{
		Command: launcher, InDir: rel, Args: args, Dir: dir, WeightsStamp: rulesStamp,
		PackageRevision: packageRevision, Weightless: true,
	}
	owner := sha256.Sum256([]byte(pkg))
	modelID := fmt.Sprintf("%s%x/rules", pluginModelPrefix, owner[:8])
	gen := launch.generation(modelID)
	p := &RulePack{
		ID: id, Name: name, Summary: summary, Categories: cats,
		spec: entry.Spec, generation: gen,
	}
	if prev != nil && prev.ID == id && !prev.Off && prev.err == nil && prev.model != nil &&
		!prev.model.retired.Load() && prev.Generation() == gen {
		p.model = prev.model
		return p, nil
	}
	labels := make(map[string]bool, len(cats))
	for _, c := range cats {
		labels[c.Label] = true
	}
	m := newExternalModel(modelID, gen, launch)
	m.setMetadata(name.Pick("en"), Floor)
	m.setLabels(labels)
	p.model = m
	return p, nil
}

func ruleCategories(rules *plugin.PrivacyRulePack, pkg string) ([]RuleCategory, error) {
	if len(rules.Categories) == 0 {
		return nil, errors.New("it declares no categories")
	}
	seenID, seenLabel := map[string]bool{}, map[string]bool{}
	cats := make([]RuleCategory, 0, len(rules.Categories))
	for i, c := range rules.Categories {
		id := strings.TrimSpace(c.ID)
		label := strings.TrimSpace(c.Label)
		if !privacyID.MatchString(id) {
			return nil, fmt.Errorf("category %d has an invalid id %q", i, c.ID)
		}
		if seenID[id] {
			return nil, fmt.Errorf("category id %q is repeated", id)
		}
		if !ruleLabel.MatchString(label) {
			return nil, fmt.Errorf("category %q's label %q is not a placeholder kind", id, c.Label)
		}
		if seenLabel[label] {
			return nil, fmt.Errorf("category %q's label %q is repeated", id, label)
		}
		seenID[id], seenLabel[label] = true, true
		name := c.Name
		if name.Pick("en") == "" {
			name = plugin.Localized{Text: map[string]string{"en": label}}
		}
		cats = append(cats, RuleCategory{
			ID: "plugin:" + pkg + ":" + id, Name: name, Summary: c.Summary,
			Label: label, On: c.On,
		})
	}
	return cats, nil
}

func launcherDigest(dir string) (string, error) {
	return plugin.OnPathFresh(dir, func() (string, error) {
		h := sha256.New()
		var total int64
		err := walkRuleTree(dir, func(path, real string, info fs.FileInfo, link, kind string) error {
			switch kind {
			case "D":
				_, err := fmt.Fprintf(h, "D\x00%s\x00", path)
				return err
			case "L":
				_, err := fmt.Fprintf(h, "L\x00%s\x00%s\x00", path, link)
				return err
			case "F":
				if info.Size() > ruleBytesMax-total {
					return fmt.Errorf("the plugin has more than %d bytes of files to fingerprint", ruleBytesMax)
				}
				if _, err := fmt.Fprintf(h, "F\x00%s\x00%d\x00", path, info.Size()); err != nil {
					return err
				}
				f, err := os.Open(real)
				if err != nil {
					return err
				}
				start, err := f.Stat()
				if err != nil {
					f.Close()
					return err
				}
				start = ruleHandleInfo(f, start)
				if !sameRuleInfo(info, start) {
					f.Close()
					return errRuleChanged
				}
				n, copyErr := io.Copy(h, io.LimitReader(f, ruleBytesMax-total+1))
				end, statErr := f.Stat()
				if statErr == nil {
					end = ruleHandleInfo(f, end)
				}
				closeErr := f.Close()
				total += n
				if copyErr != nil {
					return copyErr
				}
				if statErr != nil {
					return statErr
				}
				if closeErr != nil {
					return closeErr
				}
				if total > ruleBytesMax {
					return fmt.Errorf("the plugin has more than %d bytes of files to fingerprint", ruleBytesMax)
				}
				if !sameRuleInfo(start, end) {
					return errRuleChanged
				}
				_, err = h.Write([]byte{0})
				return err
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	})
}

func rulePackWatchStamp(packs []*RulePack, fresh bool) string {
	specs := ruleWatchSpecs(packs)
	key := strings.Join(specs, "\x00")
	ruleWatch.Lock()
	defer ruleWatch.Unlock()
	if !fresh && key == ruleWatch.key && time.Since(ruleWatch.at) < ruleWatchEvery {
		return ruleWatch.stamp
	}
	h := sha256.New()
	for _, spec := range specs {
		dir := plugin.Target(spec)
		fmt.Fprintf(h, "S\x00%s\x00%s\x00", spec, dir)
		sum, err := plugin.OnPathFresh(dir, func() (string, error) { return ruleDirStamp(dir) })
		if err != nil {
			fmt.Fprintf(h, "E\x00%s\x00", err.Error())
			continue
		}
		h.Write([]byte(sum))
	}
	ruleWatch.key = key
	ruleWatch.stamp = hex.EncodeToString(h.Sum(nil))
	ruleWatch.at = time.Now()
	return ruleWatch.stamp
}

func ruleWatchSpecs(packs []*RulePack) []string {
	seen := map[string]bool{}
	var specs []string
	for _, p := range packs {
		if p.Off || p.spec == "" || seen[p.spec] {
			continue
		}
		seen[p.spec] = true
		specs = append(specs, p.spec)
	}
	slices.Sort(specs)
	return specs
}

// rulePackWatchStampFrom builds the same watch stamp rulePackWatchStamp
// computes, from the stable snapshot the refresh just verified, without
// walking the folders a third time.
func rulePackWatchStampFrom(packs []*RulePack, snaps []ruleSnapshot, now time.Time) string {
	bySpec := make(map[string]ruleSnapshot, len(snaps))
	for _, snap := range snaps {
		if snap.hasWatch {
			bySpec[snap.entry.Spec] = snap
		}
	}
	specs := ruleWatchSpecs(packs)
	h := sha256.New()
	for _, spec := range specs {
		dir := plugin.Target(spec)
		fmt.Fprintf(h, "S\x00%s\x00%s\x00", spec, dir)
		snap, ok := bySpec[spec]
		if !ok {
			sum, err := plugin.OnPathFresh(dir, func() (string, error) { return ruleDirStampAt(dir, now) })
			if err != nil {
				fmt.Fprintf(h, "E\x00%s\x00", err.Error())
				continue
			}
			h.Write([]byte(sum))
			continue
		}
		if snap.watch.err != nil {
			fmt.Fprintf(h, "E\x00%s\x00", snap.watch.err.Error())
			continue
		}
		h.Write([]byte(snap.watch.sum))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func ruleDirStamp(dir string) (string, error) {
	return ruleDirStampAt(dir, ruleNow())
}

func ruleDirStampAt(dir string, now time.Time) (string, error) {
	var total int64
	h := sha256.New()
	err := walkRuleTree(dir, func(path, real string, info fs.FileInfo, link, kind string) error {
		if _, err := fmt.Fprintf(h, "%s\x00%s\x00%d\x00%d\x00%o\x00%s\x00",
			kind, path, info.Size(), info.ModTime().UnixNano(), info.Mode(), link); err != nil {
			return err
		}
		if kind != "F" {
			return nil
		}
		remaining := ruleBytesMax - total
		if info.Size() > remaining {
			return fmt.Errorf("the plugin has more than %d bytes of files to fingerprint", ruleBytesMax)
		}
		rev, _, err := ruleFileRevision(real, info, now, remaining)
		if err != nil {
			return err
		}
		total += info.Size()
		_, err = io.WriteString(h, rev+"\x00")
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// walkRuleTree visits a plugin's files for its rule-pack digest and change
// stamp. Hidden folders and dependencies are part of the pack, because a
// launcher can read them; only .git is left out. Symlinks must stay inside
// the plugin, and symlinked folders are walked with loop detection.
func walkRuleTree(root string, visit func(path, real string, info fs.FileInfo, link, kind string) error) error {
	return walkRuleTreeLimited(root, ruleFilesMax, ruleDepthMax, visit)
}

func walkRuleTreeLimited(root string, maxEntries, maxDepth int, visit func(path, real string, info fs.FileInfo, link, kind string) error) error {
	realRoot, err := proc.RealPath(root)
	if err != nil {
		return err
	}
	entries := 0
	var walk func(logical, realDir string, depth int, stack map[string]bool) error
	walk = func(logical, realDir string, depth int, stack map[string]bool) error {
		list, err := readRuleDir(realDir, maxEntries, &entries)
		if err != nil {
			return err
		}
		for _, entry := range list {
			path := entry.Name()
			if logical != "" {
				path = filepath.Join(logical, path)
			}
			realPath := filepath.Join(realDir, entry.Name())
			info, err := ruleStat(realPath, false)
			if err != nil {
				return err
			}
			slug := filepath.ToSlash(path)
			if info.IsDir() {
				if stack[realPath] {
					return fmt.Errorf("directory %q loops inside the plugin", slug)
				}
				if depth >= maxDepth {
					return fmt.Errorf("the plugin's folders go deeper than %d levels", maxDepth)
				}
				if err := visit(slug+"/", realPath, info, "", "D"); err != nil {
					return err
				}
				stack[realPath] = true
				err := walk(path, realPath, depth+1, stack)
				delete(stack, realPath)
				if err != nil {
					return err
				}
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				link, err := os.Readlink(realPath)
				if err != nil {
					return err
				}
				if err := visit(slug, realPath, info, link, "L"); err != nil {
					return err
				}
				resolved, err := proc.RealPath(realPath)
				if err != nil {
					return err
				}
				if !insideRuleDir(realRoot, resolved) {
					return fmt.Errorf("symlink %q points outside the plugin", slug)
				}
				target, err := ruleStat(resolved, true)
				if err != nil {
					return err
				}
				if target.IsDir() {
					if stack[resolved] {
						return fmt.Errorf("symlink %q loops inside the plugin", slug)
					}
					if depth >= maxDepth {
						return fmt.Errorf("the plugin's folders go deeper than %d levels", maxDepth)
					}
					stack[resolved] = true
					err = walk(path, resolved, depth+1, stack)
					delete(stack, resolved)
					if err != nil {
						return err
					}
				} else if target.Mode().IsRegular() {
					if err := visit(slug+"@", resolved, target, "", "F"); err != nil {
						return err
					}
				}
				continue
			}
			kind := "F"
			if !info.Mode().IsRegular() {
				kind = "O"
			}
			if err := visit(slug, realPath, info, "", kind); err != nil {
				return err
			}
		}
		return nil
	}
	return walk("", realRoot, 0, map[string]bool{realRoot: true})
}

// readRuleDir reads at most maxEntries non-.git entries in bounded batches,
// rejecting a huge directory before buffering it whole. Names are sorted so
// the order does not depend on the file system's directory iteration.
func readRuleDir(dir string, maxEntries int, entries *int) ([]fs.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var list []fs.DirEntry
	for {
		batch, err := f.ReadDir(128)
		kept := batch[:0]
		for _, entry := range batch {
			if entry.Name() != ".git" {
				kept = append(kept, entry)
			}
		}
		if *entries+len(kept) > maxEntries {
			return nil, fmt.Errorf("the plugin has more than %d entries to fingerprint", maxEntries)
		}
		*entries += len(kept)
		list = append(list, kept...)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(list, func(a, b fs.DirEntry) int {
		return strings.Compare(a.Name(), b.Name())
	})
	return list, nil
}

func insideRuleDir(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func ruleSignature(id string, name, summary plugin.Localized, cats []RuleCategory, args []string, digest string) string {
	b, _ := json.Marshal(struct {
		ID             string
		Name           plugin.Localized
		Summary        plugin.Localized
		Categories     []RuleCategory
		Args           []string
		LauncherDigest string
	}{id, name, summary, cats, args, digest})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func brokenGeneration(id string, err error) string {
	sum := sha256.Sum256([]byte(id + "\x00" + err.Error()))
	return "invalid:" + hex.EncodeToString(sum[:16])
}
