package plugin

// Whether magpie updates a plugin by itself, each plugin's own switch on
// its page (@ApocalypseYun on X: 插件能不能允许用户来设置是否自动更新呢？第三方的
// 插件现在必须手动点击更新，社区的又是自动更新不能锁版本). The hourly look
// (CheckUpdates) and the reader's Check for updates (CheckNow) ask
// AutoUpdates; a plugin it doesn't update waits for the reader, with the
// dot on Plugins and its Update button, as before.
//
// The version a moved built-in subscription needs (provider's
// keepMovedCurrent, its mover's min) is not an automatic update in this
// sense: a min is a fix the subscription needs, so a plugin below it is
// raised to it, and to it alone when its switch is off.

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// The values of Entry.AutoUpdate the user can set: "" is magpie's default.
const (
	AutoUpdateOn  = "on"
	AutoUpdateOff = "off"
)

// AutoUpdates is whether magpie updates e by itself now: what its switch
// says (AutoUpdateWanted), and never while it is turned off.
func AutoUpdates(e Entry) bool {
	return !e.Off && AutoUpdateWanted(e)
}

// AutoUpdateWanted is what e's Automatic updates switch says, whether or
// not the plugin is on: the user's own choice, and with none magpie's
// default: the community's npm packages update by themselves, anyone
// else's, or one from a git repository, waits for the reader. Never one
// pinned to a version (the user chose it) or from a folder (it has no
// versions), which have no switch. A plugin turned off keeps its choice
// and doesn't update until it is on again (AutoUpdates); the switch read
// the turned-off state, so switching it on came back off, every time
// (jjiabdhhdhjiann on X: 不能启用自动更新).
func AutoUpdateWanted(e Entry) bool {
	if IsPath(e.Spec) || Pinned(e.Spec) {
		return false
	}
	switch e.AutoUpdate {
	case AutoUpdateOn:
		return true
	case AutoUpdateOff:
		return false
	}
	return !IsGit(e.Spec) && Official(Name(e.Spec))
}

// SetAutoUpdate keeps the user's choice of whether magpie updates the
// plugin named by itself: "on", "off", or "" for magpie's default. A
// folder has no versions and one pinned to a version stays on it, so
// neither takes a choice; nor does a value it doesn't know.
func SetAutoUpdate(name, value string) error {
	if !slices.Contains([]string{"", AutoUpdateOn, AutoUpdateOff}, value) {
		return fmt.Errorf("automatic updates are %q, %q or default, not %q", AutoUpdateOn, AutoUpdateOff, value)
	}
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return err
	}
	i := indexOf(l, name)
	if i < 0 {
		return fmt.Errorf("no plugin %q", name)
	}
	switch spec := l.Plugins[i].Spec; {
	case IsPath(spec):
		return fmt.Errorf("%s is a folder: it has no versions to update to", name)
	case Pinned(spec):
		return errors.New(spec + " is pinned to a version, which stays until you update it")
	}
	l.Plugins[i].AutoUpdate = value
	return save(l)
}

// Keep marks each plugin named as one the user keeps though it goes
// unused (Entry.Kept); none named, or a name no plugin has, is an error,
// and nothing is written then.
func Keep(names []string) error {
	if len(names) == 0 {
		return errors.New("no plugin to keep was picked")
	}
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return err
	}
	for _, name := range names {
		i := indexOf(l, name)
		if i < 0 {
			return fmt.Errorf("no plugin %q", name)
		}
		l.Plugins[i].Kept = true
	}
	return save(l)
}

// InstallVersion installs the version given of the npm plugin named, its
// spec kept as it is: what a moved subscription needs (its mover's min)
// when the user turned the plugin's automatic updates off, so it is raised
// to that version and no further.
func InstallVersion(ctx context.Context, name, version string) error {
	_, err := add(ctx, Name(WithoutUser(name)), version)
	return err
}
