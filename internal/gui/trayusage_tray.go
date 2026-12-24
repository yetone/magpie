//go:build !nogui

package gui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/egress"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// watchTrayUsage keeps the tray's cards up to date, and magpie's name over
// today's total in the tooltip while there are none (trayIdleTip).
func (h *host) watchTrayUsage() {
	wake := make(chan struct{}, 1)
	woken := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	paint := &trayPaint{h: h}
	// a card ticked or unticked in Settings, or another of its choices:
	// drawn at once from the last reading (trayPickedNow), then read again
	onTrayUsage = func() {
		go func() {
			<-h.ready
			s := settings.Load()
			lang := trayLang(s.Lang, systemLang)
			if cards, ok := trayPickedNow(lang, s.TrayUsages); ok {
				paint.put(s, lang, cards, false)
			}
		}()
		woken()
	}
	// a card read while stale is refreshed behind it: read it again once
	// that lands, not a tick later, so the menu bar says what the panel does
	provider.OnSubscriptionUsage(woken)
	// another account answering, or the agent switched to another: a card
	// following the account in use reads it (#1516), paced (trayServedWait)
	moved := make(chan struct{}, 1)
	provider.OnServedMoved(func() {
		select {
		case moved <- struct{}{}:
		default:
		}
	})
	// the Claude accounts' way out moved into, or out of, a region
	// Anthropic doesn't list: the tooltip says so at once
	egress.OnChange(woken)
	// the taskbar turned dark or light: the figure in its colour
	if runtime.GOOS == "windows" {
		h.app.Event.OnApplicationEvent(events.Windows.SystemThemeChanged, func(*application.ApplicationEvent) { woken() })
	}
	// Schedule native cell clicks on the application thread after startup.
	onTrayCellClick = func(id string) {
		h.whenReady(func() { application.InvokeAsync(func() { h.trayCellClick(id) }) })
	}
	go func() {
		<-h.ready       // the tray is made once the app runs
		served := false // woken by another account answering
		waiting := true // no figure yet: the vendors read as ever
		for {
			ran := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if !waiting {
				// read on its interval, sharing the clock with the alerts
				// and the background refresh (provider.ReadEvery)
				ctx = provider.ReadEvery(ctx, trayUsageEvery())
			}
			// the accounts shown are read first, and the rest wake it again
			trayReadCards(provider.InParts(ctx), settings.Load().TrayUsages)
			cancel()
			// what is ticked now, a tick made during the read too (a card
			// ticked then is read again on the wake the tick left)
			s := settings.Load()
			// in magpie's language, as the tray menu is (yi_time)
			lang := trayLang(s.Lang, systemLang)
			cards, _ := trayPickedNow(lang, s.TrayUsages)
			label := paint.put(s, lang, cards, served)
			// the first answer can take a while; look again soon after it
			next := trayUsageEvery()
			if waiting = label == "" && len(s.TrayUsages) > 0; waiting {
				next = 20 * time.Second
			}
			served = false
			timer := time.After(next)
		wait:
			select {
			case <-wake:
			case <-timer:
			case <-moved:
				run, pause := trayServedWait(s.TrayUsages, time.Since(ran))
				if !run {
					goto wait
				}
				select {
				case <-time.After(pause):
				case <-backendCtx.Done():
					return
				}
				served = true
			case <-backendCtx.Done():
				// handed the gateway to the new version, whose icon
				// shows the usage now: this one's is hidden (#4938)
				return
			}
		}
	}()
}

// trayPaint puts the cards up beside the tray icon: from the loop after
// a read, and from a tick in Settings at once, one at a time.
type trayPaint struct {
	h               *host
	mu              sync.Mutex
	shown, drawnAs  string // what was last set; the cells last put up
	drawn, numbered bool
}

// put draws cards as s says, and gives the menu bar's text; served: woken
// by another account answering.
func (p *trayPaint) put(s settings.Settings, lang string, cards []provider.SubscriptionQuota, served bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	h := p.h
	cells, label, tip := trayCardsView(lang, cards, time.Now(), s.QuotaLeft, s.TrayPace, s.TrayWindows)
	if s.TrayNoLogos {
		cells = trayPlain(cells)
	} else if s.TrayAnthropicMark {
		cells = trayAnthropic(cells)
	}
	if tip == "" {
		currency, rate := trayCurrency()
		tip = trayIdleTip(lang, trayMoney(trayTotalSum(usage.Today), s.TrayNoCost), currency, rate)
	}
	if w := trayEgressTip(lang, trayEgress()); w != "" {
		tip = w + "\n" + tip
	}
	// Windows' tray shows no text: the first card's figure is its
	// icon instead (traynumber.go), drawn for the taskbar's size and
	// colour
	fig, figKey := trayIconFigure(runtime.GOOS, s.TrayNoNumber, cells), ""
	if fig != "" {
		figKey = fmt.Sprint(fig, "@", trayIconSize(), trayTaskbarDark())
	}
	text := label
	if runtime.GOOS != "darwin" {
		cells = nil
	} else if label != "" {
		// the menu bar sets the text hard against the icon
		label = " " + label
	}
	// what is shown, to set it again only when it changes
	now := label + "\x00" + tip + "\x00" + figKey
	for _, c := range cells {
		now += "\x00" + c.Letter + strings.Join(c.Rows, "\x01")
		if c.Plain {
			now += "\x02"
		}
	}
	if now != p.shown {
		p.shown = now
		// the Mac's cells as an image, the text where it can't be
		if len(cells) > 0 {
			h.tray.SetLabel("")
		} else {
			if p.drawn {
				p.drawn = false
				trayImageHide()
				h.setBird(h.restFrame())
			}
			h.tray.SetLabel(label)
		}
		if runtime.GOOS == "windows" {
			p.numbered = h.setTrayNumber(fig, p.numbered)
		}
		h.tray.SetTooltip(tip)
		// Wails' is a no-op on Linux; until the tray is up, again next time
		if !setTrayTip(h.tray, tip) {
			p.shown = ""
		}
	}
	// Reapply even unchanged cells: a system menu-bar rebuild can
	// replace the composed image with Wails' bird icon. Not for
	// another account answering, which wakes it many times a
	// second when nothing shown has changed (trayServedGap).
	if len(cells) > 0 && (!served || now != p.drawnAs) {
		p.drawnAs = now
		bird := h.restFrame() // held while requests are in flight
		if s.TrayNoBird {
			bird = nil // the cards alone
		}
		if trayImageShow(cells, bird) {
			p.drawn = true
		} else {
			h.tray.SetLabel(label)
			p.shown, p.drawnAs = "", "" // and try again next time
		}
	}
	return text
}

// setTrayNumber makes Windows' tray icon fig (trayNumberIcon), or the
// app's icon again when there is none and it was one (numbered); it says
// whether the icon is a figure now. Wails sets one icon for a dark and a
// light taskbar alike, so it is drawn again when the taskbar's changes.
func (h *host) setTrayNumber(fig string, numbered bool) bool {
	if fig != "" {
		if icon := trayNumberIcon(fig, trayIconSize(), trayTaskbarDark()); icon != nil {
			h.tray.SetIcon(icon)
			return true
		}
	}
	if numbered {
		h.tray.SetIcon(winTrayIcon)
	}
	return false
}

// trayCellClick opens the allowance represented by the clicked image cell.
// A visible panel closes on the next click, as clicking the bird does.
func (h *host) trayCellClick(id string) {
	if id == "" {
		return
	}
	if settings.Shared().Tray == "window" {
		h.ShowMain(quotaView(id))
		return
	}
	w, _ := h.panelWin()
	if w == nil {
		return
	}
	if !windowOpen(w) {
		w.ExecJS(panelQuotaJS(id))
	}
	h.togglePanel()
}
