package gateway

import (
	"strings"
	"sync"
	"time"
	"unicode"
)

// What a page has the system draw in magpie's name, with no more than its
// default tier: menus, a tray icon, the Dock's badge, notifications. The
// system builds a menu on the app's main thread and keeps the user in it, so
// each has a size the screen has room for, and a pace that leaves the user
// time to close the page.
const (
	desktopMenuItems = 256 // of one menu, its submenus' with them
	desktopMenuDeep  = 5
	desktopLabelMax  = 200 // characters, as the others
	desktopTipMax    = 300
	desktopTrayTitle = 48
	desktopBadgeMax  = 16
)

// desktopText is s on one line, its first n characters.
func desktopText(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		if n == 0 {
			break
		}
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		n--
	}
	return strings.TrimSpace(b.String())
}

// desktopMenu is the page's menu v as the system is given it: what a menu's
// item has and nothing else.
func desktopMenu(v any) []map[string]any {
	left := desktopMenuItems
	var menu func(v any, deep int) []map[string]any
	menu = func(v any, deep int) []map[string]any {
		arr, _ := v.([]any)
		var out []map[string]any
		for _, x := range arr {
			it, ok := x.(map[string]any)
			if !ok {
				continue
			}
			if left == 0 {
				break
			}
			left--
			cp := map[string]any{}
			for k, n := range map[string]int{"type": 16, "label": desktopLabelMax, "tooltip": desktopTipMax, "accelerator": 64} {
				if s, ok := it[k].(string); ok {
					cp[k] = desktopText(s, n)
				}
			}
			if id, ok := it["click"].(string); ok && len(id) <= 64 {
				cp["click"] = id
			}
			for _, k := range []string{"enabled", "checked"} {
				if on, ok := it[k].(bool); ok {
					cp[k] = on
				}
			}
			if deep < desktopMenuDeep {
				if items := menu(it["submenu"], deep+1); len(items) > 0 {
					sub := make([]any, len(items))
					for i, s := range items {
						sub[i] = s
					}
					cp["submenu"] = sub
				}
			}
			out = append(out, cp)
		}
		return out
	}
	return menu(v, 1)
}

// desktopTray is the page's tray icon as the system is given it.
func desktopTray(opts map[string]any) map[string]any {
	out := map[string]any{}
	if s, ok := opts["title"].(string); ok {
		out["title"] = desktopText(s, desktopTrayTitle)
	}
	if s, ok := opts["tooltip"].(string); ok {
		out["tooltip"] = desktopText(s, desktopTipMax)
	}
	if s, ok := opts["icon"].(string); ok {
		out["icon"] = s
	}
	if items := desktopMenu(opts["menu"]); len(items) > 0 {
		menu := make([]any, len(items))
		for i, it := range items {
			menu[i] = it
		}
		out["menu"] = menu
	}
	return out
}

// desktopPace is how often a page may do something: burst times at once, and
// again as every goes by.
type desktopPace struct {
	mu    sync.Mutex
	burst int
	every time.Duration
	owed  time.Time // when all of burst is there again
}

func (p *desktopPace) take(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.owed.Before(now) {
		p.owed = now
	}
	if p.owed.Sub(now) > time.Duration(p.burst-1)*p.every {
		return false
	}
	p.owed = p.owed.Add(p.every)
	return true
}

// All pages' together: what they take up is one screen.
var (
	desktopMenuPace   = &desktopPace{burst: 6, every: 2 * time.Second}
	desktopNotifyPace = &desktopPace{burst: 10, every: 3 * time.Second}
)
