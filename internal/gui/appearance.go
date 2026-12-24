package gui

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// Settings › General's Accent color and Background image
// (CHENGJIAHEGOXIS on X): a colour of the user's own for magpie's
// buttons, links and selection, and a picture of their own behind the
// window's pages. Both are drawn by lookCSS, a stylesheet boot.js puts in
// the page before it paints and /api/appearance/css hands a page whose
// settings changed (appearance.js).

// maxWallpaper is the largest picture taken.
const maxWallpaper = 16 << 20

// wallpaperTypes are the pictures every webview magpie runs in draws.
var wallpaperTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// wallpaperType is b's type when it is a picture magpie takes.
func wallpaperType(b []byte) (string, error) {
	if len(b) == 0 || len(b) > maxWallpaper {
		return "", fmt.Errorf("a background image is %d MB at most", maxWallpaper>>20)
	}
	ct := http.DetectContentType(b)
	for _, t := range wallpaperTypes {
		if ct == t {
			return ct, nil
		}
	}
	return "", errors.New("a background image is a PNG, JPEG, GIF or WebP picture")
}

// lookKey is what the page compares to know its look is the saved one,
// as app.js's applyPrefs writes it: the accent, the wallpaper's stamp and
// Increase contrast. The contrast comes last, with no comma of its own,
// so the key of magpie's own look stays "," for the pages that start
// from it.
func lookKey(s settings.Settings) string {
	w := ""
	if s.Wallpaper != 0 && !s.WallpaperOff {
		w = strconv.FormatInt(s.Wallpaper, 10)
	}
	return s.Accent + "," + w + s.Contrast
}

// contrastCSS is Settings › Appearance › Increase contrast's stylesheet
// (usrname1833 on Discord), in light and dark; contrast.css records the
// ratios its colours were chosen for.
//
//go:embed contrast.css
var contrastCSS string

// contrastFollowCSS is contrastCSS left to the system: magpie's own look
// draws it only while the system asks for more contrast.
var contrastFollowCSS = "@media (prefers-contrast: more){\n" + contrastCSS + "}\n"

// lookCSS is the stylesheet that draws s's accent, wallpaper and
// contrast; for magpie's own look, contrastFollowCSS alone. The accent,
// the wallpaper and contrast's colours never apply under Omarchy, whose
// theme is the look there.
func lookCSS(s settings.Settings) string {
	var b strings.Builder
	if c, ok := parseHex(s.Accent); ok {
		light := accentVars(c, false) + ";" + tintVars(c, lightSurfaces, false)
		dark := accentVars(c, true) + ";" + tintVars(c, darkSurfaces, true) + ";" + popVar(c) + ";" + keptVars(darkKept)
		fmt.Fprintf(&b, "html:not(.omarchy):root{%s}\n", light)
		fmt.Fprintf(&b, "@media (prefers-color-scheme: dark){html:not(.omarchy):root:not([data-theme=\"light\"]){%s}}\n", dark)
		fmt.Fprintf(&b, "html:not(.omarchy):root[data-theme=\"dark\"]{%s}\n", dark)
		// the tray panel draws its surfaces on body.panel, so they are
		// tinted there too, the frosted panel's tint (tintPanel) with them
		lightP, darkP := tintVars(c, lightPanelSurfaces, false), tintVars(c, darkPanelSurfaces, true)
		fmt.Fprintf(&b, "@media (prefers-color-scheme: light){html:not(.omarchy):root:not([data-theme=\"dark\"]) body.panel{%s}}\n", lightP)
		fmt.Fprintf(&b, "html:not(.omarchy):root[data-theme=\"light\"] body.panel{%s}\n", lightP)
		fmt.Fprintf(&b, "@media (prefers-color-scheme: dark){html:not(.omarchy):root:not([data-theme=\"light\"]) body.panel{%s}}\n", darkP)
		fmt.Fprintf(&b, "html:not(.omarchy):root[data-theme=\"dark\"] body.panel{%s}\n", darkP)
	}
	if s.Wallpaper != 0 && !s.WallpaperOff {
		if fi, err := os.Stat(settings.WallpaperPath()); err == nil && fi.Mode().IsRegular() {
			b.WriteString(wallCSS(s))
			// the text inked again for the picture's own ends (wallink.go)
			if tone, ok := wallToneFile(settings.WallpaperPath(), s.Wallpaper); ok {
				if ink := wallInkCSS(s, tone); ink != "" {
					b.WriteString(wallSupports + ink + "}\n")
				}
			}
		}
	}
	// Increase contrast comes after the accent, in rules of the same
	// weight, so its edges and text are drawn over the accent's tints.
	// Left to the system, it is drawn while the system asks for more
	// contrast; turned on or off, the choice is what holds
	switch s.Contrast {
	case settings.ContrastMore:
		b.WriteString(contrastCSS)
	case "":
		b.WriteString(contrastFollowCSS)
	}
	return b.String()
}

// wallSupports is what the picture's rules are drawn under: a webview
// without color-mix (Safari before 16.2) would take --card as invalid and
// draw every card see-through, so it draws the plain page instead.
const wallSupports = "@supports (color:color-mix(in srgb,red 50%,transparent)){\n"

// wallPane is how much of a card's own colour it keeps over the veiled
// picture (mirror960896 on X: the cards over the middle hid it whole), so
// under a card the picture shows at 60% of what it does around it.
const wallPane = 40

// wallVeil is how much of the theme's background lies over the picture
// for show, how much of it shows (settings.WallpaperShow).
func wallVeil(show int) string {
	return fmt.Sprintf("color-mix(in srgb,var(--bg) %d%%,transparent)", 100-show)
}

// wallShow is s's WallpaperShow, magpie's own when unset.
func wallShow(s settings.Settings) int {
	if w := s.WallpaperShow; w >= settings.WallpaperShowMin && w <= settings.WallpaperShowMax {
		return w
	}
	return settings.WallpaperShowSelf
}

// wallOpaque are what is drawn in --card or --card-2 over other things on
// a page: sticky heads, tips, a dragged row. They keep the card's whole
// colour, or the page would read through them as it scrolls under.
// TestWallOverlaysStayOpaque finds every such rule in the stylesheets.
var wallOpaque = []string{
	".dragging", ".thumb", ".led-spd thead th", ".heat-grid .wd", ".sess-menu .sc-top",
	"#view-providers .pv-sel", "#view-groups .rt-gsel", ".mnhead", ".snip-wrap > .copy", ".cc-tip", ".mask-tip", ".action-confirm",
	".update-hide", ".status.lift", ".ctx-spark .at", ".ctx-tile", ".lib-pickbar", ".lib-subbar", ".lib-ag.profiles .cnt",
	".msk-ctip", ".msk-hub", ".rt-gedit > .bar", ".rt-cx",
	".rt-gedit > .ehead.stuck",
}

// wallGlass are the masking demo's boxes (redact.css), drawn in --card over
// the card it plays in: nothing scrolls under them, so they are glass, not
// blocks of the card's whole colour (chen on Discord). What the last of
// them says once the browser is signed in lies over the form it signed in
// with, which demo.js fades out.
var wallGlass = []string{".xq-box", ".xq-divider span", ".xq-bok"}

// wallBars are the bars of wallOpaque that stay in sight while a page's rows
// scroll under them. (.lib-subbar has its own glass.)
const wallBars = ".rt-gedit>.bar,#view-groups .rt-gsel,#view-providers .pv-sel,.lib-pickbar"

// wallCSS draws s's picture behind the window's pages: under a veil of
// the theme's background (one colour, the top layer), and under the cards
// too, which keep wallPane of their colour. The body's colour is still the
// theme's, which Windows' title bar is painted from (tintTitleBar). The
// page's ground is --ground, fixed to the window, so what hides what
// scrolls under it (the Providers page's add bar, a stuck head's --frost)
// paints the same picture under the same veil, not a band of the theme's
// colour over it (Antony Starr on Discord); TestWallGroundsFollowThePicture
// finds such a rule left on --bg.
// Increase contrast keeps the cards whole and the veil at magpie's own at
// least, as the system's Increase Contrast makes its panes opaque.
const (
	// Interactive rows/tiles over wallpaper that used opaque --pill/--pill-hover
	// on hover: lift to frosted glass with a subtle inner border (chen on Discord).
	wallHoverRows = ".pm-rrow:hover:not(:focus-visible),.pm-pop:hover:not(:focus-visible),.pm-act.ghost:hover:not(:disabled)," +
		".sv-strip:hover,.sv-group:hover,.call:hover," +
		".row.sess:hover,.led-rank .rk:hover,.chart .bar:hover,.sess-bar:hover,.sess-skill:hover,.sess-weeks .bar:hover," +
		".ctx-row:hover,.ctx-sess-row:hover,.ctx-vi-head:hover," +
		"button.row.lib-hubfolded:hover,button.row.lib-mcpsrv:hover,button.row.lib-mcpfailrow:hover,.lib-memstats .ms-tile:hover,.lib-pick:hover:not(.dim)," +
		".msk-row:hover,.msk-vrow:hover:not(:focus-visible),.msk-facet:hover,.md-row:hover,.mo-node:not(:disabled):hover,.mr-shape.known:hover," +
		".editor.importapps .approw:hover:not(.dim)"
	// Interactive controls/tiles that carry their own box-shadow (grid dividers,
	// button rings) or compact chrome: frosted glass background without replacing
	// their box-shadow.
	wallHoverControls = ".pm-prow:hover,.pm-act:not(.primary):not(.done):not(.go):hover:not(:disabled)," +
		".pm-link:hover,.pm-like:not(:disabled):hover,.pm-share:not(.done):hover," +
		".icon:hover,.text:not(.action):not(.danger):hover,.fold:hover,.field:hover:not(:disabled),.use:not(.add):hover," +
		".ag-handle:hover,.ag-show:hover,.ag-acc:hover,.ag-up:hover,.ag-link:hover,.ag-quiet:not(.red):hover,.ag-models:hover," +
		".kpi .kpi-pick:hover,.row.stat .us-more:hover,.subscription-head .us-more:hover,.sess-pick:hover,.sess-resume:hover," +
		".quota-acct-fold:hover,.quota-refresh:hover,.acct-eye:hover,.copy:hover,.key-edit:hover," +
		".lib-ag:not(.blocked):hover,.lib-calls:hover,.lib-health:hover," +
		".rt-read:hover,.rt-ghist-v:hover,.rt-op:hover," +
		".row.sm-sess .sm-speed:hover,.sess-nav:not(:disabled):hover,.sess-steps > summary:hover,.ctx-fold:hover,.uf-goal:not(.on):hover"
)

func wallCSS(s settings.Settings) string {
	const body = "html:not(.omarchy) body:not(.panel)"
	show := wallShow(s)
	var b strings.Builder
	b.WriteString(wallSupports)
	fmt.Fprintf(&b, "%s{--wall-veil:%s;--wall-card:var(--card);--wall-card-2:var(--card-2);--wall-hover:color-mix(in srgb,var(--wall-card) 48%%,color-mix(in srgb,var(--fg) 12%%,transparent));--wall-hover-ring:inset 0 0 0 1px color-mix(in srgb,var(--fg) 14%%,transparent);--wall-hover-blur:blur(14px) saturate(1.35);--ground:linear-gradient(var(--wall-veil),var(--wall-veil)),url(\"api/appearance/wallpaper?v=%d\") center/cover fixed no-repeat var(--bg);--frost:var(--ground);background:var(--ground)}\n", body, wallVeil(show), s.Wallpaper)
	fmt.Fprintf(&b, "%s .sidebar{background:transparent}\n", body)
	// the sidebar's Routing savings card (.sv-side) lets the picture through
	// like the page's cards (chen on Discord), while the sidebar's own chrome
	// (the active row pill, dragged row and the card's corner ×) keeps --card;
	// jump/save highlights (--lit-bg, pm-lit/flash) use a translucent light
	// green over the picture rather than opaque --green-soft (chen on Discord)
	// .qt .qt-sub stays sticky over scrolling table cells without going solid
	// black: --qt-sub-bg paints translucent --card over fixed --ground, so it
	// hides cells underneath while matching .qt-wrap pixel for pixel (chen A12).
	fmt.Fprintf(&b, "%[1]s :is(.view,.sidebar .sv-side){--card:color-mix(in srgb,var(--wall-card) %[2]d%%,transparent);--card-2:color-mix(in srgb,var(--wall-card-2) %[2]d%%,transparent);--qt-sub-bg:linear-gradient(var(--card),var(--card)),var(--ground);--lit-bg:color-mix(in srgb,var(--green) 24%%,transparent)}\n", body, wallPane)
	// sidebar active pill over wallpaper: soft frosted glass instead of solid
	// opaque dark/light block (chen on Discord)
	fmt.Fprintf(&b, "%s.side-nav :is(#nav:not(.hl-on) button[data-view].on,#prefs.on,#nav>.nav-top-hl:not([hidden])){background:color-mix(in srgb,var(--wall-card) 48%%,color-mix(in srgb,var(--fg) 8%%,transparent));box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--fg) 14%%,transparent),var(--seg-edge);backdrop-filter:blur(12px) saturate(1.3);-webkit-backdrop-filter:blur(12px) saturate(1.3)}\n", body)
	// Add provider tile hover over wallpaper: frosted glass that keeps white
	// provider names crisp without falling back to flat dark --pill (chen A16)
	fmt.Fprintf(&b, "%s #addSheet .tile:hover:not(.on){background:color-mix(in srgb,var(--wall-card) 68%%,color-mix(in srgb,var(--fg) 12%%,transparent));box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--fg) 14%%,transparent);backdrop-filter:blur(16px) saturate(1.3);-webkit-backdrop-filter:blur(16px) saturate(1.3)}\n", body)
	// Hover surfaces over wallpaper: frosted glass instead of solid opaque
	// --pill/--pill-hover blocks, leaving non-hovered surfaces as-is (chen on Discord)
	fmt.Fprintf(&b, "%s.side-nav :is(#nav:not(.hl-on) button[data-view]:hover:not(.on),#prefs:hover:not(.on),.side-gw:hover,.sv-side:hover){background:var(--wall-hover);box-shadow:var(--wall-hover-ring);backdrop-filter:var(--wall-hover-blur);-webkit-backdrop-filter:var(--wall-hover-blur)}\n", body)
	fmt.Fprintf(&b, "%s .view :is(%s){background:var(--wall-hover);box-shadow:var(--wall-hover-ring);backdrop-filter:var(--wall-hover-blur);-webkit-backdrop-filter:var(--wall-hover-blur)}\n", body, wallHoverRows)
	fmt.Fprintf(&b, "%s .view :is(%s){background:var(--wall-hover);backdrop-filter:var(--wall-hover-blur);-webkit-backdrop-filter:var(--wall-hover-blur)}\n", body, wallHoverControls)
	fmt.Fprintf(&b, "%s .view :is(%s){--card:var(--wall-card);--card-2:var(--wall-card-2)}\n", body, strings.Join(wallOpaque, ","))
	// a bar held over the rows that scroll by (a routing group's title and
	// its Save, the bars over picked rows): the card's whole colour was a
	// block over the picture, black in the dark theme, so it is frosted glass
	// (chen on Discord). The Linux app draws no backdrop-filter, and glass
	// without one lets the rows read through it: there the card is laid over
	// the picture itself, which hides them.
	fmt.Fprintf(&b, "%s{--wall-bar:color-mix(in srgb,var(--wall-card) 56%%,transparent);--wall-bar-blur:blur(18px) saturate(1.35)}\n", body)
	fmt.Fprintf(&b, "%[1]s.linux{--wall-bar:linear-gradient(color-mix(in srgb,var(--wall-card) %[2]d%%,transparent),color-mix(in srgb,var(--wall-card) %[2]d%%,transparent)),var(--ground);--wall-bar-blur:none}\n", body, wallPane)
	fmt.Fprintf(&b, "%[1]s .view :is(%[2]s),%[1]s .view .rt-gedit>.ehead.stuck::before{background:var(--wall-bar);backdrop-filter:var(--wall-bar-blur);-webkit-backdrop-filter:var(--wall-bar-blur)}\n", body, wallBars)
	// the masking demo's boxes. The label on its dashed line stays whole in
	// the Linux app, which blurs nothing: the dashes would strike it through.
	fmt.Fprintf(&b, "%[1]s{--wall-glass:color-mix(in srgb,var(--wall-card) 56%%,transparent)}\n%[1]s .view :is(%[2]s){background:var(--wall-glass);backdrop-filter:var(--wall-bar-blur);-webkit-backdrop-filter:var(--wall-bar-blur)}\n", body, strings.Join(wallGlass[:2], ","))
	fmt.Fprintf(&b, "%[1]s .view %[2]s{background:none}\n%[1]s.linux .view .xq-divider span{background:var(--wall-card)}\n", body, wallGlass[2])
	// a provider's row under the pointer a shade darker, as a routing group's
	// is: a page's card is glass here, and nothing said which row it was on
	// (chen on Discord)
	fmt.Fprintf(&b, "%s .view:not(.pv-lifting) .row.provider:hover:not(.dragging){background:var(--card-2)}\n", body)
	// the Gateway page's model picked for the snippets: glass, not a block of
	// the accent over the picture (chen on Discord)
	fmt.Fprintf(&b, "%s .view .row.model.selected{background:var(--wall-hover);box-shadow:var(--wall-hover-ring);backdrop-filter:var(--wall-hover-blur);-webkit-backdrop-filter:var(--wall-hover-blur)}\n", body)
	// menus, a field's hint, the scroll capsule and the Library's save bar:
	// frosted glass, not their near-solid ground, black over the picture in
	// the dark theme (chen on Discord). What they draw in --pill inside is
	// light ink instead. A dragged row, and what stays at a menu's edge while
	// its list scrolls by, stay solid: a blur inside a blurred menu blurs
	// nothing, and the rows read through. A menu with such an edge is less
	// clear, so the edge is no black box in it. The Linux app blurs nothing at
	// all, so its menus stay the card's colour (app.css).
	fmt.Fprintf(&b, "%[1]s{--wall-pop:color-mix(in srgb,var(--wall-card) 64%%,transparent);--wall-ink:color-mix(in srgb,var(--fg) 10%%,transparent);--wall-ink-2:color-mix(in srgb,var(--fg) 17%%,transparent)}\n", body)
	fmt.Fprintf(&b, "%[1]s:not(.linux) :is(.pop,.set-hint,.view-ends,.lib-savebar){--pop-bg:var(--wall-pop);--pill:var(--wall-ink);--pill-hover:var(--wall-ink-2)}\n%[1]s:not(.linux) .pop.sess-menu{background:var(--pop-bg)}\n%[1]s:not(.linux) .pop:has(.sc-top,.pm-go){--pop-bg:color-mix(in srgb,var(--wall-pop) 45%%,var(--wall-card))}\n", body)
	fmt.Fprintf(&b, "%[1]s:not(.linux) .pop :is(.sc-top,.pm-item.pm-go){background:var(--wall-card)}\n%[1]s:not(.linux) .pop .pm-item.pm-go:is(:hover,:focus){background:linear-gradient(var(--pill),var(--pill)),var(--wall-card)}\n%[1]s:not(.linux) .pop .am-or.dragging{background:var(--wall-card)}\n", body)
	// the arrow of the models' menu is its outer half: laid over the menu, two
	// layers of glass drew the whole square
	fmt.Fprintf(&b, "%[1]s .pop.am-pop::before{clip-path:polygon(-1px -1px,88%% -1px,-1px 88%%)}\n%[1]s .pop.am-pop.up::before{clip-path:polygon(calc(100%% + 1px) 12%%,calc(100%% + 1px) calc(100%% + 1px),12%% calc(100%% + 1px))}\n", body)
	// what a page draws while it loads: the same glass, not grey blocks; the
	// group market's are large enough to need the blur (chen on Discord)
	fmt.Fprintf(&b, "%[1]s{--wall-skel:color-mix(in srgb,var(--wall-card) 34%%,var(--wall-ink));--wall-skel-hi:color-mix(in srgb,var(--wall-card) 34%%,var(--wall-ink-2))}\n%[1]s .view{--skel:var(--wall-skel);--skel-hi:var(--wall-skel-hi)}\n", body)
	// the Library's light runs over one ground of theirs, not over two layers
	fmt.Fprintf(&b, "%[1]s .view .lib-skel .skeleton{background-image:linear-gradient(90deg,transparent 25%%,var(--skel-hi) 45%%,transparent 65%%)}\n", body)
	fmt.Fprintf(&b, "%[1]s .view .rt-gal-skflow .skeleton{backdrop-filter:var(--wall-hover-blur);-webkit-backdrop-filter:var(--wall-hover-blur)}\n", body)
	// the Routing stage's idle wires (routing.css .rt-wires path) in the dark
	// theme: --line is a dark grey drawn for an opaque card, near black over
	// the picture seen through the cards, so they are drawn in light ink
	// instead (chen on Discord). Wires in flight (.live, .lit) keep their
	// agent's colour; the light theme keeps --line.
	const wire = "--rt-wire:color-mix(in srgb,var(--fg) 55%,transparent)"
	fmt.Fprintf(&b, "@media (prefers-color-scheme: dark){html:not(.omarchy):root:not([data-theme=\"light\"]) body:not(.panel) .rt-wires{%s}}\n", wire)
	fmt.Fprintf(&b, "html:not(.omarchy):root[data-theme=\"dark\"] body:not(.panel) .rt-wires{%s}\n", wire)
	if s.Contrast != settings.ContrastNormal {
		more := fmt.Sprintf("%[1]s{--wall-veil:%[2]s;--wall-hover:var(--pill);--wall-hover-ring:none;--wall-hover-blur:none;--wall-pop:var(--pop-bg);--wall-ink:var(--pill);--wall-ink-2:var(--pill-hover);--wall-skel:var(--pill);--wall-skel-hi:var(--pill-hover)}\n%[1]s,%[1]s.linux{--wall-bar:var(--wall-card);--wall-bar-blur:none;--wall-glass:var(--wall-card)}\n%[1]s :is(.view,.sidebar .sv-side){--card:var(--wall-card);--card-2:var(--wall-card-2);--lit-bg:var(--green-soft)}\n%[1]s.side-nav :is(#nav:not(.hl-on) button[data-view].on,#prefs.on,#nav>.nav-top-hl:not([hidden])){background:var(--wall-card);box-shadow:var(--seg-edge);backdrop-filter:none;-webkit-backdrop-filter:none}\n%[1]s #addSheet .tile:hover:not(.on){background:var(--pill);box-shadow:none;backdrop-filter:none;-webkit-backdrop-filter:none}\n%[1]s .view .row.model.selected{background:var(--sel)}\n", body, wallVeil(min(show, settings.WallpaperShowSelf)))
		if s.Contrast == "" {
			more = "@media (prefers-contrast: more){\n" + more + "}\n"
		}
		b.WriteString(more)
	}
	b.WriteString("}\n")
	return b.String()
}

type rgb [3]float64

func parseHex(s string) (rgb, bool) {
	if len(s) != 7 || s[0] != '#' {
		return rgb{}, false
	}
	n, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return rgb{}, false
	}
	return rgb{float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n & 255)}, true
}

func (c rgb) hex() string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2])))
}

// mix is c moved p of the way to o.
func (c rgb) mix(o rgb, p float64) rgb {
	return rgb{c[0] + (o[0]-c[0])*p, c[1] + (o[1]-c[1])*p, c[2] + (o[2]-c[2])*p}
}

// luminance is WCAG's relative luminance.
func (c rgb) luminance() float64 {
	ch := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c[0]) + 0.7152*ch(c[1]) + 0.0722*ch(c[2])
}

// contrast is WCAG's contrast ratio of a and b.
func contrast(a, b rgb) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

var (
	white = rgb{255, 255, 255}
	black = rgb{0, 0, 0}
	// the themes' backgrounds (app.css --bg and --card), what the accent
	// is read against as text
	lightBg   = rgb{0xf4, 0xf4, 0xf6}
	darkBg    = rgb{0x1a, 0x1a, 0x1e}
	darkCard  = rgb{0x23, 0x23, 0x27}
	accentInk = 4.5 // WCAG AA for text: the accent is a link's colour too
	// the surfaces a chosen option's text sits on (--mark): the light
	// theme's darkest, a tab's --pill-hover, and the dark theme's lightest,
	// the header switch's thumb (--seg-thumb over --seg-track)
	lightPick = rgb{0xe9, 0xe9, 0xee}
	darkPick  = rgb{0x4c, 0x4c, 0x52}
	// the dark theme's chosen thumb before it is tinted (--mark-fill): the
	// header switch's thumb as it reads over the page
	darkFill = rgb{0x3a, 0x3a, 0x3f}
)

// accentOn is c, darkened (light theme) or lightened (dark theme) just
// enough to read as text on that theme's background and cards, grey or
// tinted with c.
func accentOn(c rgb, dark bool) rgb {
	if dark {
		return inkOn(lifted(c, true), white, darkCard, ground(darkCard, c, true), ground(darkBg, c, true))
	}
	return inkOn(lifted(c, false), black, lightBg, ground(lightBg, c, false))
}

// inkOn is c moved toward toward just enough to read as text on each of
// against.
func inkOn(c, toward rgb, against ...rgb) rgb {
	reads := func(o rgb) bool {
		for _, bg := range against {
			if contrast(o, bg) < accentInk {
				return false
			}
		}
		return true
	}
	out := c
	for p := 0.0; p <= 1 && !reads(out); p += 0.02 {
		out = c.mix(toward, p)
	}
	return out
}

// accentVars are the theme's --accent, its soft fill, the text on it, the
// selection, --mark and --mark-fill, from c. --mark is the ink of what is
// chosen (the open page's sidebar icon, a switch's or tab's chosen
// option), magpie's own text colour without an accent of the user's, as a
// Mac's Graphite: without it a colour picked showed nowhere on Settings,
// nor on most pages (CHENGJIAHEGOXIS on X, 「选中任意强调色没反应」).
// --mark-fill is the ground under it, a segmented control's thumb or a
// chosen tab's, tinted with the colour: a grey thumb under a coloured word
// still read as grey in the dark theme (「主题深色依然还是灰色」). It is
// unset without an accent, so each keeps its own grey there.
func accentVars(c rgb, dark bool) string {
	a := accentOn(c, dark)
	fg := white
	if contrast(a, rgb{0x14, 0x14, 0x1a}) > contrast(a, white) {
		fg = rgb{0x14, 0x14, 0x1a}
	}
	soft, sel := white.mix(a, 0.09), white.mix(a, 0.11)
	fill := white.mix(a, 0.12)
	mark := inkOn(lifted(c, false), black, lightPick, ground(lightPick, c, false), fill)
	if dark {
		bg := ground(darkBg, c, true)
		soft, sel = bg.mix(a, 0.14), bg.mix(a, 0.2)
		fill = ground(darkFill, c, true).mix(a, 0.26)
		mark = inkOn(lifted(c, true), white, darkPick, ground(darkPick, c, true), fill)
	}
	return fmt.Sprintf("--accent:%s;--accent-soft:%s;--accent-fg:%s;--sel:%s;--mark:%s;--mark-fill:%s", a.hex(), soft.hex(), fg.hex(), sel.hex(), mark.hex(), fill.hex())
}

// surface is one of a theme's grounds, as app.css draws it without an
// accent: its token and colour.
type surface struct {
	name string
	base rgb
}

// The themes' grounds (app.css :root and its dark blocks, and body.panel's
// own in each theme). The light theme's cards stay white, as on a Mac.
var (
	lightSurfaces = []surface{{"--bg", lightBg}, {"--card-2", rgb{0xf9, 0xf9, 0xfb}}, {"--pill", rgb{0xf1, 0xf1, 0xf4}}, {"--pill-hover", lightPick}, {"--seg-track", rgb{0xe6, 0xe6, 0xeb}}, {"--line", rgb{0xe3, 0xe3, 0xe8}}, {"--line-2", rgb{0xec, 0xec, 0xf0}}}
	darkSurfaces  = []surface{{"--bg", darkBg}, {"--card", darkCard}, {"--card-2", rgb{0x1f, 0x1f, 0x23}}, {"--pill", rgb{0x2d, 0x2d, 0x33}}, {"--pill-hover", rgb{0x36, 0x36, 0x3d}}, {"--line", rgb{0x33, 0x33, 0x39}}, {"--line-2", rgb{0x2c, 0x2c, 0x32}}}
	// darkKept are the tokens the light rule tints that the dark theme
	// draws translucent, so they take the tinted page's hue as they are:
	// the dark rules set them back to app.css's own. The light rule is on
	// :root in both themes, and a token it sets that the dark rules don't
	// is the light one's in the dark theme too (CNYellowMaster on X: with
	// an accent picked, Sessions' agent tabs sat on a pale grey strip in
	// the dark theme). TestDarkRulesSetEveryLightToken holds the two lists
	// together.
	darkKept = []kept{{"--seg-track", "rgba(255, 255, 255, .035)"}}
	// --pop-bg, a menu's ground, is translucent: rgba(38, 38, 43, .96)
	darkPop            = rgb{38, 38, 43}
	lightPanelSurfaces = []surface{{"--bg", rgb{0xf2, 0xf2, 0xf5}}, {"--card-2", rgb{0xf8, 0xf8, 0xfa}}, {"--pill-hover", rgb{0xf4, 0xf4, 0xf7}}, {"--skel", rgb{0xee, 0xee, 0xf2}}, {"--skel-hi", rgb{0xe2, 0xe2, 0xe8}}}
	darkPanelSurfaces  = []surface{{"--bg", rgb{0x1b, 0x1c, 0x20}}, {"--card", rgb{0x25, 0x26, 0x2c}}, {"--card-2", rgb{0x21, 0x22, 0x27}}, {"--pill", rgb{0x2e, 0x2f, 0x36}}, {"--pill-hover", rgb{0x38, 0x39, 0x42}}}
	// how much of the colour's hue the grounds take: enough that the dark
	// theme reads as the colour's, not grey (CHENGJIAHEGOXIS on X, 「目前我
	// 个人感觉深色比较灰」), and only a breath of it on the light theme
	lightTint = 0.05
	darkTint  = 0.08
)

// tint is base with k of c's hue added: c less its own grey, so the ground
// keeps its lightness (text on it reads as before) and a grey pick leaves
// it as it was.
func tint(base, c rgb, k float64) rgb {
	g := (c[0] + c[1] + c[2]) / 3
	var out rgb
	for i := range out {
		out[i] = min(255, max(0, base[i]+(c[i]-g)*k))
	}
	return out
}

// depth is how far past the dark theme's background c is toward black,
// 0 for a colour as light as it or lighter, 1 for black, where lifted
// starts its ink (CHENGJIAHEGOXIS on X: black's ink was Graphite's grey,
// 「尤其是黑色始终一直是灰色」). On the light theme, the same for a pick
// lighter than its background, toward white. The dark grounds go down by
// darkness, which reads a colour's lightness as the eye does.
func depth(c rgb, dark bool) float64 {
	g := (c[0] + c[1] + c[2]) / 3
	if dark {
		ref := (darkBg[0] + darkBg[1] + darkBg[2]) / 3
		return max(0, ref-g) / ref
	}
	ref := (lightBg[0] + lightBg[1] + lightBg[2]) / 3
	return max(0, g-ref) / (255 - ref)
}

// lightness is c's OKLab lightness, 0 for black and 1 for white: how
// light a colour looks, whatever its hue. A deep navy's mean channel is
// as high as the dark theme's grey, but it looks far darker than it.
func lightness(c rgb) float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c[0]), lin(c[1]), lin(c[2])
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s
}

// darkLight is the lightness under which a pick is a dark colour, one
// the dark theme's grounds go down toward: Graphite (#52525b) and every
// preset are lighter, a deep navy or a near black are darker.
const darkLight = 0.4

// darkness is how far c is toward black past darkLight: 0 for Graphite
// or any lighter colour, 1 for black (CHENGJIAHEGOXIS on X: the darkest
// navy of the system's picker drew the same grey page as Graphite, 「感觉
// 是有浅灰存在，所以导致深变浅」).
func darkness(c rgb) float64 {
	return max(0, darkLight-lightness(c)) / darkLight
}

// ground is one of the theme's grounds once c is picked: tinted with c's
// hue, and, on the dark theme, as much darker as c is a dark colour
// (darkness), so black draws a black page with its cards, menus and
// lines the same steps above it, and a deep navy a near-black navy one.
// As it goes down the ground loses app.css's own cool grey, so black's
// page is #000000, Chrome's and the system's black, not a blue-black
// (「纯黑……感觉色对不上」), and the pick's hue counts for more, so a dark
// colour's page is that colour's and not grey. The light theme's grounds
// keep their lightness: a white pick there would melt its white cards
// into the page.
func ground(base, c rgb, dark bool) rgb {
	if !dark {
		return tint(base, c, lightTint)
	}
	d := darkness(c)
	mean := (base[0] + base[1] + base[2]) / 3
	out := tint(base.mix(rgb{mean, mean, mean}, d), c, darkTint+d*0.25)
	step := d * (darkBg[0] + darkBg[1] + darkBg[2]) / 3
	for i := range out {
		out[i] = max(0, out[i]-step)
	}
	return out
}

// lifted is where c's ink starts on a theme: c itself, or, for a pick
// past the theme's background (black on the dark theme, white on the
// light one), most of the way to the other end, so black reads as the
// dark theme's light ink and not as a grey that is Graphite's (and white
// as the light theme's dark ink). A colour that reads as it is starts
// as it is.
func lifted(c rgb, dark bool) rgb {
	if dark {
		return c.mix(white, 0.88*depth(c, true))
	}
	return c.mix(black, 0.88*depth(c, false))
}

// tintVars are surfaces as ground draws them, the theme's grounds once
// the user picked a colour of their own. Without one each keeps app.css's
// grey.
func tintVars(c rgb, surfaces []surface, dark bool) string {
	parts := make([]string, 0, len(surfaces))
	for _, s := range surfaces {
		parts = append(parts, s.name+":"+ground(s.base, c, dark).hex())
	}
	return strings.Join(parts, ";")
}

// kept is a token a theme's rule sets as app.css draws it, untinted.
type kept struct{ name, value string }

// keptVars are ks as app.css draws them.
func keptVars(ks []kept) string {
	parts := make([]string, 0, len(ks))
	for _, k := range ks {
		parts = append(parts, k.name+":"+k.value)
	}
	return strings.Join(parts, ";")
}

// popVar is the dark theme's menu ground, tinted as its other grounds are.
func popVar(c rgb) string {
	p := ground(darkPop, c, true)
	return fmt.Sprintf("--pop-bg:rgba(%d,%d,%d,.96)", int(math.Round(p[0])), int(math.Round(p[1])), int(math.Round(p[2])))
}

var wallpaperMu sync.Mutex

// wallpaperExts are the file extensions read when picking a random picture
// from WallpaperDir. Every candidate is still content-sniffed before it is
// taken, so non-image files (including disguised ones) are always ignored.
var wallpaperExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
}

// appearanceRoutes serve the look's stylesheet and the wallpaper, and take
// a picture or local folder chosen or removed.
func appearanceRoutes(mux *http.ServeMux, w Windows) {
	mux.HandleFunc("GET /api/appearance/css", func(rw http.ResponseWriter, r *http.Request) {
		s := settings.Load()
		writeJSON(rw, map[string]any{"css": lookCSS(s), "key": lookKey(s), "mark": markOf(s)})
	})
	mux.HandleFunc("GET /api/appearance/wallpaper", func(rw http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(settings.WallpaperPath())
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		ct, err := wallpaperType(b)
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", ct)
		rw.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // its address changes with it (?v=)
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Write(b)
	})
	// the picture comes as base64 in JSON, as the app's web view drops a
	// File sent as the body; {"remove": true} takes it away,
	// {"off": true/false} hides or restores it while keeping the picture
	// and folder, {"show": 24} sets how much of it shows (WallpaperShow),
	// {"chooseFolder": true} opens the system picker for a local folder, and
	// {"dir": "/path"} sets a local folder directly (used by web/Docker).
	mux.HandleFunc("POST /api/appearance/wallpaper", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Data         []byte `json:"data"`
			Remove       bool   `json:"remove"`
			Off          *bool  `json:"off"`
			Show         *int   `json:"show"`
			Dir          string `json:"dir"`
			ChooseFolder bool   `json:"chooseFolder"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, maxWallpaper*4/3+64<<10)).Decode(&in); err != nil {
			fail(rw, fmt.Errorf("a background image is a PNG, JPEG, GIF or WebP picture of %d MB at most", maxWallpaper>>20))
			return
		}
		if in.Off != nil {
			if err := setWallpaperOff(*in.Off); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, settingsState())
			return
		}
		if in.Show != nil {
			if err := setWallpaperShow(*in.Show); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, settingsState())
			return
		}
		if in.ChooseFolder {
			if w == nil {
				fail(rw, errors.New("in the browser magpie can't show a folder picker: type the folder's path"))
				return
			}
			dir, err := w.ChooseFolder("Choose a background image folder")
			if err != nil {
				fail(rw, err)
				return
			}
			if dir != "" {
				if err := setWallpaperDir(dir); err != nil {
					fail(rw, err)
					return
				}
			}
			writeJSON(rw, settingsState())
			return
		}
		if in.Dir != "" {
			if err := setWallpaperDir(in.Dir); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, settingsState())
			return
		}
		if err := setWallpaper(in.Data, in.Remove); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
}

// setWallpaperOff hides or re-enables the saved background image while keeping
// the image file, WallpaperDir, and WallpaperShow intact (chen on Discord).
func setWallpaperOff(off bool) error {
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if s.Wallpaper == 0 {
		return nil
	}
	s.WallpaperOff = off
	return settings.Save(s)
}

// setWallpaperShow saves how much of the picture shows, in percent;
// magpie's own is saved as unset, so it follows magpie's.
func setWallpaperShow(show int) error {
	if show < settings.WallpaperShowMin || show > settings.WallpaperShowMax {
		return fmt.Errorf("how much the background image shows is %d%% to %d%%, not %d%%", settings.WallpaperShowMin, settings.WallpaperShowMax, show)
	}
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if show == settings.WallpaperShowSelf {
		show = 0
	}
	s.WallpaperShow = show
	return settings.Save(s)
}

// setWallpaper saves b as the picture behind the pages, or removes it.
func setWallpaper(b []byte, remove bool) error {
	if !remove {
		if _, err := wallpaperType(b); err != nil {
			return err
		}
	}
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if remove {
		s.Wallpaper = 0
		s.WallpaperDir = ""
		s.WallpaperFile = ""
		s.WallpaperOff = false
		if err := settings.Save(s); err != nil {
			return err
		}
		if err := os.Remove(settings.WallpaperPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(settings.WallpaperPath(), b); err != nil {
		return err
	}
	// a single chosen image replaces any folder source and turns display back on
	s.WallpaperDir = ""
	s.WallpaperFile = ""
	s.WallpaperOff = false
	// a new stamp, so the page asks for the new picture, not its cached one
	s.Wallpaper = max(time.Now().UnixMilli(), s.Wallpaper+1)
	return settings.Save(s)
}

func expandWallpaperDir(raw string) (string, error) {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		return "", errors.New("enter a folder path")
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", errors.New("cannot resolve home folder")
		}
		if dir == "~" {
			dir = home
		} else {
			dir = filepath.Join(home, dir[2:])
		}
	}
	return filepath.Clean(dir), nil
}

// wallpaperDirImages lists regular PNG, JPEG, GIF and WebP files directly in
// dir whose size fits maxWallpaper and whose leading bytes sniff as a
// supported image type. Non-image files are filtered out.
func wallpaperDirImages(dir string) ([]string, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, errors.New("that path isn't a folder")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	var hdr [512]byte
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if !wallpaperExts[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		full := filepath.Join(dir, name)
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxWallpaper {
			continue
		}
		f, err := os.Open(full)
		if err != nil {
			continue
		}
		n, _ := io.ReadFull(f, hdr[:])
		_ = f.Close()
		if n <= 0 {
			continue
		}
		if _, err := wallpaperType(hdr[:n]); err != nil {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, errors.New("no PNG, JPEG, GIF or WebP images found in that folder")
	}
	return names, nil
}

// readRandomWallpaper picks a valid image from names in dir at random,
// avoiding avoid when more than one image is available.
func readRandomWallpaper(dir string, names []string, avoid string) (string, []byte, error) {
	cands := make([]string, 0, len(names))
	for _, n := range names {
		if len(names) > 1 && avoid != "" && n == avoid {
			continue
		}
		cands = append(cands, n)
	}
	if len(cands) == 0 {
		cands = append(cands, names...)
	}
	for len(cands) > 0 {
		idx := 0
		if len(cands) > 1 {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(cands))))
			if err == nil {
				idx = int(n.Int64())
			}
		}
		picked := cands[idx]
		cands[idx] = cands[len(cands)-1]
		cands = cands[:len(cands)-1]

		f, err := os.Open(filepath.Join(dir, picked))
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxWallpaper+1))
		_ = f.Close()
		if err != nil {
			continue
		}
		if _, err := wallpaperType(b); err != nil {
			continue
		}
		return picked, b, nil
	}
	return "", nil, errors.New("no PNG, JPEG, GIF or WebP images found in that folder")
}

// setWallpaperDir validates raw as a folder containing supported images,
// immediately picks one at random as the background, and saves the folder so
// future opens pick a new image from it.
func setWallpaperDir(raw string) error {
	dir, err := expandWallpaperDir(raw)
	if err != nil {
		return err
	}
	names, err := wallpaperDirImages(dir)
	if err != nil {
		return err
	}
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	avoid := ""
	if s.WallpaperDir == dir {
		avoid = s.WallpaperFile
	}
	picked, b, err := readRandomWallpaper(dir, names, avoid)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(settings.WallpaperPath(), b); err != nil {
		return err
	}
	s.WallpaperDir = dir
	s.WallpaperFile = picked
	s.WallpaperOff = false
	s.Wallpaper = max(time.Now().UnixMilli(), s.Wallpaper+1)
	return settings.Save(s)
}

// rotateWallpaperDir picks a fresh image from WallpaperDir when configured,
// leaving any previous cached wallpaper untouched if the folder is missing or
// currently empty.
func rotateWallpaperDir() {
	wallpaperMu.Lock()
	defer wallpaperMu.Unlock()
	s, err := settings.LoadChecked()
	if err != nil || s.WallpaperDir == "" || s.WallpaperOff {
		return
	}
	names, err := wallpaperDirImages(s.WallpaperDir)
	if err != nil {
		return
	}
	picked, b, err := readRandomWallpaper(s.WallpaperDir, names, s.WallpaperFile)
	if err != nil {
		return
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return
	}
	if err := edit.WriteAtomic(settings.WallpaperPath(), b); err != nil {
		return
	}
	s.WallpaperFile = picked
	s.Wallpaper = max(time.Now().UnixMilli(), s.Wallpaper+1)
	_ = settings.Save(s)
}
