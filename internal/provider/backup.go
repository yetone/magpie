package provider

// A backup carries providers.json's entries as they are stored, and puts
// them back on another machine (see internal/backup).

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// handOver is HandOver: a var so a test can see it asked.
var handOver = HandOver

// Stored is the providers as providers.json keeps them: keys included,
// signed-in accounts only as the model picks the user made for them. A
// file that can't be read is an error, never none: a backup or a sync
// carrying none would take every provider away where it is put back.
func Stored() ([]Provider, error) {
	f, err := read()
	return f.Providers, err
}

// Restore puts providers from a backup in. Each replaces the one here with
// its id; one that came without keys keeps the keys already here, and
// one without an access key or balance token keeps those (KeepSecrets). It
// returns how many were new and how many replaced one here.
func Restore(ps []Provider) (added, replaced int, err error) {
	f, err := read()
	if err != nil {
		return 0, 0, err
	}
	for _, p := range ps {
		p.IconURL = ""
		if p.ID == "" || p.ID != Slug(p.ID) || p.ID == "magpie" {
			continue
		}
		i := -1
		for j := range f.Providers {
			if f.Providers[j].ID == p.ID {
				i = j
				break
			}
		}
		if i < 0 {
			p.KeepSelf = false
			f.Providers = append(f.Providers, p)
			added++
			continue
		}
		keepSelf := f.Providers[i].KeepSelf // this computer's own (Mirror)
		keepThis := f.Providers[i].ThisDevice
		f.Providers[i] = KeepSecrets(p, f.Providers[i], p.Key == "" && len(p.Keys) == 0)
		f.Providers[i].KeepSelf = keepSelf
		f.Providers[i].ThisDevice = f.Providers[i].ThisDevice || keepThis // a restore doesn't send it away
		replaced++
	}
	if added+replaced == 0 {
		return 0, 0, nil
	}
	return added, replaced, store(f)
}

// StoredGroups is the groups as saved: the user's own, and the found ones
// the user removed. As with Stored, a file that can't be read is an error.
func StoredGroups() ([]Group, error) {
	f, err := read()
	return f.Groups, err
}

// RestoreGroups puts groups from a backup in, each replacing the one here
// with its id.
func RestoreGroups(gs []Group) error {
	if len(gs) == 0 {
		return nil
	}
	f, err := read()
	if err != nil {
		return err
	}
	for _, g := range gs {
		if g.ID == "" || g.ID != GroupSlug(g.ID) {
			continue
		}
		g.Auto = false
		if i := slices.IndexFunc(f.Groups, func(x Group) bool { return x.ID == g.ID }); i >= 0 {
			// Keep this computer's manual stage pin when restoring a backup
			// that does not carry one of its own.
			if g.First == "" && !g.Hidden && !f.Groups[i].Hidden && f.Groups[i].First != "" {
				g.First = pinKept(providerEntries(), f.Groups, f.Groups[i], g, false)
			}
			if !g.Hidden && !f.Groups[i].Hidden {
				g.savedOver(providerEntries(), f.Groups[i])
			}
			f.Groups[i] = g
		} else {
			f.Groups = append(f.Groups, g)
		}
	}
	return store(f)
}

// Mirror makes the providers and groups exactly these, as sync brings them
// from another computer: one not among them goes, one that came without
// keys keeps the keys it has here, and an access key or balance token it
// came without is kept too (KeepSecrets). Which account an agent is kept
// signed in to (KeepLogin, KeepLoginAs, SwitchOnly, AutoSwitch, SwitchNext, Isolated), whether its app is
// restarted to follow (RestartApp), and whether a Remote magpie that is
// this magpie is used anyway (KeepSelf), is this computer's own:
// one person signs in to a personal account at home and a work account at
// the office, and sync set each computer to the other's every day. A
// provider kept on this computer (OnThisDevice) is neither replaced nor
// removed by them.
func Mirror(ps []Provider, gs []Group) error { return mirror(ps, gs, false) }

// MirrorKeepingSettings is Mirror with each provider here keeping its own
// settings (WithSettingsOf), as a computer whose provider settings stay
// on it (davsync's Config.ProviderSettingsHere) takes another's list and
// keys: a provider new here takes the settings it came with, which it
// needs some of.
func MirrorKeepingSettings(ps []Provider, gs []Group) error { return mirror(ps, gs, true) }

func mirror(ps []Provider, gs []Group, settingsHere bool) error {
	f, err := read()
	if err != nil {
		return err
	}
	here := map[string]Provider{}
	for _, p := range f.Providers {
		here[p.ID] = p
	}
	out := []Provider{}
	for _, p := range ps {
		p.IconURL = ""
		if p.ID == "" || p.ID != Slug(p.ID) || p.ID == "magpie" {
			continue
		}
		// a provider kept on this computer isn't replaced by another
		// computer's copy of its id, and one another computer keeps (one
		// on its loopback, from a magpie that still sent it) is not here
		// to be taken in
		if h := here[p.ID]; p.OnThisDevice() || h.OnThisDevice() {
			continue
		}
		if h, ok := here[p.ID]; ok {
			p = KeepSecrets(p, h, p.Key == "" && len(p.Keys) == 0)
			p.KeepLogin, p.KeepLoginAs, p.SwitchOnly, p.RestartApp = h.KeepLogin, h.KeepLoginAs, h.SwitchOnly, h.RestartApp
			p.KeepSelf, p.AutoSwitch, p.AutoSwitchSet = h.KeepSelf, h.AutoSwitch, h.AutoSwitchSet
			p.SwitchNext = h.SwitchNext
			p.PiAutoSwitch, p.PiPool = h.PiAutoSwitch, slices.Clone(h.PiPool)
			p.CodexContinue = h.CodexContinue
			p.Isolated = h.Isolated
			if settingsHere {
				p = WithSettingsOf(p, h)
			}
		} else {
			p.KeepLoginAs = "" // an account signed in on the other computer
			p.Isolated = false // the other computer's Claude Code, not this one's
			p.KeepSelf = false // kept on the other computer, of a magpie that isn't this one
			// automatic switching is turned on here only by a word given here
			p.AutoSwitch, p.AutoSwitchSet, p.SwitchNext = false, false, ""
			p.PiAutoSwitch, p.PiPool = false, nil
			p.CodexContinue = ""

		}
		out = append(out, p)
	}
	for _, h := range f.Providers { // and those kept here stay, whatever the others have
		if h.OnThisDevice() {
			out = append(out, h)
		}
	}
	f.Providers = out
	before := f.Groups
	hereGroups := map[string]Group{}
	for _, g := range before {
		if !g.Hidden {
			hereGroups[g.ID] = g
		}
	}
	f.Groups = slices.DeleteFunc(slices.Clone(gs), func(g Group) bool { return g.ID == "" || g.ID != GroupSlug(g.ID) })
	for i := range f.Groups {
		g := &f.Groups[i]
		if g.Hidden {
			continue
		}
		// Group.First (an account or folded member pinned on the Routing
		// stage) is this computer's own: keep what is pinned here across
		// syncs, but for an edit that puts another member first (pinKept),
		// and never take another computer's pin in.
		if h, ok := hereGroups[g.ID]; ok {
			entries := providerEntries()
			g.First = pinKept(entries, f.Groups, h, *g, false)
			g.savedOver(entries, h)
		} else {
			g.First, g.RoutedAt, g.BehindAt = "", time.Time{}, nil
		}
	}
	// each as edited on the computer it came from, not here now
	f.stamps = stampGiven
	if err := store(f); err != nil {
		return err
	}
	// the groups the other computer doesn't have are gone here too, but
	// one new here that went by the id before is that group, renamed there
	var gone []string
	for _, g := range before {
		if g.Hidden || slices.ContainsFunc(f.Groups, func(n Group) bool { return n.ID == g.ID && !n.Hidden }) {
			continue
		}
		i := slices.IndexFunc(f.Groups, func(n Group) bool {
			_, had := hereGroups[n.ID]
			return !n.Hidden && !had && slices.Contains(n.Former, g.ID)
		})
		if i < 0 {
			gone = append(gone, g.ID)
			continue
		}
		groupRenamed(g.ID, f.Groups[i].ID)
	}
	groupsGone(gone)
	return nil
}

// Carried is the plugins a backup or a sync carries: those added from npm
// or a git repository, on or off as the user left them, with their options:
// without keys, those whose names look like a key are left out, as a
// provider's secret headers are. A plugin added from a file or folder is
// this computer's alone, and a plugin's sign-ins (plugin-auth.json) stay
// here, as a subscription's do. A list that can't be read is an error:
// carried as none, a sync takes every plugin away on the other side, and
// a backup put back has none to install.
func Carried(keys bool) ([]plugin.Entry, error) {
	l, err := plugin.LoadNow()
	if err != nil {
		return nil, err
	}
	var out []plugin.Entry
	for _, e := range l.Plugins {
		if plugin.IsPath(e.Spec) {
			continue
		}
		e.Options = CarriedOptions(e.Options, keys)
		out = append(out, e)
	}
	return out, nil
}

// CarriedOptions is a plugin's options as another computer gets them:
// without keys, those whose names look like one are left out.
func CarriedOptions(opts map[string]any, keys bool) map[string]any {
	if keys {
		return opts
	}
	return withoutSecretOptions(opts)
}

// withoutSecretOptions is opts without the values whose names look like a
// key, at any depth: nil when nothing is left.
func withoutSecretOptions(opts map[string]any) map[string]any {
	var strip func(v any) any
	strip = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, v := range x {
				if !SecretHeader(k) {
					out[k] = strip(v)
				}
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, v := range x {
				out[i] = strip(v)
			}
			return out
		}
		return v
	}
	out, _ := strip(map[string]any(opts)).(map[string]any)
	if len(out) == 0 {
		return nil
	}
	return out
}

// PluginsNotHere is what of the plugins another computer has (Carried)
// AddPlugins installs here: those of no package this computer has, each
// package once. An import and magpie restore name them first.
func PluginsNotHere(es []plugin.Entry) []plugin.Entry {
	here := map[string]bool{}
	for _, e := range plugin.Load().Plugins {
		here[plugin.Name(e.Spec)] = true
	}
	var out []plugin.Entry
	for _, e := range es {
		// as an add takes it (plugin.AddExact)
		e.Spec = plugin.WithoutUser(strings.TrimSpace(e.Spec))
		if e.Spec == "" || plugin.IsPath(e.Spec) || here[plugin.Name(e.Spec)] {
			continue
		}
		here[plugin.Name(e.Spec)] = true
		out = append(out, e)
	}
	return out
}

// LocalPluginNames names the plugins added here from a folder or a file,
// which a backup file doesn't carry: each by the name its package.json
// gives, else its folder's or file's own, never its path.
func LocalPluginNames() []string {
	var out []string
	for _, e := range plugin.Load().Plugins {
		if !plugin.IsPath(e.Spec) {
			continue
		}
		n := plugin.PackageName(e.Spec)
		if n == e.Spec {
			n = filepath.Base(plugin.Target(e.Spec))
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// AddPlugins installs the plugins another computer has (Carried) that
// aren't here, the way the Plugins page adds one, and hands each a
// deprecated built-in it serves (HandOver). It never takes a plugin away
// or changes one already here; a removal is davsync's, which tracks the
// plugins both sides had at the last sync. With plugin.KeepHere a Git one
// whose package turns out to be here isn't put in its place either. It
// returns the specs added and why the others couldn't be.
func AddPlugins(ctx context.Context, es []plugin.Entry) (added []string, failed map[string]error) {
	for _, e := range PluginsNotHere(es) {
		// the package that computer installed, as it has it: never
		// taken for a community plugin's name, or held while the
		// community's list can't be read
		got, err := addPluginWith(ctx, e.Spec, addPluginExact)
		if err == nil && e.Off {
			err = plugin.SetOff(got.Spec, true)
		}
		if err == nil && len(e.Options) > 0 {
			err = plugin.SetOptions(got.Spec, e.Options)
		}
		// whether it updates by itself, as the user set it there
		if err == nil && e.AutoUpdate != "" && !plugin.Pinned(got.Spec) {
			err = plugin.SetAutoUpdate(got.Spec, e.AutoUpdate)
		}
		if err != nil {
			if failed == nil {
				failed = map[string]error{}
			}
			failed[e.Spec] = err
			continue
		}
		added = append(added, e.Spec)
	}
	if len(added) > 0 {
		handOver(ctx, false)
	}
	return added, failed
}

// NotSignedIn is the subscriptions among ps (as a backup or a sync brings
// them: their model picks and settings alone) that no account here is
// signed in to: they are listed once one is, and are to be signed in to on
// this computer. A subscription the user removed from magpie is not one.
func NotSignedIn(ps []Provider) []string {
	have := map[string]bool{}
	for _, p := range All() {
		have[p.ID] = true
	}
	return notSignedIn(ps, have)
}

// notSignedIn is NotSignedIn with the ids of the providers here given.
func notSignedIn(ps []Provider, have map[string]bool) []string {
	var out []string
	for _, p := range ps {
		// the same subscription signed in here under its other id (a
		// built-in moved onto its plugin on one computer and not on the
		// other, #1940) is signed in
		if p.ID == "" || !OnlyPicks(p) || p.Hidden || have[p.ID] || have[samePlace(p.ID)] || slices.Contains(out, p.ID) {
			continue
		}
		out = append(out, p.ID)
	}
	return out
}

// ForgetPicks removes the settings kept of the subscriptions ids: their
// model picks and what was set for them. Only of ones no account here is
// signed in to (NotSignedIn), which the Providers list has no row for, so
// Delete can't be asked for them there; and unlike Delete it keeps no
// record of a provider that is gone, since a subscription signed in to
// again is the same one, its past calls with it. It answers with the ids
// it removed (CyberCaius on Discord).
func ForgetPicks(ids []string) ([]string, error) {
	f, err := read()
	if err != nil {
		return nil, err
	}
	out := NotSignedIn(f.Providers)
	out = slices.DeleteFunc(out, func(id string) bool { return !slices.Contains(ids, id) })
	if len(out) == 0 {
		return nil, nil
	}
	for _, id := range out {
		if err := providerInUse(id); err != nil {
			return nil, err
		}
	}
	f.Providers = slices.DeleteFunc(f.Providers, func(p Provider) bool {
		return slices.Contains(out, p.ID) && OnlyPicks(p)
	})
	return out, store(f)
}

// OnlyPicks is whether p, as providers.json keeps it, is a subscription's
// model picks and settings alone, with no endpoint or key of its own: it
// is signed in to, never given a key.
func OnlyPicks(p Provider) bool { return !hasEndpoint(normalize(p)) }

// SetThisDevice keeps a provider on this computer, out of sync, or lets it
// sync again (Provider.ThisDevice); one on loopback, kept here without the
// mark, syncs then all the same (SyncLocal).
func SetThisDevice(id string, only bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.ThisDevice = only
	p.SyncLocal = !only && p.OnLoopback()
	return Save(*p)
}

// SyncedOnly is the providers and their order without those kept on this
// computer (OnThisDevice): what sync sends out.
func SyncedOnly(ps []Provider, order []string) ([]Provider, []string) {
	here := map[string]bool{}
	out := slices.DeleteFunc(slices.Clone(ps), func(p Provider) bool {
		if p.OnThisDevice() {
			here[p.ID] = true
		}
		return here[p.ID]
	})
	return out, slices.DeleteFunc(slices.Clone(order), func(id string) bool { return here[id] })
}
