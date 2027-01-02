package gui

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/settings"
)

// settings.json is written by more than the page: `magpie settings set`, an
// agent through magpie's MCP server, the TUI, sync, a restored backup, the
// page of another magpie on this computer, an editor. What reads it as it
// goes follows by itself. The rest (the menu bar, the Dock, the fonts, the
// tray menu's language, the update check) was told by the page's own save
// alone, so `magpie settings set trayNoActivity on` changed nothing until a
// restart (huipeng on Discord). settingsFollower tells it whoever saved.

// settingsLookEvery is how often the app looks for settings saved
// elsewhere: one stat of the file.
const settingsLookEvery = 2 * time.Second

// settingsFollower has what is told of the settings follow them. last is
// what it was told of last, nil until the app follows the file
// (keepSettingsFollowed).
type settingsFollower struct {
	mu   sync.Mutex
	last *settings.Settings
}

var settingsFollowed settingsFollower

// saved has the page's own save followed before the page is answered. was
// is what the settings were before it, for where the file isn't followed.
func (f *settingsFollower) saved(was settings.Settings) {
	f.mu.Lock()
	if f.last != nil {
		was = *f.last
	}
	f.tellLocked(&was, f.last != nil)
}

// look has what was saved elsewhere since the last time followed. The
// first look only notes the settings the app runs with.
func (f *settingsFollower) look() {
	f.mu.Lock()
	f.tellLocked(f.last, true)
}

// tellLocked tells of what changed from was, once whoever asks: the page's
// save and a look can both be here for one change, so with note the settings
// are noted before anyone is told. It unlocks f.mu, which nothing told runs
// under: a font or a menu waits for the window's thread.
func (f *settingsFollower) tellLocked(was *settings.Settings, note bool) {
	now := settings.RefWhole()
	// one that doesn't read whole (an editor halfway through its save) is
	// unknown, not the defaults or a save before: the next look has it
	if now == nil {
		f.mu.Unlock()
		return
	}
	if note {
		f.last = now
	}
	if was == nil || was == now {
		f.mu.Unlock()
		return
	}
	// begun under the lock, so the page's save that finds a look was first
	// is still answered after it: the page stops asking on the old error
	// (#294)
	ask := updateAskedBy(now, was) && updates.beginAsked()
	f.mu.Unlock()
	if ask {
		go updates.run()
	}
	settingsChanged(now, was)
}

// keepSettingsFollowed looks every settingsLookEvery until ctx ends: with
// the app, or as a handover begins (keepReaching), whose new magpie looks.
func keepSettingsFollowed(ctx context.Context) {
	for ctx.Err() == nil {
		settingsFollowed.look()
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(settingsLookEvery):
		}
	}
}

// updateAskedBy says whether the change has the update feed asked again.
func updateAskedBy(now, was *settings.Settings) bool {
	// an update check that failed, without the proxy set just now, is
	// tried again through it, not in six hours (#294)
	if strings.TrimSpace(now.Proxy) != strings.TrimSpace(was.Proxy) && updates.json().State == "error" {
		return true
	}
	// another update channel: the feed is asked again on it, so the version
	// row and the header's Update follow (a download from every version is
	// dropped on Stable, run), unless automatic updates are off and nothing
	// was found
	return now.UpdateChannel != was.UpdateChannel && (!now.NoAutoUpdate || updates.json().Latest != "")
}

// settingsChanged tells what is told of the settings that they changed from
// was to now. A hook is nil where there is no app: a browser's page, a test.
func settingsChanged(now, was *settings.Settings) {
	if onFonts != nil && (!sameFont(now.UIFont, was.UIFont) || !sameFont(now.CodeFont, was.CodeFont) || now.FallbackFont != was.FallbackFont) {
		onFonts()
	}
	theSkydive.looked(*now, *was)
	if onDock != nil && (now.Dock != was.Dock || now.DockWindow != was.DockWindow || now.DockNever != was.DockNever) {
		onDock(*now)
	}
	// the bird showing requests in flight, or not, from now
	if onTrayBusy != nil && now.TrayNoActivity != was.TrayNoActivity {
		onTrayBusy()
	}
	if onTrayUsage != nil && trayUsageMoved(now, was) {
		onTrayUsage()
	}
	// an alert turned on or moved is looked at now, the Mac asked for its
	// leave to notify as it is turned on (#368)
	if onAlerts != nil && (alertsMoved(now, was) || was.CheckinAlertOff && !now.CheckinAlertOff) {
		onAlerts()
	}
	// the tray menu follows the page's language (#301)
	if onLang != nil && now.Lang != was.Lang {
		onLang()
	}
	// the tray menu's tick follows the Settings page and `magpie settings`
	if onLight != nil && now.LightweightOn() != was.LightweightOn() {
		onLight()
	}
	// when and how often allowances are read holds the background refresh
	if now.QuotaReads != was.QuotaReads || now.ClaudeReads != was.ClaudeReads || now.QuotaEvery != was.QuotaEvery {
		wakeQuotaEvery()
	}
	// the page binds a shortcut before it saves it (one refused isn't kept),
	// and binding the one bound does nothing: this is for the file's
	if onPanelShortcut != nil && now.PanelShortcut != was.PanelShortcut {
		_ = onPanelShortcut(now.PanelShortcut) // logged, and said in Settings
	}
}

// trayUsageMoved says whether the menu bar's allowances read another way:
// the cards it shows, any of them (TrayUsage is only the first), how often,
// with their logos or not (Claude's or Anthropic's), beside the bird or not,
// as Windows' icon or not, with their Pace numbers or not, with magpie's
// totals' cost or not and its currency, which of each subscription's
// windows, the language the tooltip is in (yi_time), as used or left (#122),
// and what the Overview hides, which the menu bar leaves out (trayShown).
func trayUsageMoved(now, was *settings.Settings) bool {
	return !slices.Equal(now.TrayUsages, was.TrayUsages) || now.TrayUsageEvery != was.TrayUsageEvery ||
		now.TrayNoLogos != was.TrayNoLogos || now.TrayAnthropicMark != was.TrayAnthropicMark ||
		now.TrayNoBird != was.TrayNoBird || now.TrayNoNumber != was.TrayNoNumber || now.TrayPace != was.TrayPace ||
		now.TrayNoCost != was.TrayNoCost || !maps.EqualFunc(now.TrayWindows, was.TrayWindows, slices.Equal) ||
		now.Lang != was.Lang || now.ChineseUnits != was.ChineseUnits || now.TrayCostIn() != was.TrayCostIn() ||
		now.QuotaLeft != was.QuotaLeft || !slices.Equal(now.UsageCardsHidden, was.UsageCardsHidden) ||
		!slices.Equal(now.UsageWindowsHidden, was.UsageWindowsHidden)
}

// alertsMoved says whether an alert's threshold changed while one is on.
func alertsMoved(now, was *settings.Settings) bool {
	return (now.UsageAlert != was.UsageAlert || now.BalanceAlert != was.BalanceAlert || now.ResetReminder != was.ResetReminder ||
		now.TurnDoneAlert != was.TurnDoneAlert || now.MaskAlert != was.MaskAlert) &&
		(now.UsageAlert > 0 || now.BalanceAlert > 0 || now.ResetReminder > 0 || now.TurnDoneAlert > 0 || now.MaskAlert)
}
