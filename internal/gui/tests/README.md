# Theme switch in one frame

`theme-one-frame.test.cjs` checks that a change of theme reaches every
region in the same frame (chen on Discord: the top bar and the sidebar
around Settings' own pages came tenths of a second after the rest). On
Settings › General with the sidebar shown, light to dark and back, then
the system's appearance changing under "System", every shown element has
its final background, text and border colour in the first frame that
changed (Chromium gets one more for a system change: it can draw a frame
of it before the page is told); the sidebar, the top bar and Settings'
head are among what changed, and a hover's own transition is still there
after. Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to see it
fail, `BROWSER` narrows a run.

`theme-fade.test.cjs` checks that a change of theme fades the old look
into the new as one picture (chen on Discord: a hard flip). A theme picked
on Settings starts one view transition whose old and new pictures fade
over 300ms on cubic-bezier(.23, 1, .32, 1), with every element's own
transitions held off (`html.theming`) the whole time, Reduce motion
included. The system's appearance changing under "System" fades too, and
the old look is never drawn again after the new one (Chromium can draw the
system's change before it tells the page; that change shows at once). The
Linux app starts no view transition and has the theme in the click's own
task; the Mac panel's tint is asked to fade over the same 300ms, and
Windows' title bar takes the new theme within a second. At 1000px and
420px, in Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to
see it fail, `BROWSER` narrows a run.

# A page switch styles the page once

`models-switch-restyle.test.cjs` checks that switching between the
sidebar's pages (My models' Providers, Routing, Routing groups and
Gateway, and the groups above and below it) writes nothing on `<html>`'s
style (jimlee0824v2 on X: switching there stuttered, the Library's
sub-rows didn't). The title bar's room was a custom property on the root, moved
by each page's title width, so the whole open page was styled a second
time on every switch; it is on the breadcrumb and the heads that read it
now, and Settings' tabs up in the title bar still start where it says. A
write on `<html>` with no plugin page open reads no computed style of it
(`pushTheme` in pluginpages.js). The open page's shape goes to the row
picked as one animation of its own, not a style write each frame
(navglide.js), and rests on its row. Counted, not timed. In every language at
1100px and 420px (the sidebar opened by its button), Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS`
and `WIDTHS` narrow a run.

# context-mode and old Node.js

`library-ctxmode-node.test.cjs` checks what context-mode's tab says about
Node.js (999gml269557 on X: several installed, and only "too old" said).
With none new enough, the ones that are here are named with where they are
and nothing can be switched on; with one that is, only an agent that runs
context-mode on the terminal's own old one (Pi) says so, and it can be
switched off but not on. In five languages at 980px and 380px, Chromium and
WebKit; `MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`
narrows a run.

# Dropdown browser regression

`library-bring-in-pinned.test.cjs` checks that Bring in stays at the foot
of the agents menu, in sight, however many agents it lists (try2relax_top on
X: with many agents the Library's Bring in was below the menu's fold). With
16 agents and 40 found servers, the MCP row's Bring in, the Select bar's
and a skill's open a menu that scrolls; Bring in is seen (by
`elementFromPoint`) with the ticks scrolled to the top, middle and end, the
last agent sits above it, and the focus stepped down with the arrow keys
never goes under it. Both paths still bring the server in. In all five
languages at 1100px and 420px on Chromium and WebKit; `MAGPIE_ASSETS`
selects older assets to see it fail, `BROWSER`, `LANGS`, `WIDTHS` and
`THEME` narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each.

`library-found-tag.test.cjs` checks a row under "In your agents" whose
server or skill differs in many agents (Hank on Discord: the tag named
every agent and pushed Bring in out of the row). Its tag names two agents
and counts the rest, its title names them all, a tag naming one or three
reads as before, and at 980, 700, 560 and 420px the name stays whole and
Bring in and the trash are inside the row with nothing over them, with no
sideways scroll. MCP and Skills, every language, Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS`
and `WIDTHS` narrow a run.

`library-mcp-tool-defaults.test.cjs` checks a tool's default arguments
(rigentei on X), folded beside the tool's name in a server's tool list.
Folded it names those set, never a value, and one that isn't filled in is
amber. Opened, each argument of the tool's schema has a field, or the app's
menu where it takes a few values; a field saves when it is left, one
request for one argument, Escape puts it back, and a page drawn anew under
the typing sends nothing half-typed. The tool's own default is the field's
hint and said to be that, and a tool with nothing set has its chevron
without the pointer over it. A default the tool no longer has, or of the
wrong type, says so where it is edited, a save refused keeps the text, and
the agents connected to the server directly are named. Every
language at 980px and 420px, Chromium and WebKit; `MAGPIE_ASSETS` selects
older assets to see it fail, `BROWSER` and `LANGS` narrow a run, and
`SHOTS` names a folder for pictures in both themes.

`library-mcp-health-late.test.cjs` checks that a server shown as not
working is asked about again (李飞 on Discord: a local server another app
starts after magpie stayed "connection refused" until a restart). While
the MCP tab is open the page asks every 20s for the failed one alone, not
fresh, and the row keeps what it shows meanwhile, never "checking…";
coming back to the page or its MCP tab asks it fresh; once the server is
up the row shows its tools, and a working server isn't asked again. In
English and Chinese at 980px and 420px on Chromium and WebKit, with
Playwright's clock; `MAGPIE_ASSETS` selects older assets to see it fail,
`BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`group-head-sticky.test.cjs` checks that an open routing group's heading
stays in the window and folds the group from there (chen on Discord).
Scrolled down a long editor, the heading is held at the window's top,
under the held toolbar in a narrow window, with nothing over it and no
row showing above it, and Save stays at the foot; at the group's end the
heading goes up with it. Clicked where it is held it folds the group and
the row comes to where the heading was, with and without motion; with a
change it stays open and says to Save or Cancel. In place the heading is
laid out as before, and the editor's ring has the list's corners in the
middle of the list too. Desktop and web at 1100px and 420px, in all five
languages, on Chromium and WebKit; `MAGPIE_ASSETS` selects older assets
to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`group-head-flush.test.cjs` checks that a held routing group heading
meets the edge it is held at with no gap (chen on Discord: rows showed in
a strip between the stuck title and the top bar). Scrolled 6px and 200px
past where the heading is first held, the ground drawn behind it starts
at the view's top edge, the top bar's foot, beside the sidebar, and at the
foot of the held toolbar's frost in a narrow window, within half a pixel;
just under that edge the heading is hit across its width, not a row.
Desktop and web at 1280, 1100, 900, 700 and 420px, Chinese and English,
on Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to see it
fail (red at 3.0px beside the sidebar), `BROWSER`, `LANGS` and `WIDTHS`
narrow a run.

`group-off-fold.test.cjs` checks that the user's routing groups switched off
fold under one line, "Switched off" with how many, after their ones on and
before the found ones (zoomq on X, #11386: a dozen of 40 stood among the
ones in use). Folded at first and then as left; a filter, Select and an open
editor hold it open; the finder and a request's group open it (a found
group's line too), not kept. A group switched keeps its place until the page
is left, one alone folds, and with none on there is no line. Folding and
switching post no order, and a move posts every group's saved one. In six
languages on Chromium and WebKit, to 420px; `MAGPIE_ASSETS`, `BROWSER` and
`LANGS` as below.

`group-switch-stays.test.cjs` checks that a routing group's switch leaves
the page where it was (Jiabubu on Discord: the group went to the ones off
further down and the page followed it). Scrolled to a group among 26, its
switch clicked off and on again stays at its place under the pointer and
nothing scrolls. Picking (Select), a group switched off keeps its words,
greys its logos and says it is off, one with no member ready is dimmed and
says so, as on their cards, and a narrow list keeps the words by the
logos. All five languages at 1100px and 420px on Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS` and
`WIDTHS` narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each.

`routing-quotas-in-sight.test.cjs` checks that Routing's allowances stay
current while it is in sight (JNDliuliuM on X: they stood as first read
until a card was refreshed by hand on Providers). A minute after the last
read the page reads them again and the account's tooltip shows the new
window; out of sight nothing is read for minutes, and coming back reads
at once, once; Agents reads none, Providers reads as Routing does; every
read is unasked. All five languages at 1100px and 420px on Chromium and
WebKit, with Playwright's clock; `MAGPIE_ASSETS` selects older assets to
see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`routing-list-containment.test.cjs` checks Routing's requests and accounts
have a layout boundary without paint clipping (#9157), and compares every
box and the page's scroll range with that boundary disabled. Both stacked
and side-by-side layouts still reach and stay at their foot (#1249), in
all five languages on Chromium and WebKit. `MAGPIE_ASSETS` selects older
assets to see the regression fail; `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`routing-bottom-still.test.cjs` checks that Routing, scrolled to its end
and left there while requests come and stop, doesn't jump (Jiabubu on
Discord): in every frame the view's scrollTop never goes back and what is
above the lists never shrinks, and once requests stop the page doesn't
move. It also folds the live routing away from Routing's head and reloads:
the fold is kept and the requests go on filling, and unfolding shows the
accounts again. Scroll in English and Chinese at 1280px and 560px, the fold
in every language at 1280px and 420px, on Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER` narrows a
run.

`routing-accounts-wide.test.cjs` checks that Routing's "Accounts and keys"
is not forced into a narrow side column on a wide window (#9175): the
accounts take a third of a wide page, the requests keep their one-line
width and the model that answered whole, no metric is cut, and a narrower
window still puts the accounts under the requests across the page's width.
In English and Chinese on Chromium and WebKit; `MAGPIE_ASSETS` selects
older assets to see the regression fail, `BROWSER` and `LANGS` narrow a run.

`routing-hint-in-window.test.cjs` checks the card that says what a routing
does (LShayc1owN on X: in Chinese it was drawn over the routings it was
about, and ran out of the window). Pointing at each routing in a provider
editor's Routing and on Routing's row for an account pool: the card says
that routing's words whole, stays inside the window and covers none of the
picker's options; with no room for it over or under the whole picker (many
lines, long words), at least not the one pointed at. At 1100x800, 760x420 and
420x640, and at 150% text size (a picker of three lines) at 640x1000,
640x700 and 480x700, in every language on Chromium and WebKit, dark theme.
`MAGPIE_ASSETS` selects older assets to see it fail; `BROWSER`, `LANGS` and
`SIZES` narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each
failure.

`usage-range-pins.test.cjs` checks that the Usage page's Custom spans can be
tabs (iXerol on X: why are This month and Last month only presets under
Custom?). The pin at the end of the Custom menu's spans, or a right-click
on the strip, opens the app's menu of spans to show as tabs; a ticked span
sits before All, is kept in localStorage, and asks for its days when the
page reads them: with the clock on the month's last day at 23:50, a
refresh after midnight asks for the new month, and the page opened again
days later asks for that month so far. With none ticked the strip is as
before. In all five languages at 1100px and 390px on Chromium and WebKit,
with the browser in the run's own zone (run it under a few `TZ`s);
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS` and
`WIDTHS` narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each.

`group-context-off.test.cjs` checks that a routing group's Context window
hint counts the models the gateway sends to (GokoShiki on Discord): with
its 128K member switched off and 256K the smallest one on it says 256,000,
switching the member back on says 128,000, a Manual group counts its pick
alone, and a group inside another counts every model it reaches (its
`windows`), not the one length it is told. A nested group's chips say
whether its window is its smallest or largest model's. In all five
languages at 1100px and 400px on Chromium and WebKit; `MAGPIE_ASSETS`
selects older assets to see it fail.

`provider-model-context.test.cjs` checks the provider editor's exact context
counts in model tooltips, including 128K, 200K, 256K, 300K, 960K and 1M,
in all five languages at 1100px and 420px on Chromium and WebKit (#6635).
`model-context-tooltip.test.cjs` runs the production model-list insertion
without a browser, including unknown windows and existing tooltip text.

`model-settings-sheet.test.cjs` checks that a provider's Model settings
opens in a sheet of its own over its editor (jwaitq on Discord), the editor
inert under it and the focus in it, and that a model chip's right-click has
Model settings…, which opens the sheet on that model alone, with no search
and no field focused. A name typed and left by Done is kept in the draft and sent by
the editor's Save; Escape, Done and a click beside it close the sheet and
not the editor, and an Escape in a field puts back what was typed. In all
five languages at 900px and 420px (reduced motion) on Chromium and WebKit;
`ARTIFACT_DIR` keeps a screenshot of each.

`model-sheet-centred.test.cjs` checks that the sheet stands in the middle
of what the veil covers (the window; the Mac app's begins under its bar),
from the Model settings button and from a model's right-click (jwaitq on
Discord), in the Windows, Linux and Mac apps and a browser, at 1049x997,
897x998 and 420x820. A list taller than the window is as far from its
foot as from its top and scrolls inside; typed in, its top stays while the
search narrows it, and a resized window centres it again. In all five
languages on Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to
see it fail, `ARTIFACT_DIR` keeps Chinese screenshots.

`library-check-grid.test.cjs` opens the Library's MCP editor for servers
the check found something in and checks that its findings span the
editor's grid, each label in the first column with its value beside or
under it (sadosad92698989, Yi_timeL, Norethcy, NT51014991 and aromxLee
on X: the findings sat in the label column and pushed every field over).
Its servers are as `claude mcp add` and `codex mcp add` write them, plus
chrome-devtools with warnings in its code and firecrawl with notes only;
the JSON view, the market's server sheet and its skill sheet too. In all
five languages at 1200px, 960px and 380px on Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `LANGS` and `WIDTHS`
narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each editor.

`media-select-all.test.cjs` checks that a provider editor's Image models
and Video models each have the chat models' Select all / Select none row
(jimlee0824v2 on X: ~35 image models unticked one by one), in the same
classes and computed style. Select none unticks only its own list, Select
all ticks it back, Save writes hiddenDrawers / hiddenVideomakers, a hidden
id the list no longer has stays hidden, and a list of one has no row. In
all five languages at 1000px and 360px on Chromium and WebKit; the API is
faked, and `MAGPIE_ASSETS` selects older assets to see it fail.

`routing-codex-own-quota.test.cjs` draws Routing's Accounts and keys with a
turn on Codex's own sign-in (kdEdw5K1b842289 on X: "what's left not known
yet" while Usage showed the week) and checks the row shows the Usage card's
windows, from a live request and from the day's tallies alone, in all five
languages at 1100px and 420px on Chromium and WebKit. The API is faked;
`MAGPIE_ASSETS` selects older assets to see it fail.

`plugin-page-disclosure.test.cjs` checks a page's same-line disclosure of
hooks and local services alongside API reads, before enabling and after
the real switch request, in all five languages at 980px and 420px on
Chromium and WebKit. It covers hooks, service, both and pure pages, with
and without reads, in the sidebar and replacing a built-in page. All APIs
are fixtures; no plugin host or local service runs.

`plugin-panel-ground.test.cjs` reads the pixels of a plugin's panel in
Settings › Plugins and in a provider's editor: what the panel draws nothing
on is its card's colour (Gray's "Connecting to Gray plugin…" was a grey
block in the white card), a ground the panel sets itself is kept, and a
plugin's page still has the window's ground. All five languages, light and
dark, at 1280px and 420px, on Chromium and WebKit. `MAGPIE_ASSETS` and
`MAGPIE_BRIDGE` select an older window and bridge to see it fail, and
`ARTIFACT_DIR` keeps the screenshots.

`plugin-page-busy.test.cjs` checks the header pill for a plugin page at work
that the reader left (chen on Discord: a chat left mid-answer). The page
says it is busy with the bare `busy` message page-chat sends, or through the
bridge's `magpie.busy`. The pill shows only on other pages, names the page in
the window's language, sits whole in the header, and takes the reader back
on a click. A page at work keeps its frame past the 10 idle minutes, and is
let go once done. German runs with reduced motion: the pill still fades and
its spinner stands still. All five languages, at 1100px and 420px in the
desktop window and 390px in a phone's browser, on Chromium and WebKit, with a
fake clock and API. `MAGPIE_ASSETS` selects older assets to see it fail.

`routing-shared-groups.test.cjs` renders actual Handler trace fixtures for
#7221's four groups, whose Review group shares all its models with earlier
siblings, and a nested rule through Outer → Review → Inner. It checks all
four headings, exactly nine model rows, the chosen shared members' folds,
and nested ancestors at 1100px and 420px in all five languages on Chromium
and WebKit. The APIs are isolated; `ARTIFACT_DIR` retains Chinese screenshots
from both engines and widths.

`agent-details-ready.test.cjs` holds the first settings read and the lazy
Long conversations module on the main window's Agents → Details path. It
checks a complete first and warm opening without a final height jump in all
five languages, wide and narrow, Chromium and WebKit. It also covers Claude
Code and Grok Build, failed-read retry, a superseding agent click, navigation
away and reduced motion. `MAGPIE_ASSETS` selects older assets for the failing
regression comparison; `ARTIFACT_DIR` retains Chinese desktop screenshots.

`agent-details-no-drift.test.cjs` opens and closes Nowledge Mem's Details
three times (windy on Discord: each click said Mem was switched off outside
magpie). Nothing that writes an agent's config is sent, the row stays
connected through the next drift read, and a switch made in Mem itself is
still told on the one after. The backend's half, the preview never reaching
a running agent, is `TestPreviewLeavesARunningMem` in internal/agent. Every
language, 1180px and 560px, Chromium and WebKit, with Playwright's clock;
`BROWSER` and `LANGS` narrow a run, `MAGPIE_ASSETS` selects older assets.

`modal-backdrop.test.cjs` checks the modal's computed backdrop filter using
the real stylesheet and platform marker: Windows desktop windows and panels
keep the dimming veil without filtering, while browser pages, macOS and Linux
keep the existing effect. Both Chromium and WebKit; no network or live config.

`plugin-gateway.test.cjs` checks gateway-only plugin identification, the existing
JSON options editor and aggregate diagnostics in all five languages on Chromium
and WebKit. It uses local API fixtures, saves options through the real page, and
checks that request hooks have no provider badge. `MAGPIE_GATEWAY_ASSETS` selects
an older asset directory for a failing regression comparison; user settings and
live gateways are never accessed.

`plugin-provider-options.test.cjs` checks the same JSON options editor on a
provider plugin's Installed row (plugins#592: Devin's keep-alive interval and
pings): shown when its package suggests options, starting from them; absent
for a plugin with none and one switched off; Save and a confirmed Clear post
through the real page, in all five languages, at 980px and 420px, on Chromium
and WebKit. The API is faked.

`plugin-row-narrow.test.cjs` renders Plugins › Installed with a row whose
two "Use for …" buttons and Switch off left its words a column one
character wide on a phone (gandli on X, 12-01), and rows with long names and
chips. At 375, 420, 560 and 1100px, in all five languages on Chromium and
WebKit, each row's words keep 150px, its name shows, no button runs past the
row and the row stays a few lines tall; wide, the buttons stay beside the
words. The API is faked; `MAGPIE_ASSETS` selects older assets to see it fail.

`plugin-button-shape.test.cjs` checks that every drawn button on the Plugins
page is the plugin pill (gandli on X, 12-01: an Installed row's Sign in was a
square, and on a phone 44px tall, block beside Update's pill). Discover's
cards, install box and npm registry being changed, and Installed's row to
sign in with an update out, a row asking before a remove and an open options
editor: each filled or ringed button is a pill no taller than 28px, each
place has a filled one, a finger 6px above a pill on a phone reaches it, and
the registry's Save stays on its field's line in zh. At 390px as magpie web
and 1100px, in all five languages on Chromium and WebKit. The API is faked;
`MAGPIE_ASSETS` selects older assets to see it fail.

`settings-proxy-auth.test.cjs` checks a proxy's optional username and
password in Settings, in fields of their own for SOCKS5/SOCKS5h, HTTP,
HTTPS and bare host:port proxies alike, using the real page with isolated
API fixtures. It covers saving and reloading, @ : / % # and spaces in a
password, escaped and non-UTF-8 credentials, a login saved in the address
before loading into the fields, masked addresses/status, clearing
authentication, Tab and Escape, mode switches, and narrow windows in all
five languages on Chromium and WebKit.

`agy-usage-reason.test.cjs` checks that agy-cli's own reasons for no quota
reading this time (sign-in due to be renewed, still reading, too slow, no
agy, too old) are said in the user's words on the account's row, the Usage
card and the tray card, and beside a kept reading's "As of" line, in all five
languages on Chromium and WebKit. The API is faked.

## Plugin page text size on macOS

`plugin-page-zoom.swift` uses the system's WKWebView, the real `app.css`,
and a sandboxed frame on `wails://`. It opens the page, hides it, changes
`pageZoom`, and returns at 125%, 150%, 110% and 100%. It samples the actual
painted right and bottom edges: DOM dimensions alone pass even when those
edges are white. Playwright does not drive this native page-zoom API.
The window stays offscreen, uses a nonpersistent website store, and serves
only test data. Run it with a temporary home for WebKit's caches:

```sh
(
  plugin_test_home=$(mktemp -d)
  trap 'rm -rf "$plugin_test_home"' EXIT
  HOME="$plugin_test_home" CFFIXED_USER_HOME="$plugin_test_home" \
    xcrun swift internal/gui/tests/plugin-page-zoom.swift
)
node --test internal/gui/tests/plugin-page.test.cjs
```

The browser test also checks hidden pages take no room or focus and keep
unsaved state on return, in both engines, all languages, at 1100 and 420px.

## Installed desktop fonts

`fonts.test.cjs` exercises the interface/code font controls with installed
family/style fixtures: independent traits, literal names, search and keyboard
selection, rapid queued saves and rollback, reload, unavailable faces,
discovery failure and refresh, empty collections, platform fallback,
Omarchy precedence, and a browser tab's own choice (kept in the browser,
from the families it draws, never the app's). It checks narrow windows and
no scroll on click in Chromium and WebKit, in English and Chinese.
`ARTIFACT_DIR` retains screenshots; `MAGPIE_FONT_ASSETS` can point to an older
asset directory to verify that the test fails on the missing picker.
`font-cascade.test.cjs` checks that a reset restores the original weights
under bold parents, while explicit component emphasis keeps its distance
from a chosen weight. `font-weight-follows.test.cjs` reads every word Settings
and the sidebar show with no font and with a Bold and an ExtraLight choice,
and holds every stylesheet's weights and families to the chosen fonts.

```sh
node --test internal/gui/tests/fonts.test.cjs internal/gui/tests/font-cascade.test.cjs internal/gui/tests/font-weight-follows.test.cjs internal/gui/tests/win-fonts.test.cjs
go test -v ./internal/fonts
go test -tags nogui ./internal/settings ./internal/gui -run '^TestFont'
```

The native test reads the operating system's actual installed font metadata.
Run `go test -v ./internal/fonts` without `nogui` on each desktop platform.
Browser fixtures never read or write user settings, install fonts or contact
a live gateway.

## Gateway Caller Keys

`key-page.test.cjs` drives the gateway's key page (`/me`,
`internal/gateway/keypage.html`, under the gateway's CSP) at 390px in
Chromium and WebKit and every language: a wrong key is told so in the
page's language and shows nothing; the right one shows its limit, its
usage and most used model, picks that model, and gives Claude Code, Codex,
OpenAI-compatible and curl setup at the address the page was opened at,
with a placeholder until "Put my key in the setup" is ticked. Claude
Code's setup names the pick as ANTHROPIC_MODEL alone and each tier's
model as the gateway's `tiers` says, leaving out a tier with none. A reload
keeps the key in the tab, Forget takes it away, and no request carries the
key in its address. A read-only key gets no setup. Gateway → Gateway keys
shows the page's address (the LAN one, or `MAGPIE_PUBLIC_URL`) with a
Copy, translated, and nothing with no key.

`gateway-keys-empty.test.cjs` checks the Gateway page with no gateway key
yet, as magpie web on a 390px phone: "No gateway keys yet" sits inside the
list's card, inset from its edges, in the muted colour and size of Recent
calls' empty line, in Chromium and WebKit, light and dark, and every
language. A list that can't be read says why in the same card, still there
after the page is drawn again; a list read before stays when a later read
fails, and the error goes to the status line.

`gateway-caller-keys.test.cjs` checks the named caller-key list on the
Gateway page, including creation, copying, renaming, disabling, enabling,
rotation and deletion. It verifies key-level usage overview, request filtering and
CSV export in Chinese and English on Chromium and WebKit. The fixtures do
not access local credentials. Gateway keys appear only while sharing is on, with one create entry point
and confirmation before rotation/removal (Cancel and Escape send no mutation).
Creation, renaming and confirmation focus their controls without scrolling.
Gateway is the only key-management page;
Settings controls sharing and shows addresses. The test checks that toggling
sharing retains the key, and that a removed default key is recreated as
Magpie and appears in Gateway without a reload.

`gateway-connect-keys.test.cjs` selects loopback and LAN addresses and enabled
caller keys for Shell, curl, Python and Node examples across all four APIs.
It checks rotation, disabling, removal, stale list responses, empty states,
literal custom names and narrow layouts in Chinese and English on both engines.
Sharing off keeps the original API-key field and hides the gateway-key picker;
sharing on names the arbitrary local option separately from the Magpie key.

`connect-address-kept.test.cjs` checks that the address and gateway key
picked in Connect, and the address picked under Share on local network, are
kept across a reload (a restart or an update opens the page again; coeo91 on
Discord). With no local network address yet, this computer's is shown, and
the pick comes back once the address does. It runs on both engines, at 1100
and 420 wide, in every language.

`connect-model-pick.test.cjs` checks that Connect's Model is picked right in
the example (aiandcloud on X), in the one model picker: a routing group or a
model, the snippet following at once with the list below folded away, the
pick kept across a reload and lit in the list once unfolded. System One's
snippets pick among the decision models alone. No click moves the page. It
runs on both engines, at 1100 and 420 wide, in every language.

`gateway-takeover.test.cjs` checks the Gateway card's button: with an older
magpie serving the gateway it reads "Quit magpie {v} and take over" and posts
`/api/gateway/take-over`; once this magpie serves it is "Restart gateway" and
posts `/api/gateway/restart`; a magpie of the same version gets no button. A
refusal (a program that isn't magpie on the port) is said under it with the
program's path and pid; a container's forwarder on the port (OrbStack
Helper) is said as a container to stop, with `docker stop`, and in dark mode
the button is bordered so it reads as one. No click scrolls, nothing has a
left border, in Chinese and English.

`gateway-key-limit.test.cjs` checks a gateway key's own limit (#585): each
limited key's badge and line (used, limit, left, reset, requests in flight,
calls without a price), a spent key's "refused until", and the limit editor
under a key's row. Window, tokens, cost and cache reads are staged, marked
unsaved and sent only by Save; Cancel drops them, a bad amount disables Save,
and No limit + Save sends `null`. No click scrolls the page, nothing has a
left border, and the open editor fits a 560px window, in Chinese and English.

`gateway-key-models.test.cjs` checks the models a gateway key may use
(#882): the badge on each key's row ("All models", or how many), the app's
own menu (no native select) that stays inside a short window, picks sent
only when it closes, and "All models" taking the restriction off. No click
scrolls the page, nothing has a left border, and the row fits a 560px
window, in Chinese and English.

`gateway-key-media-group.test.cjs` checks that a routing group of image
models only can be picked for a key (ati121 on GitHub, #10926): searched
for in the key's models menu, the group's row is whole and uncovered,
before every model, and picking it sends `group/illustration` alone. That
the server lists such a group is `TestCallerKeyModelsOfferMediaOnlyGroups`'s.
Every language at 980px and 420px on Chromium and WebKit; `BROWSER`,
`LANGS` and `WIDTHS` narrow a run.

`gateway-key-unticked-fold.test.cjs` checks that a key's models menu folds
away the models unticked in their provider's editor (ati121 on GitHub,
#10932): each provider with such models ends in one Show all row with
their count, which shows them in place; a search finds them while folded,
a model the key already has stays in sight, and a limit's Models menu
folds them the same way. That the server marks them is
`TestCallerKeyModelsMarkUnticked`'s. Every language at 980px and 420px on
Chromium and WebKit; `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`api-key-usage.test.cjs` exercises the existing provider key list: adding,
enabling and disabling, choosing the first key, renaming and removing.
The Usage page's Gateway key rows, request filter and CSV exports identify
client keys, not those provider credentials. A client using different
upstream keys stays grouped together; renaming an upstream key does not
rename the client. It also checks historical records, Chinese and English,
and the narrow window in Chromium and WebKit.
The API fixtures use test keys and never read local user configuration.
The existing `usage-ledger.test.cjs` also checks request-route and caller-key
filters together, CSV export, and restoring the previous caller filter when
the request filter is cleared. A caller absent from the period's options clears
the filter and reloads the unfiltered rows from the first page.

`api-key-theme.test.cjs` checks Gateway's enabled and disabled keys, creation
and renaming inputs, rotation and key picker, plus Settings' LAN address
controls against the global palette.
Light and Dark override the OS; System follows live OS palette changes.
The settings theme picker is also switched and reloaded in Chromium and
WebKit. No separate colours are defined for gateway keys.

```sh
node --test --test-concurrency=1 internal/gui/tests/gateway-caller-keys.test.cjs internal/gui/tests/gateway-connect-keys.test.cjs internal/gui/tests/gateway-key-limit.test.cjs internal/gui/tests/gateway-key-models.test.cjs internal/gui/tests/api-key-usage.test.cjs internal/gui/tests/api-key-theme.test.cjs
```

## Other Browser Regressions

`artifact-install.test.cjs` checks navigation preload with the real
artifact service worker and a loopback server that records request headers.
In Chromium a viewer reload and a live iframe refresh each use their preload
once (#8060), a failed frame stays a failed navigation, and only the app's
window gets the offline page. A run of the worker with no navigation preload
checks that it leaves every navigation to the browser.

`site-import-gmicloud.test.cjs` selects GMI Cloud in the site's English,
Chinese and Japanese link builders, then clicks through to the real import
preview in Chromium and WebKit at wide and narrow widths. It checks the
preset, key and models handed to magpie, its name and loaded icon, and that
the key is not displayed. Only the landing page's automatic external-app
handoff is suppressed; every resource comes from local site files.

`artifacts-page.test.cjs` checks Work › Artifacts (docs/subsystems/artifacts.md):
its button after Library's and gone with the Library off, a row per
artifact newest first naming the agent and, with more than one, its
versions; a click opens the newest, the menu copies its link, opens an
earlier version from the app's menu (none with one version) and deletes it
after asking, with no click opening the row twice. Its share sheet shares
on the internet and on the local network, each stopped by itself, and says
why where the network can't be used; on another network than the page was
shared on, one click shares it there. None says so, and a
find field shows from 8. Every language, both engines, a window at 1000
and 560 and a browser at 420, with no sideways scroll and the API faked.

`artifact-many-open.test.cjs` opens fourteen artifact pages in one browser,
two for each stream an artifact has, against a real HTTP/1.1 server (#9043):
all load and hear what changes with none of the browser's six connections
to a host held, a stream lost and back brings what came meanwhile, and with
no WebSocket through an EventSource tells it all. Both engines.

`artifact-streams.cjs` is for a test with a fake magpie of its own: with
`overSockets(server)` the server-sent events its handler writes go out over
the WebSockets the pages ask for first.

`artifact-pele.test.cjs` checks pele.js, which draws Mermaid's diagram text
for an artifact page: by a script tag, by an import through the import map,
in a TSX page and beside mermaid.js, with nothing asked of the network. Then
it draws hostile diagrams of each kind (scripts, handlers, script links,
foreignObject, loosened configs), by render and by mount, clicks them, and
checks that nothing ran or is left in the SVG. Both engines, under the
sandbox CSP.

`artifact-runtime.test.cjs` checks the page runtime (internal/artifact/runtime.js)
as a page written for claude.ai's meets it: window.claude before the page's
scripts, db and user resolved and the rest null, a bad path a TypeError at
once, refused calls rejected with their code, every call text/plain from
Origin null with the page's token, onSnapshot following the page's writes
and the agent's, a page that declares artifact publishing itself (the
whole page reloads every open view, files keep the saving view running and
build on its version, a conflict sends the loser to the winner, ifMatch's
answer brings another's save), publish: false refusing with nothing sent,
a page that declares assets uploading a file as its bytes (options.type
over the blob's), showing it in an <img> from /_blob/, listing and
deleting it, with its own mistakes refused before any request, and a
shared copy resolving every capability null, assets too. Both engines, under the
sandbox CSP, the store faked.

`checkin-alert.test.cjs` checks Settings › Usage's Failed check-in alert
(join_xin on X): after the reset reminder, On until turned off and nothing
else to set; Off saves `checkinAlertOff`, another setting saved later keeps
it, On saves false, no click moves the page, and the row says when the system
shows no notification. Every language at 980 and 380 wide, in Chromium and
WebKit, with the API faked. With `ARTIFACT_DIR` it pictures the group at 980
and 420.

`mask-alert.test.cjs` checks Insights › Masking's Masking alert (Must2333 on
X): after the page's list and not in Settings › Usage (nb5p on Discord), Off
to begin with; On saves `maskAlert`, another setting saved later keeps it,
Off saves false, no click moves the page, and the row goes while masking is
switched off. Every language at 900
and 380 wide, in Chromium and WebKit, with the API faked.

`redact-new-groups.test.cjs` checks how a new routing group starts masked
(bxgz233 on X): New routing groups under Settings › Privacy & Security's
Advanced, in the group editor's words with no description, saving
`redactNewGroups` and nothing else of the page, gone while nothing is masked
or routing groups are off, and opening Advanced once set; the new-group
editor with Always masked already chosen, saved so untouched, Follow
providers saved when picked, nothing said with the setting off, a group there
is still following, and no unsaved change from the default alone. The row in
every language, the editor in en, zh and zh-TW, at 1100 and 420 wide, in
Chromium and WebKit, with the API faked.

`unmasked-projects.test.cjs` checks Projects not masked in Settings › Privacy
& Security (#10565): the row by Never mask, None to begin with and then the
folders' names, there only while masking is on; a folder typed, picked in the
app or taken from the Library's projects, a refusal said in the page's
language with what was typed kept, and × taking one off. Then a request's
detail in Usage: the Masking line names the project for one sent unmasked,
and there is none for one that was masked, one with no Route and another
computer's. The row in every language at 980, in English and Chinese at 1280,
980 and 420 too, the detail in English and Chinese, in Chromium and WebKit,
with the API faked; `BROWSER` narrows a run and `ARTIFACT_DIR` keeps
screenshots.

`local-address.test.cjs` checks the Address of a local server's provider
(Ollama, LM Studio, oMLX, MLX-Serve): under the key in a Server address
section, folded unless the provider is away from the preset's default or an address typed or
refused needs it open; empty with the preset's as its placeholder when
added, the saved one's when edited, the Endpoints following what is typed,
the URLs sent (by a Save, and by a Test before it) moved only when it
changed, so URLs set apart stay as saved when the address is typed, or made
no address, and then put back, and an address that isn't one said and
focused with nothing sent. English, Simplified and Traditional Chinese,
Japanese and German, at 900px and 440px. Run with
`node --test internal/gui/tests/local-address.test.cjs`.

`purpose-filter.test.cjs` checks Usage and Routing purpose filters (#742) in
English and Chinese on Chromium and WebKit. It covers title aliases, Codex's
commit and PR text and thread summary named (CyberCaius on Discord), literal
unknown names, unmarked records, pagination and totals, combined failure
filters and CSV export, route navigation, session grouping, historical days
and the narrow layout. Routing also covers keyboard dismissal and clearing
the purpose while keeping the selected day and session grouping. Checkbox
selection also covers combining purposes, immediate updates without closing
or scrolling, keyboard toggling, restoring all purposes and returning focus
to the purpose button when All purposes closes the menu, and retaining the
union through history, session grouping and matching route navigation, in
English, Simplified/Traditional Chinese, Japanese and German at narrow widths. It uses
isolated API fixtures. Run with
`node --test internal/gui/tests/purpose-filter.test.cjs` and the Playwright
environment described below.

`routing-purpose-state.test.cjs` covers #771's follow-ups: selected-purpose
counts (including broken-off 200s and failures without an HTTP status, while
excluding informational notes on successful 200s), the failed-request link,
the latest matching story through live updates and returning to the page,
preserving a picked request, an empty historical selection, and both ways
to clear the compact purpose control. Unfiltered
live counters retain gateway lifetime totals; scoped counters describe the
completed requests kept in the selected list. Run with
`node --test internal/gui/tests/routing-purpose-state.test.cjs`.

Request-kind aliases and English labels live in `internal/usage/purpose.go`.
After changing them, run `go generate ./internal/usage` to update
`assets/plugins/routing/purposes.js`; `TestPurposeAssetMatchesUsage` rejects a stale asset.

`routing-sealed-task.test.cjs` checks that routing explains why an encrypted
subagent task excludes non-ChatGPT providers and why the parent account goes
first (#619). It also checks plain tasks, old traces, direct model requests,
short-window allowance wording and rules with no eligible candidate, in
English and Chinese on Chromium and WebKit:

```sh
node --test internal/gui/tests/routing-sealed-task.test.cjs
```

`routing-sessions.test.cjs` checks the Routing request list in Chromium and
WebKit, English and Chinese: the list defaults to By request and remembers
the grouping choice across reloads; sessions are separated by agent and ID across
model changes, known and partial costs are summed, zero partial estimates
retain their amount and +, single-request headings use the singular, zero prices stay known,
title helpers merge only into their explicit parent (even arriving first),
unnamed Codex memory-only groups explain their background purpose while keeping
separate IDs, costs and folds; named and mixed chat groups keep their titles,
late chat names and renames update while preserving folds and ID tooltips,
missing IDs and old unpriced requests remain visible, folded sessions stay
folded through live updates, costs follow the currency choice, and the original
time-ordered list, history selection and routing story still work. It also
checks the request list at 1440 and 560 pixels. Run with
`node --test internal/gui/tests/routing-sessions.test.cjs` and the same
Playwright environment described below. APIs are isolated fixtures.

`session-terminal.test.cjs` checks the macOS Settings choice for installed
`.command` handlers in English and Chinese. The system default appears once
and is selected at first. It selects Ghostty, changes the theme, then returns
to the system default, reloading to verify both saved choices.
The API is faked and no terminal app is launched.

`menu-scroll.test.cjs` loads the real HTML, CSS and JavaScript with isolated API
fixtures. It checks session folder/model filters and the main model picker in
Chromium and WebKit, including wheel, scrollbar track/thumb, keyboard selection
and dismissal. It does not start the backend or read local user configuration.

`provider-levels-scroll.test.cjs` keeps the provider editor's scrollable model
list in place after saving a reasoning level farther down the list.

`routing-save.test.cjs` checks that a provider's Routing and Stays, in its
editor, are staged and made with the editor's Save: each option clicked shows
what it does and "unsaved", with nothing sent, redrawn or scrolled; Cancel
drops them; one Save carries `routing` and `affinity`. For a subscription
with several accounts and a provider with several keys, in English and
Chinese, Chromium and WebKit.

`click-scroll.test.cjs` holds the rule that a click never moves the page
(see "where the reader is" in `app.js`): on the Routing page, Live and a day
picked in turn with the list scrolled to its end; a click whose handler sets
scrollTop, grows the page above, redraws itself, or scrolls from a timer or a
shared helper; a control under what it unrolls (`data-unrolls`) going down
with it; a click that asks to go somewhere with `scrollOnPurpose(e)`;
the room kept at the foot going as the reader scrolls back; and the wheel.

`sidebar-tab-top.test.cjs` checks that a tab picked in the sidebar opens at
its top: Settings › General scrolled to its foot and Allowances picked,
Library › MCP servers scrolled to its foot and Skills picked, and back. The
tab already open, picked again, leaves the page where it is, and another
page and back finds each where it was left. The page's own strip (the
sidebar turned off, and a window narrower than `SIDE_AT`) is unchanged: a
tab clicked there leaves the Library where it was. Chromium and WebKit, in
every language.

`routing-days-fit.test.cjs` checks Routing › Requests' day bar with the 30
days the gateway keeps (#961): at 1100px, 733px (1100 at 150% text size) and
440px no pill is cut off at its edge and the days that don't fit are under its
last pill, whose menu lists each with its count; the oldest picked from it is
asked for and names the pill, with the bar held where it was; three days need
no such pill; a window narrowed then widened fits again. Chromium and WebKit,
in English, Chinese, Japanese and German.

`routing-day-tallies.test.cjs` checks #3351: live, an account's row under
Accounts and keys counts its day from the tallies the history read brings
(the Usage page's own files), not the kept requests — an account in no
request the gateway keeps still shows its day and its failures, the
kept account says its day's twelve over the kept ten, and the note says
the counts are today's. Chromium and WebKit, in English, Chinese,
Traditional Chinese, Japanese and German.

`routing-flow.test.cjs` checks Model flow, a session drawn as a timeline of
the models a Dynamic group gave it to (`flow.js`; the session is
`flow-session.cjs`'s, invented). Its model first, without a browser: which
lane, turn and part each request has, the waits folded and back again,
4000 requests laid out in time. Then the sheet: a task and the session,
the tooltip and the details, why each model was chosen (a turn's pick, its
other requests, side work, an escalation, a try that took over, a probe, a
cached conversation, a group's floor, a rule's), zoom, drag and the
overview, a request under way growing and the next joining it, another session, one that can't be
read and one nothing is kept of, the page left as it was, and nothing cut
off or left in English at 1280 and 380px. Chromium and WebKit, in English,
Chinese, Traditional Chinese, Japanese, German and Korean; `BROWSER` and
`LANGS` (`en,zh`) take some of them, `ASSET_DIR` points it at other assets.

`routing-dots-on-wires.test.cjs` checks that every request's dot stays on a
wire as the Routing stage moves (@shittosurunano on X): a request turned
away 429 waits at magpie to be tried again, another is held at the key, a
third waits for routing to pick; then a fourth agent comes onto the stage,
and the window narrows to 560px and widens again. The tray panel's Routing
tab is checked too: a dot waiting at a provider stays on its wire when
another agent and provider take places. Chromium and WebKit, motion on and
reduced, in English, Chinese, Traditional Chinese, Japanese and German;
`MAGPIE_ASSETS` points it at other assets.

`dates-gui-lang.test.cjs` checks that dates and times read in the GUI's
language, not the system's (#1843): English on a zh-CN browser, English on
en-GB (the system's own English kept), and Chinese, Traditional Chinese,
Japanese and German on en-US. Routing's day pills, those in the bar and those
under its last pill's menu, and a request's time must match `intlLang()`'s
tag and not the browser's. Chromium and WebKit, at 1100px and 390px.
`TestDatesFollowGUILanguage` (Go, run in CI) fails on any formatting call in
the assets given no locale, `[]` or `undefined`.

`list-names.test.cjs` checks `listNames` (i18n.js), which joins every list of
names in a sentence: Chinese's 和 takes a space beside Latin letters, digits
and their signs and none beside Chinese, and the other languages' lists are
as `Intl.ListFormat` makes them. Chromium and WebKit.
`TestNamesJoinedInOnePlace` (Go, run in CI) fails on an `Intl.ListFormat`
anywhere else in the assets.

`codex-scope.test.cjs` checks Codex's "applies to" on the window's opened,
connected Codex row (wendy94ji1 on X): the row, its picker and the status
line say All of Codex and codex -p magpie only in the page's language, the
pick posts the scope and the status line says to start `codex -p magpie`,
and a refusal is said in the page's language. Chromium and WebKit, in
English, Chinese, Traditional Chinese, Japanese and German; the API is faked.

```sh
node --test internal/gui/tests/codex-scope.test.cjs
```

`agent-disconnect-preview.test.cjs` checks the disconnect confirmation's
file previews fill the body instead of the editor's label column. omp and
Codex previews, restored values, expanding hidden lines, scrolling, Cancel,
and Codex's separate note are covered at 890×800 and 560×420, including a
scaled viewport for 150% text size, in English and Chinese on Chromium and
WebKit. The test uses the real assets with isolated API fixtures and never
changes user config.
Set `ARTIFACT_DIR` to retain screenshots.

```sh
node --test internal/gui/tests/agent-disconnect-preview.test.cjs
```

`agent-unreachable.test.cjs` checks an agent whose config is right but whose
address doesn't answer (#1013): its line says so in red with the advice as
its tooltip, its pill is "How to fix", which opens the advice in a dialog and
sets nothing, and when WSL reaches Windows at another address now the pill is
"Use <address>" and posts the reapply. The window at 560px and the tray panel
at 440px, in English, Chinese, Japanese and German on Chromium and WebKit.

```sh
node --test internal/gui/tests/agent-unreachable.test.cjs
```

`agent-notice-button.test.cjs` checks that what is off with an agent names the
button that puts it right as the button beside it does (#2867): every notice
in `NOTICES` that quotes a button, with the drift it comes with, and the short
line of an agent used past magpie, in the window at 980px and the tray panel at
440px, in every language on Chromium and WebKit. A new notice that quotes
something fails it until it is listed.

```sh
node --test internal/gui/tests/agent-notice-button.test.cjs
```

`model-unserved.test.cjs` checks an agent on a model magpie can't serve any
more: its line names the model and says to pick another, with no Reconnect,
the tray's pill says the same in a dialog, and a refused pick is said in the
window's language. An entry gone from the agent's file only keeps its
Reconnect. Set `SHOTS` to a folder to keep screenshots. The window at 980 and
420px and the tray panel, in every language, on Chromium and WebKit.

```sh
node --test internal/gui/tests/model-unserved.test.cjs
```

`agent-layout.test.cjs` keeps the main window's agent names readable at 520,
560 and 600 CSS pixels, while the model and effort controls stay inside their
rows. At 601, the default 660 and 960 pixels, controls remain aligned beside
the names. English and Chinese, Chromium and WebKit.

`agent-omp-old.test.cjs` checks omp's row when an older omp on the same
computer keeps Max or native compaction off magpie's models (TomXPRIME on
#11351 and #11363): the row names what is off and that omp's version, as
"another omp" when it isn't the one whose version the row shows, its tip
which omp it is and how it comes back, and it says nothing when nothing is
off. In every language at 980px, and whole from 700px down to 360px, clear of
the row's other controls, as a phone has no tip. Chromium and WebKit;
`BROWSER` narrows a run, and `ARTIFACT_DIR` keeps screenshots in English,
Chinese and German, light and dark.

`signin-callback.test.cjs` checks a sign-in's pasted callback (the field a
sign-in with pasteCallback shows) in a narrow Chinese
dark window: invalid input remains editable, retry reaches the callback route,
and a pending or accepted submission cannot be submitted twice.

`signin-paste-plugin.test.cjs` checks a plugin's browser sign-in that comes
back to a port on magpie's machine: the plugin's words, the pasted-address
field posted to the sign-in, and the plugin's API key way, in a 360px window.
English and Chinese, Chromium and WebKit.

`plugin-updates.test.cjs` checks the dot on Plugins while a plugin's update
waits for the reader, gone once it's updated, and the "Auto-updated" chip on a
plugin magpie updated by itself.

`plugin-off-update.test.cjs` checks that a plugin turned off isn't offered in
Installed's "newer version" banner nor counted by its Update all (swang20201
on X). With updates out only for ones that are off there is no banner and no
dot, and their rows keep "v1.3.8 out", "New commits" and What's new, after an
Update all too; with one that is on behind as well, the banner names that one
alone. Switching one on brings it back in. Every language, 980 and 420 wide,
Chromium and WebKit; `BROWSER` narrows a run, `ARTIFACT_DIR` keeps
screenshots.

`plugin-signin.test.cjs` checks a provider an OpenCode plugin signs in to:
the add sheet lists it under "From plugins"; its sign-in asks the way, the
method's questions (a pick, then a text the plugin checks), then takes the
code the browser page shows; an API-key way opens the account. English and
Chinese, Chromium and WebKit, with the API faked.

`plugin-options.test.cjs` checks the switches a plugin declares for its
provider (#2038), in its editor: the plugin's words shown as text, wrapped
inside the editor; a confirm asked before one is turned on, and Cancel
leaving it off; Save posting each changed one by the plugin's provider id
before the provider, and none switched back. Chromium and WebKit, 1100 and
420 wide, every language.

`plugin-option-fetch.test.cjs` checks that Fetch models lists by a
plugin's switches as the editor's form holds them (withtee on X: with
WorkBuddy's "Free models only" saved on, turning it off and fetching
listed the free models alone until a Save). The fetch sends the switches
changed in the form, by key, and none put back as saved; the switch stays
as the user left it after the redraw; nothing is posted as an option until
Save. A WorkBuddy moved onto its plugin, Chromium and WebKit, 1100 and 420
wide, every language.

`plugin-option-words.test.cjs` checks a plugin option in the reader's
language (plugins#590): its `labels`, `descriptions` and `confirms` by the
window's language, zh-TW falling back to zh and the rest to the plain
words; and, while a `filtersModels` switch is on as saved, the note under
the Models field's chips that the list is filtered, inside the editor; off,
none. A WorkBuddy moved onto its plugin, Chromium and WebKit, 1100 and 420
wide, every language.

`plugin-option-placement.test.cjs` checks a plugin option that says
`placement: "top"` (#5269): drawn under the accounts, above Routing, while
the rest stay under the models; a plugin with no placement, or one magpie
doesn't know, drawn as before; the note with the first block only; the top
switch saved like any other; eight long top options reserving their full
height above the models with each description left and switch right.
Chromium and WebKit, 1100 and 420 wide, every language for the first block
and both widths for the crowded one.

`plugin-agent-settings.test.cjs` checks the settings a plugin's agent
declares (`agent.settings`, FremontDango's claude-split): the everyday ones
in its Settings box in the plugin's order, the rest under Advanced, folded;
the plugin's label and hint in the reader's language (zh-TW taking zh, the
rest the plain words); a toggle and two short choices as segments showing
the default, a four-way choice in the app's menu and a line of text; the
default picked again posting nothing, each other pick posting /api/set; no
native select, and every row fitting the sheet. Chromium and WebKit, 1100
and 390 wide, in en, zh, zh-TW, ja and de, with the API faked.

`plugin-move-overflow.test.cjs` checks a Plugins card that offers a
built-in's accounts: the button is one word beside the name, as Install is
("Move", its title saying whose accounts and how many), on one line, and it
stays inside the card and the plugin's name and "magpie community" aren't
cut, in a three-, two- and one-column window. English and Chinese, Chromium and WebKit, with the API
faked.

`deprecation-notice.test.cjs` checks the deprecation notice over the
Providers list is as calm as the list's rows: the list's own background and
border, an amber dot and no badge, icon tile or filled button, the line naming
Devin and WorkBuddy AI with why under it (no space after a Chinese full stop),
and Not now and Review in Plugins side by side on its right, each on one line;
on a 390px phone they go under the text at its end with no sideways scroll.
English and Chinese, light and dark, Chromium and WebKit.

`plugin-movable-review.test.cjs` checks the line over the Providers list
naming several built-in subscriptions a community plugin can run: its Take a
look opens the Plugins tab, whose cards offer each one's Move, not the first
one's editor. English and Chinese, Chromium and WebKit, with the API faked.

`plugin-key-hint.test.cjs` checks a plugin's API-key way: its label titles
the key's field and its placeholder is the field's hint, while a way labelled
only "API key" keeps "<name> API key"; the provider's own icon shows on its
row. English and Chinese, Chromium and WebKit, with the API faked.

`plugin-ask-ways.test.cjs` checks a moved subscription whose plugin's
first way asks a question first (Kiro's sign-in methods): the question
offers "Other ways to sign in…", which shows every way, the API key among
them, and a later question doesn't; the plugin's labels, messages and hints
show in the window's language when it gives them by language, else as
written. English and Chinese, Chromium and WebKit, with the API faked.

`plugin-keys-url.test.cjs` checks a plugin's keys page (auth.keysUrl):
"Get a key ↗" sits in the key's form beside its field, and a click shows
magpie's own dialog naming the host the address parses to, the whole
address, and that the page isn't magpie's, so what it says is the user's to
check; only its Open posts /api/open, and Cancel or Escape opens nothing.
A look-alike IDN host is named as its punycode; an address with a user
name (vendor@elsewhere) or a javascript: one opens no dialog and nothing,
and a plugin naming none shows no link. magpie's own /go link, which opens
unasked, and the addresses that only look like one are in
`partners.test.cjs`.
English and Chinese, 900 and 440 wide, Chromium and WebKit, with the API
faked.

`plugin-market.test.cjs` checks the Plugins tab: Discover lists the
suggested plugins in their two sections, a card installs its plugin and
then offers its sign-in, which opens in the Providers add sheet; a search
filters the list at once and adds what npm has; a card opens the plugin's
page with its README (no pictures, links opened outside); Installed shows
why one didn't load, updates one and removes one. The add sheet's
"More in Plugins" row (the providers list has no button of its own) and
"look for a plugin" link lead there. English and Chinese, Chromium and WebKit,
with the API faked.

`plugin-search-row.test.cjs` checks the Installed row of a plugin that gives
a web search API: with no provider beside it, it wears the Tools chip and
says nothing of signing in, and the strip of kinds counts it as Tools; one
that signs in to a provider too keeps its Provider chip and says to what, and
one that gives nothing says so as before. 1100px and 420px, every language,
Chromium and WebKit, with the API faked.

`plugin-page-remove.test.cjs` checks a plugin's page tab in the sidebar:
a right-click opens the row menu with "View in Plugins" and then "Remove
<plugin>…" (a built-in page's tab keeps the browser's own right-click).
View in Plugins opens Plugins on Installed with that plugin's row, out of
sight below thirty others, scrolled into sight and lit with the app's
flash, the only row lit, and Back returns to the page. Remove asks in the
Plugins row's dialog and words, a subscription the plugin serves named in
it; Cancel and Escape remove nothing, Remove calls plugins/remove with that
plugin's spec and its tab goes. 1200px and the narrow sidebar (800px),
every language, Chromium and WebKit, with the API faked.

`plugin-remove-settings.test.cjs` checks the tick box Remove's dialog has for
a plugin with options, from its row and from its page's tab: it says they are
kept otherwise, is off each time the dialog opens, and is a stop of Tab's both
ways round. Ticked, plugins/remove is sent `all: true` with the spec; not
ticked, or for a plugin with no options (no box), the spec alone; cancelled,
nothing. 1200px and 420px, every language, Chromium and WebKit, with the API
faked.

`plugin-npm-unknown.test.cjs` checks that a suggested plugin npm said
nothing of (npm or the dist branch not read in time) offers Install, not
Coming soon, and that the page asks again and then shows its version,
while one npm said it doesn't have still reads Coming soon. Every
language, Chromium and WebKit, wide and narrow, with the API faked.

`plugins-more-discover.test.cjs` checks that the add sheet's "More in
Plugins" row and a search's "Search Plugins for" row open Plugins on Discover,
after Built-in or Installed was the tab open last (outloudvi on Discord).
From the tray panel they ask the window for Plugins with what was looked
for (`window/main?view=plugins&q=`), and the window opened at the address
`mainView` makes of that shows Discover once, its address giving q up
(#3579). English and Chinese, Chromium and WebKit, with the API faked.

`plugin-git.test.cjs` checks a plugin installed from a git repository: the
market's field says it takes a GitHub repo, and Install sends
`github:owner/repo` as typed; Installed names it by the package its
repository holds, its Update fetches the repository again, and its page shows
the README it came with, no npm link and a Source link to the repository.
No click scrolls. English and Chinese, Chromium and WebKit, with the API
faked:

```sh
node --test --test-concurrency=1 internal/gui/tests/plugin-git.test.cjs
```

`panel-fold.test.cjs` expands and collapses on the Agents page with the list
scrolled to its end, in the tray panel (one agent open) and in the window:
"Show {n} more" unrolls the rest under the button, the view going down with
them and never back up; "Show less", and a row opened and closed, leave what
was clicked where it is on every frame.

`rollup-short.test.cjs` folds the Agents page's list in a window taller
than the list rolled up (#355): 24 agents, 5 in use and 19 folded, 4 of
them hidden. "Show {n} more" takes the button up the view; "Show less"
leaves it where it is on every frame painted, the room kept at the view's
foot measured from where the content ends rather than from scrollHeight
(never less than the view is tall), and the room goes once the reader
scrolls back to the top. With Reduce motion and without, Chromium and
WebKit, English and Chinese.

`rail-tip.test.cjs` hovers the model picker's rail in Chromium and WebKit,
English light and Chinese dark: an icon's name shows to its right, level with
it and over no other icon (the browser's tooltip put Devin's name on ZCode's
Z), moves at once to the next icon, and goes on a click, on leaving, and when
Esc closes the picker; a rail icon focused from the keyboard is named too.

`agent-models-all-hidden.test.cjs` takes every model out of DeepSeek
Harness's lists with "Hide all" (#356): the line under its name reads
"Showing 0 / 3 models" (显示 0 / 3 个模型), stays once the list is closed and
the agents are drawn again from the state, and opens the list again, where
"Show all" puts them back; no click moves the page. Chromium and WebKit,
English and Chinese.

`agent-models-picker.test.cjs` takes two of Claude Code · WSL Ubuntu's
three models out in its model list, then clicks its model picker, which
closes the list and opens on the one left at once, while the state that
follows is still on its way (#927). Chromium and WebKit, English and
Chinese.

`agent-models.test.cjs` opens Codex's model list from the line under its
name, in Chromium and WebKit, English and Chinese: the line reads "Showing 8 /
31 models" under the name, opening it moves nothing and puts it on the screen
whole, routing groups come first and OpenRouter's 24 start folded, the model
Codex is set to can't be taken out, a click takes one out at once with the
whole list sent and the count under the name following, a search opens a
folded group, "Shown" keeps one just turned off till the view changes, a
group's "Show all" comes on hover, "Hide all" at the foot sends every one
but the model in use, "Show all" there sends none, and Esc or a
click elsewhere closes it.

`agent-models-group-on.test.cjs` opens Codex's model list with only Codex
serving, a routing group of the user's off and on, in Chromium and WebKit,
English and Chinese: Codex's 10 models stay open either way, and the group
is there to pick (shiqi_40904 on Discord: with a group on, the provider's
models started folded and looked gone).

`omp-roles.test.cjs` draws omp's subagents, smol and slow roles in Chromium
and WebKit, English and Chinese: each is a square after the model's picker,
not a picker of its own, as they follow the model while unset; unset it is
named "same as model" (「同主模型」), its picker opens on "Same as model" with
the model beside it, and picked it names the model it is on. OpenCode's
small model, which doesn't follow the model, stays a picker.

`subagent-effort.test.cjs` draws Codex's subagent effort (#469) in Chromium
and WebKit, English and Chinese: a square beside the subagents' one, not a
third picker; unset, its label says what that means (the session's effort, or
the subagent model's own default; 「跟随当前会话的推理强度…」), a click opens
the effort slider without scrolling the page, Default its first stop, and a
level picked is posted for `subagent_effort` alone and lights the square.
Claude Code's subagents (#468) get no square until it runs through magpie
(nothing to pick), and one that says "same as model" once it does.

`codex-subagents-lead.test.cjs` draws Codex's subagents square (willz on
Discord) in Chromium and WebKit, in English, Chinese, Traditional Chinese,
Japanese and German, at 1100px and 560px. Codex's lead may name a model in
spawn_agent, and that overrides `default_subagent_model`. So the unset square
reads "the lead's pick, else same as model" (「由主代理自选，未指定时同主模型」)
and its title says how to make every subagent use one model. This holds on
the local row and on a WSL row. The picker opens on "Lead's pick", with the
model and "unless the lead names another" beside it. Picking a model posts
`subagent`, and the square still carries the hint. Clicking the first entry
unsets it again. A click doesn't scroll the page. Claude Code's subagents
still say "same as model".

`desktop-subagent-model.test.cjs` checks Claude Desktop's gateway-applied
subagent model in its row opened from the agent link: one square, hidden
when unwired with no options or value, opening the app's model picker (no
native select), translated title and Default note, a model posted as
`subagent_model` and Default as "". No click scrolls, no square or picker
row has a coloured left border, and the picker fits at 1100px and 420px.
The effort square opens the shared effort slider, takes the selected model's levels, posts a level or Default without changing the model, and explains
that Default keeps Claude Code's requested effort. Desktop routing stories
with no kind explain the moved or kept model and the configured effort,
including an effort-only pick with no model replacement. Chromium and WebKit, English,
Chinese, Traditional Chinese, Japanese and German; all APIs are faked.
Run with `node --test internal/gui/tests/desktop-subagent-model.test.cjs`.

`agy-subagent-model.test.cjs` checks Antigravity CLI's subagent model as the
opened row's Subagents line (Pi's and Kimi Code's line, model alone, never a
square): unset it says agy's own Gemini models run only where magpie serves
them, a pick posts `subagent` with the model's id and Default posts "", no
line when agy is off magpie, and the Routing page's moved and kept stories.
No click scrolls and nothing has a coloured left border, in every language,
Chromium and WebKit, at 1100px and 420px.

`claude-subagent-tag.test.cjs` checks the Routing page's tag on a Claude Code
subagent's turn, Desktop's and a terminal's, which has no kind but a
`subagentId` in its route. It reads as Codex's subagents do, with Codex's
reasons under the pointer (moved, in a routing group, on the model asked for):
beside the model in the request list, by request and by session, in the story
(the reason said once), in the replay and in the tray panel. A kind wins over
a stray id, the lead and a route kept before the id have no tag, and the
Purpose filter keeps the tagged turns under Unmarked. Nothing is cut out of
its row. Chromium and WebKit, five languages, 1100 and 420 wide; all APIs are
faked. Run with `node --test internal/gui/tests/claude-subagent-tag.test.cjs`.

`tier-effort.test.cjs` draws Claude Code's per-tier effort (#536) in Chromium
and WebKit, English and Chinese: no tier's effort is a field of its own; the
tiers' square lists each tier's model and then its effort (the bars, and "the
effort Claude Code asks for" / 「跟随 Claude Code 请求的推理强度」 unset); an
effort entry opens the effort slider without scrolling the page, Default its
first stop, a level picked is posted for that tier's `<tier>_effort` alone and
named in the square's title, and the session's effort stays. Its subagents'
effort is on the Subagents row, not a square, and a Claude Code not through
magpie has no levels, no square and no effort entries.

`claude-effort-max.test.cjs` checks New sessions' effort in Claude Code's
Details set to max (@daix91 on X): its title ends with the line that max is
fixed in Claude Code's environment, so /effort can't change it, and nothing
new shows on the page; another level picked in the slider takes the line out
at once and in the row drawn again, and max picked puts it back. Chromium
and WebKit, five languages, 1100 and 560 wide, no sideways scroll; the API
is faked. Run with `node --test internal/gui/tests/claude-effort-max.test.cjs`.

`claude-subagent-effort-row.test.cjs` draws Claude Code's subagent effort in
Chromium and WebKit, English and Chinese, at 1100px and 560px: it is at the
right of the Subagents row in Tiers, laid out as the tiers' efforts are (same
class, column and height), and the old square under New sessions is gone.
With the subagents on Claude Code's pick it reads Default, is disabled and
says to set a subagent model first (KorenKrita on Discord: magpie writes no
effort then); with a model it opens the slider without scrolling the page and
posts `subagent_effort`.

`gateway-fold.test.cjs` folds Connect on the Gateway page with the view
scrolled: its fields hide, the head keeps the base URL and a copy button, the
head stays where it was, and the fold is remembered across a reload.

`remote-agents-fold.test.cjs` folds Other computers on the Gateway page of
a gateway that hides the Agents page (tmr11235 on X): Enter on its head
folds it, the head keeps how many computers; the 30s repaint with a new
computer leaves it folded and the focus on the head, a reload keeps it, a
click opens it again. zh and en, both engines, 1180 and 390 wide; the
chevron turns in under 200ms on the strong ease-out curve.

`gateway-draw-once.test.cjs` opens the Gateway page with the settings and the
models turned off for agents read late, and counts every row put on it: each
model's once, with its switch as the late answer has it; a switch pressed
draws itself alone; the page opened again draws no key and no model, and the
keys only when one was used. Both engines; `MAGPIE_ASSETS` selects older
assets to see it fail.

`gateway-models-open-steady.test.cjs` opens the Gateway page's folded models,
with the open list running past the window, in both engines, en and zh, the
window and magpie web: Connect's head and the models' keep their place and
height, every head on the page keeps its height, and folded again the head
is back where it was. A view is a flex column and shrank every head of a set
height once it overflowed (the owner, 10-29).

`sse-body.test.cjs` opens streamed replies in the Gateway page's recent
calls (Anthropic Messages, Chat Completions with `[DONE]`, OpenAI Responses cut
before it completed): the response body reads as each event's data
pretty-printed under its name, as the reply put together (text, reasoning, tool
calls with their arguments as objects, how it stopped, usage) or as it came,
the pick remembered. A 450-event stream draws 200 at a time from a button under
the box that stays where it is, the page too; a body that isn't a stream is as
before. English and Chinese, Chromium and WebKit.

`json-tree.test.cjs` opens a JSON request and response in the Gateway page's
recent calls: keys, strings, numbers and keywords each have their colour, the
body's text is still the pretty-printed JSON, an object or array folds to
`{…}` with its count and unfolds from its arrow or that summary with the page
kept where it is, a fold outlives the list being drawn again, a value's copy
button (shown on hovering its line) copies a string's text or an object's
JSON, a click on a key copies its name, and a stream's events and its reply
fold the same way. English, Chinese, Japanese and German, 1000px and 440px,
Chromium and WebKit.

`routing-kind.test.cjs` lists calls Codex makes for itself (a guardian review,
a title, memories, a turn on Luna Reserve, a kind it does not know yet): each
has a grey tag by its model in the Requests list, in English and Chinese, the
model keeping its room first, and the request's story says what it was.

`routing-log-icons.test.cjs` opens a request that failed on a Zhipu account and
was answered by an OpenAI key: the story's why line and each try's line lead
with the provider's logo before the account or key they name, 14px and on the
name's line, and what the vendor said word for word has none. English and
Chinese, Chromium and WebKit.

`routing-side-calls.test.cjs` lists what a DeepSeek chat in Codex sends besides
its turns (#314): the new chat's title, which Codex asks of its own Luna on a
hidden thread (known by its turn metadata), and the web searches magpie runs
for DeepSeek on the model it searches with. Each has its grey tag (Title /
标题, Web search / 联网搜索), a search's story names the agent and model it
was for, and picking a request moves nothing. Chromium and WebKit, English
and Chinese.

`routing-effort-row.test.cjs` lists live requests sent at high reasoning, one
under way, one with two tries, in Chromium and WebKit, English and Chinese, at
1440, 1000 and 480px: in every row the "· high" is shown whole and no run of
text is drawn over another (#273: in two columns of ~470px it sat on the time
taken).

`routing-effort-change.test.cjs` lists live requests whose reasoning was
changed on the way ("· medium → low", "· medium → xhigh", one under way, one
picked for the turn) beside "15 s · TTFT 14 s · 6.9k tokens", with one further
down whose numbers run long (three tries, minutes, a million tokens), in
Chromium and WebKit, English and Chinese, in the dark theme, at widths from
1440 down to 400px, and again with the styles as Safari 15 reads them (no
subgrid, no container queries). In every row the reasoning stays within where
it went and no run of text is drawn over another (#435, azir12345: 文字重叠 —
the numbers' column, as wide as the longest numbers, left the reasoning next to
no room and it ran over them); where it went and the level asked for are cut
first, and the level sent is always whole.

`routing-levels.test.cjs` edits a group's reasoning levels in Chromium and
WebKit, English and Chinese (#295: a member with low/high/max took medium and
xhigh from the rest). "Its models' shared" names those levels; "Named" shows a
toggle per level, starting from the shared ones, and toggling them moves
nothing; saved, they go lowest first and the group's family stays. A group with
its own opens on them, none picked is refused, and back to shared saves none.

`group-member-group-effort.test.cjs` sets a group in a group at a reasoning
level of its own (tmr11235 on X), in Chromium and WebKit, every language, at
1100 and 420px. The nested group's row says "Follows Inner" and its menu offers
following it, the levels the nested group offers agents (no others) and its
own card; picking one marks the row, moves nothing on the page, and the save
sends the members unchanged with `groupEfforts`. A saved level shows on the
card and in the menu, and going back to following sends none. `BROWSER`,
`LANGS` and `WIDTHS` narrow a run.

`group-member-fast.test.cjs` sends a group's member in its vendor's fast mode,
in Chromium and WebKit, English and Chinese (vs on Discord: "gpt-6.1 sol ·
high · fast"). The group's card reads "· fast" after the member's reasoning; in
the editor a model with a fast mode shows a "Standard speed"/"Fast" toggle
beside its reasoning and one without none, toggling moves nothing on the page,
a member whose reasoning changes stays fast under its new id, one taken out
leaves it, and the save sends the members sent fast as fast.

`group-speed.test.cjs` gives a group a speed of its own (connor_yang on
Discord: a group of GPT models from several providers was set fast one member
at a time). Under Advanced, beside Levels, Speed is the agent's, Fast or
Ultrafast; a group with no model that has a fast mode has no such row. A
member that follows it says "Group's speed", unlit, and one of its own or held
at the usual speed is lit; with a group speed the member's menu has Follow the
group and Standard speed apart, without one it is as it was. The card says
"· fast" of a member the group's speed sends fast, not of one held, and the
save sends `speed` and `standard`. In all five languages at 420px and 1100px
on Chromium and WebKit.

`group-member-name-room.test.cjs` draws the group editor with the fourteen
members of onezion12344's screenshot on X (long names and providers, free,
reasoning, images, context and Any account chips) and checks that no name or
provider is ellipsized while its row has free room, that at 1600px every row
is one line with nothing cut off, and that each row's last button stays at
its right edge. In English and Chinese at 420, 900, 1200 and 1600px on
Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to see it fail,
`ARTIFACT_DIR` keeps a screenshot of each.

`group-found-off.test.cjs` turns the groups magpie finds on its own off and on
again, in Chromium and WebKit, English and Chinese (蓝猫 on Discord: "路由分组会自动创建，
可以关闭掉吗"). A switch right under the routing groups' head says what found
groups are; clicked off it posts groups/found {on:false}, the found group
leaves the list while the user's stays, the hint says only theirs are served,
and the status line says which agent was moved to the model from one provider;
clicked on, the found group is back. Neither click moves the page, the switch
has no left-border accent, and every string has its Chinese.

`group-id-dots.test.cjs` checks that a routing group's id keeps the dots of a
model's name (#968): a new group named "GPT 6.1 Sol" is said and sent as
`group/gpt-6.1-sol`, and `groupSlug` folds a run of dots and trims them at the
ends as `provider.GroupSlug` does, in English and Chinese, Chromium and WebKit.

`group-new-head.test.cjs` checks that a routing group of any models is made
from the Routing groups page's toolbar, in Chromium and WebKit, English and
Chinese (mintonight, #944: the groups' New group sat below the requests, so
only found groups were used). New group is in sight on arrival, with a plus
and a tooltip saying what a group is; its click opens an empty group's
editor, brings it into view and focuses its name, and a draft is replaced
only after Discard. No left-border accent.

`group-toolbar-dock.test.cjs` checks that the Routing groups page's toolbar
buttons follow the reader down (chen on Discord): beside the sidebar,
scrolled out of sight, they show in the title bar between the page's name
and its icons, and Hide plans, Select (its Remove and Done held in sight)
and Smart create (the page goes up to its box) work from there; a narrow
window holds the toolbar at the top. In all five languages at 1100px and
420px, reduced motion too, on Chromium and WebKit; `MAGPIE_ASSETS` selects
older assets to see it fail, `ARTIFACT_DIR` keeps screenshots.

`routing-groups-page.test.cjs` checks that routing groups have a page of
their own, after Routing in the sidebar: its toolbar holds the filter, how
many groups there are and how many are on, Import, Select and New group as
the one filled button, in sight on arrival; the list follows, then Settings
(found groups, the names in agents' lists). The Routing page has no groups
and no jump to them. A request's group opens the groups page on its row, and
`?view=groups&newgroup=` opens a new group there. Every language, Chromium
and WebKit, at 1280px, 640px and 420px, with no sideways scroll.

`name-suffix-where-named.test.cjs` checks the setting that says whether a
provider's name or "· routing group" follows a name in the agents' lists (#868)
where names are given, in Chromium and WebKit, English and Chinese. The
provider editor's Model settings has its three choices and says what the lists
show. For the groups it is one setting for all of them, so it sits under the
list on the Routing groups page (PAMI on Discord: in one group's editor it read
as that group's): a group's editor has no choices, only what its group will be
called and that it is set under the list; a pick there posts settings/plain-names once and the
open editor's line follows it with its unsaved name. No click scrolls, nothing
native, no left border, and every string has its Chinese, Japanese and German.

`routing-manual.test.cjs` routes a group by hand in Chromium and WebKit,
English and Chinese (#317: pick the model, as CC Switch picks a provider). A
manual group's card lists its models, the one every request goes to marked, and
its rules tag says they wait; the reader wheels down to it and clicks another,
which saves the group with that pick and its other fields as they were, the
editor staying shut and nothing on the page moving, and clicking the one picked
does nothing. The editor offers Manual with its hint and keeps the pick on save.

`routing-served.test.cjs` lists a request whose vendor's reply names another
model than the one asked for (gpt-6-sol served as gpt-6-luna), one answered
under the model's dated name and ones naming none: only the first is marked
"served gpt-6-luna" by its answer in the Requests list and "requested
gpt-6-sol · served gpt-6-luna" in its story, in English and Chinese, and the
click that picks it leaves the page where it is.

`remote-group-served.test.cjs` lists a request sent to a remote magpie for one
of its routing groups (group/auto-deepseek-v4-1-flash answered by
deepseek/deepseek-v4.1-flash) beside a real swap: the group's member is shown
plain, not amber, in the Routing page's Requests list, with a title (and a
line in its story) saying the remote magpie's group routed the request there,
and muted with the same title in the Usage page's Requests, while the swap
stays amber; Chromium and WebKit, English and Chinese, and the click that
picks it leaves the page where it is.

`routing-reroute-title.test.cjs` lists a request the plan's account rate
limited and a relay took, and one answered on its first try: the rerouted
one's title names the relay and its model, as its row does, then the account
it was rerouted from, in the window's Requests list and the tray panel's
Routing tab alike; the other keeps "agent · model → provider". English and
Chinese, Chromium and WebKit (#337).

`plain-names.test.cjs` checks the Settings page's "Provider in model names"
row (#335): on by default, Off posts `settings/plain-names` with `mode: "off"`
on its own and lights Off, On posts it back, and neither click scrolls the
page. English and Chinese, Chromium and WebKit.

`model-suffix-own.test.cjs` checks that row's third way (#92): "Not on names
I set" (自定义名称不带供应商) between Off and On, lit by `plainOwnNames`; On and
then it post `settings/plain-names` with `mode: "on"` and `mode: "own"`,
neither click scrolls the page, the hint isn't cut short and the three fit
the row at 900px and 560px. English and Chinese, Chromium and WebKit.

`agent-suffix.test.cjs` checks an agent's own "Provider in model names" in
its Details (KillTry27355 on X): it reads "As in Settings · Off" while every
agent's is Off, On posts `settings/agent-suffix` with `{agent, mode: "on"}`
and then reads On, Model IDs as names posts `mode: "id"` and reads so
(#8645), Provider before model names posts `mode: "first"` and reads so
(Sinian__ on X), the first item posts `mode: ""` back, an agent whose list
takes no names of magpie's (noNames) has no such row, and the page doesn't
scroll sideways at 1180px and 390px. Every language, Chromium and WebKit.

`id-names.test.cjs` checks Settings › General › Advanced › "Model IDs as
names" (模型名用模型 ID, #8645): Off while the fold is closed, On posts
`settings/plain-names` with `mode: "id"` and leaves no way of "Provider in
model names" lit, Off posts the mode that row had (`own`), a pick in that row
turns it off, the fold stays open through the redraw and opens by itself when
it is saved on, no click scrolls the page, and the row fits at 900px and
560px. Every language, Chromium and WebKit.

`provider-first.test.cjs` checks Settings › General › Advanced › "Provider
before model names" (供应商写在模型名前, Sinian__ on X) the same way: On
posts `mode: "first"` and lights no way of "Provider in model names" and
not Model IDs as names, Off posts the mode that row had, it and Model IDs
as names turn each other off, a pick in "Provider in model names" turns it
off, the fold opens by itself when it is saved on, no click scrolls the
page, and the row fits at 900px and 560px. Every language, Chromium and
WebKit.

`model-same-name-tell.test.cjs` checks that models named alike say what
tells them apart (sunset on Discord) in a model picker and on the Routing
page, and that a provider editor's chips say the raw model id after a name
that doesn't say it (#8645: Hy4 is hy4std), which tells the alike apart too,
none after one that does but for case and spelling, and an id too long for
a narrow editor cut short inside its chip.

`bare-ids.test.cjs` checks Settings › Network and sharing › "Model ids
without the provider" (love1sbug on X): off by default, On posts
`settings/bare-ids` with `on: true` on its own and lights On, Off posts it
back, neither click scrolls the page, the row is drawn in gateway mode, and
nothing runs out of the row or the page sideways at 420px and 900px. Every
language, Chromium and WebKit.

`routing-flood.test.cjs` takes the Routing page out of sight three ways
(#302): the window hidden, the window covered and drawing no frames
without saying it is hidden, and another tab open. Meanwhile 30 requests
come and are answered, and 2 are still under way. When the page is seen
again, at most two magpies per request still under way fly at once, those
requests do fly, and all 33 are listed. It runs in English and Chinese.
Before the fix, 39 to 62 birds flew at once.

`routing-busy.test.cjs` streams requests into the Routing page, one trace
update each (#308). The row of a request that hasn't changed stays the same
element, and a click on it still picks it. With another tab open, the list
isn't touched, and coming back lists every request that came meanwhile. It
runs in English and Chinese.

`routing-weight-chip.test.cjs` checks the stage's header for a provider
routed By weight (#841): the MODES table had no weight entry, so the chip
and the mode paragraph under it fell back to Smart's. A trace over two
weighted keys now has the chip read By weight and the mode paragraph say
what the provider editor's routing option says (the words already spoken in
each language), with the story telling whose share went first, while keys
under Smart keep Smart's chip and the keys' own mode line. It runs in
English, Chinese, Japanese and German on Chromium and WebKit.

`routing-mode-goes.test.cjs` checks where the stage's routing chip leads
(xczzhh on X: it always said Smart and nothing changed it). With one key
on, the chip and the Accounts and keys heading name no routing and the mode
paragraph says how to get one. With a provider over two keys, the chip and
the heading are a way to its row under Several accounts or keys: a click
or Enter brings it into view, marks it and focuses its routing. It runs in
every language on Chromium and WebKit, at 1100px and 420px.

`balance-fix.test.cjs` opens a custom provider whose balance token sits
beside new-api's `/api/usage/token` (and a new one with a token and no
Balance URL): the editor says so, one click moves it to `/api/user/self`
with the quota as its field, the New-Api-User header is asked for until it
is typed, Check balance asks as the form has it and says the fix plainly,
and the Usage page's card does too. It also holds the card's own words for
a ZCode account with nothing left to spend (#1001): a Start Plan that has
ended is said as that, while one that couldn't be read stays "Allowance
unavailable" — the two are not the same thing.

`balance-field-default.test.cjs` leaves a custom provider's Balance field
empty (#881): its placeholder is the field magpie reads from a Balance URL
whose reply it knows (new-api's `/api/usage/token` and `/api/user/self`, a
sub2api panel's `/api/v1/user/profile`, OpenAI's `credit_grants`), following
the URL as it is typed; any other URL keeps the example.

`cli-update.test.cjs` draws the agents' CLI versions on the Agents page
(#202) from a faked API: the version after each name, "Update to x.y.z" only
where magpie knows how the CLI was installed, the rows' height kept, an
update clicked with the view scrolled (busy, then the new version, the page
left where it was), a failed one giving its reason and the pill back, and
the words in Chinese. Nothing is installed.

`panel-profiles.test.cjs` saves a profile in the tray panel with the list
scrolled to its end: "＋ Save current" opens the name field beside it, the
list not moving, field and button in sight, one focus ring; the button then
reads Save and a click on it saves, as Enter does; an empty name keeps the
field; Escape closes it; in English and Chinese.

`profile-details.test.cjs` (#467) clicks a saved profile's chip, in the
window and in the tray panel with its list scrolled to its end: the details
open, applying nothing and leaving the chip where it was on the screen; they
list each agent by name, its fields under their labels (an empty one as the
agent's default, one that reads as a key as dots, all four of Claude Code's
tiers, one left empty as following the main model and which that is, #480)
and what the Library gives it; a second click closes them; their Apply applies the profile, once; ↻ and
× stay on the chip. In Chromium and WebKit, English and Chinese:

`profile-confirm.test.cjs` (#478), in the window and in the tray panel: a
chip's ↻ and × change nothing on a first click, reading "Overwrite?" and
"Delete?" instead, and act on a second; the question goes on Escape or when
left alone. The details' × closes them, the chip staying where it is; Escape
closes the details, then the panel's list, and only then hides the panel;
the list closed with the details open opens again on the chips alone; Apply
closes the details, the tray's list opening again on the chips, and their ×
closes them after it (#489). In Chromium and WebKit, English and Chinese:

```sh
node --test --test-concurrency=1 internal/gui/tests/profile-details.test.cjs internal/gui/tests/panel-profiles.test.cjs internal/gui/tests/profile-confirm.test.cjs
```

`profile-name-kept.test.cjs` types half a name in "＋ Save current"'s
field and in a profile's Rename, then puts the page away as a click in
another app does (the page's focus gone, the field's blur, hidden and
shown, the state read again) and back: the field is still open with what
was typed, and Enter saves or renames with it (gpt666666 on X: the tray
panel put away by a click in the browser lost it). A click in the page
still closes the field, and a save closes it. In the panel and the
window, all five languages at 360px and 440px, Chromium and WebKit:

```sh
node --test internal/gui/tests/profile-name-kept.test.cjs
```

`panel-routing.test.cjs` opens the tray panel's Routing tab: the gateway's
latest requests from a faked trace, newest first, each with its agent, the
model asked for, the provider and account it went to, the model that
answered ("served gpt-6-luna" on the one a vendor answered with another, not
on a dated name), a failure's status, and the time; today's calls and tokens
over them; the allowances' tab named Allowances. A click, with the panel
scrolled, asks for the window's Routing page on that request and moves
nothing; the window opened so has that request picked. In English and
Chinese.

`panel-routing-left.test.cjs` checks that the tray panel's Routing stage
starts every agent at its inner left edge, as the window's Routing page
does, with each agent's wire starting where its node ends (Will on
Discord: in a 440px panel Codex began 78px and Claude Code 42px in). With
panel-routing.test.cjs's requests at 380, 440 and 520px; the window's
agent is still 2px from its stage's edge. Chromium and WebKit, in every
language; `MAGPIE_ASSETS` selects older assets to see it fail.

`panel-routing-hover.test.cjs` checks that the tray panel's Routing tab
holds still under the pointer while a request is under way (windy on
Discord: hovering the requests flickered). The trace answers every 120ms
with the request's numbers moved, and then answered: the row under a still
pointer, the list, the stage's places, the head and Open Routing stay the
same nodes, the row stays hovered in every frame, and once answered that
row says where it went and a click opens it. Chromium and WebKit, in
English and Chinese; `MAGPIE_ASSETS` selects older assets to see it fail,
`BROWSER` and `LANGS` narrow a run.

`panel-routing-balance.test.cjs` checks that the tray panel's Routing
stage gives its agents a column as wide as its widest agent, with magpie
one gap past it as the providers are one gap past magpie (Will on Discord:
with Codex and Memory the agents' wires were about three times the
providers', and "Remote Magpie (Mac mini)" was cut at its bracket at
440px). The providers get the rest; a provider's name, with its computer's,
is kept whole at 440px and wider, and narrower it is cut only once its
account is gone. At 380, 440 and 520px; the window's Routing stage at 1100
and 420px is as before. Chromium and WebKit, in every language; `MEASURE`
prints the numbers, `MAGPIE_ASSETS` selects older assets to see it fail.

`panel-routing-pick.test.cjs` switches a Manual routing group's model from
the tray panel's Routing tab (#2489): only a Manual group of two or more
that is on gets a row, its picked member a button opening the app's menu
(no native select), a member no provider serves noted so. A pick posts
/api/groups/pick with the group's id and the member alone, and the row says
the new one; the picked one again posts nothing. At 440px, nothing runs out
of the panel. Chromium and WebKit, in every language.

`login-import.test.cjs` brings ChatGPT accounts in from CLIProxyAPI's auth
files: offered from the accounts list and from a browser sign-in under way,
the box says the refresh spends the file's sign-in, what is pasted is posted
as it is, and each account's outcome is listed, in English and Chinese.

`agy-launch.test.cjs` gives Antigravity CLI's row the square that copies the
command starting agy on magpie: the command in its tooltip, a click copying
it with the page left where it was, none on other agents, in the tray
panel's opened row too, in English and Chinese.

`agent-connect-short-toast.test.cjs` connects Antigravity CLI on Windows
and sets it to another model, and connects Qwen Code with zsh's and fish's
profiles (keshen754041 on X): the status line says one short line, with
no profile paths or command, and a Details that opens the agent's own
Details, where why it is on that model, the profiles and the command for a
terminal open now are kept, selectable, with a Copy. A change whose words
fit a short line says them whole, with no Details. In the window at a wide
and a narrow width and in the tray panel, every language, both engines.

`currency.test.cjs` shows a cost in dollars by default and in yuan, at
magpie's cached exchange rate, once the Settings page's Currency row picks
cny (#212): the Usage page's total converts, the row's tooltip carries the
rate, picking it with the settings list scrolled well down moves nothing,
and the choice survives a reload — in English and Chinese.

`context-window.test.cjs` opens Usage's Context tab: each agent's score, its
grade and tags, its sessions counted one or many, the score bars toned by how
much of them there is; a refresh with the same answer keeps the pane; a
session opened draws its latest request's window in 400 cells without moving
the page, a cell hovered names its part and what is largest in it, and the
Tools tab of the contents lists only tools; nothing scrolls sideways — in
Chromium and WebKit, in English, Chinese, Japanese and German, at 1100px and
420px. With the state answering after the history, the cards drawn by the
agents' ids take their names once it is in, though the history is the same.

`context-upstream.test.cjs` draws supermc5657's request (Discord: Pi through
the agy-cli plugin, 11.3K counted where Pi sent 1.5K): the legend shows Pi's
system prompt at 651 and its tools at 812, and the 9.9K the vendor counted
beyond them as Added upstream, in a plain grey that is no part's colour and
not the free cells'; its grid cells, its map tile and its legend entry open
no text, it is no tab of the contents, Pi's own parts still open, and the
state's tip says what was added upstream; nothing scrolls sideways — in
Chromium and WebKit, in all five languages, at 1100px and 420px.
`MAGPIE_ASSETS` selects older assets to see it fail; `BROWSER`, `LANGS` and
`WIDTHS` narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each card.

`sessions-workbuddy-chats.test.cjs` checks that WorkBuddy's chats without a
project, each in a folder named for the second it began, stand in one group
before the projects, told by the folder's path (a Windows and a WSL one
too), and that no other agent's sessions join them.

`sessions-context-line.test.cjs` opens a session's details on the Sessions
page (liang_yongxiang on Discord): one the gateway sent calls of asks
`/api/context/session` once, with its first and last, and draws a Context
line, a point a request telling its share of the window and the fullest
share beside it, toned; a point clicked opens that request in Routing with
its card; one the gateway kept no prompt of, or never saw, has no line, and
the second isn't asked; opened again it is drawn without asking — in
Chromium and WebKit, in all five languages, at 1100px and 420px.

`tray-usages.test.cjs` picks several of the Usage page's cards for the menu
bar in Settings: the menu keeps open as Codex and Claude Code are ticked
beside Copilot, posts nothing till it closes and then the three once, in the
menu's order; the pill reads "3 subscriptions"; a menu opened and closed
unchanged posts nothing; a save of another setting keeps them; Off unticks
them all, closing the menu and the refresh row; no row has a left-border
stripe and no click moves the page; in English and Chinese.

`tray-logos.test.cjs` turns the menu bar's logos off and on in Settings: on a
Mac with a card in the menu bar the Menu bar logos row shows On by default;
Off posts `trayNoLogos: true`, a save of another setting keeps it, On posts it
back; the row has no left-border stripe, no click moves the page, and there is
no row with no card picked nor off a Mac; in English and Chinese.

`tray-bird.test.cjs` turns the menu bar's magpie icon off and on in Settings:
on a Mac with a card in the menu bar the Menu bar magpie icon row, under the
logos row, shows On by default; Off posts `trayNoBird: true`, a save of
another setting keeps it, On posts it back; no click moves the page, and there
is no row with no card picked nor off a Mac; in English and Chinese.

`tray-activity.test.cjs` turns the menu bar bird's requests in progress
off and on in Settings (normalcoder_ on X): on a Mac the Tray icon shows requests
in progress row, under Click the tray icon to, shows On by
default with a plain label and no description line; Off posts
`trayNoActivity: true`, a save of another setting keeps it, On posts it
back; a file with it off reads Off, and the row is hidden off a Mac. In
every language at 980px and 420px on Chromium and WebKit; `BROWSER` narrows
a run.

`tray-cell-click.test.cjs` checks menu-bar quota navigation in the panel
and main window: selecting Allowances/Overview, scrolling to and highlighting
the matching account or balance, and keeping a click pending while quotas
load. It checks that the panel loads Wails so native ExecJS can run.
A focus-triggered redraw preserves the remaining highlight animation in both
panel and main window. It expands and remembers folded target accounts,
disables panel-header dragging,
and cancels navigation after five seconds or a purposeful user scroll.
It runs in English and Chinese on Chromium and WebKit, with a mocked API. Run with
`node --test internal/gui/tests/tray-cell-click.test.cjs`.

`panel-arrange.test.cjs` opens the tray panel's Allowances tab at 440px with a
subscription hidden in the settings: it has no card and the foot says one is
hidden. *Arrange* keeps the page where the reader scrolled it and lists a row
a subscription in the shared order, with the note that hiding is the panel's
only; the grip by a logo shows on hover only, and no row has a left stripe or
runs off sideways. *Show* and *Hide* post `panelHidden` without moving the
page, a failed save is put back, Alt+arrow and a drag by the logo post the
`order`, and *Done* draws the cards in it. A menu bar cell for a hidden
subscription still opens its card until the panel is put away, and the Usage
page keeps the hidden card in the same order. It runs in English, Chinese,
Japanese and German on Chromium and WebKit, with a mocked API.

`usage-drag-long.test.cjs` gives the Usage page a provider with a long
unbroken name and forty windows, a card taller than the window (kokodayoxie
on X). Nothing runs out of a card or the page sideways, the name ends in an
ellipsis with the whole of it in its tooltip, and held at the view's foot
the card scrolls the page to its end and stops there, then back to the top.
The long card and its neighbours, dragged up and down past each other with
the edge carrying them, land in the slot shown and leave the rest where
they were shown, with the page where they were let go. A Remote magpie's long provider box, and the panel's
Allowances rows when arranged, stop at the edge too. Chromium and WebKit,
every language, at 1100px and 420px; `MAGPIE_ASSETS` runs it on older
assets, and `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`usage-order-sticks.test.cjs` checks that a Usage card dragged to a new
place stays there (义博Bioinfo on Discord: the cards jumped back). A card
dragged while the window's state read, asked as it came to the front, is
on its way stays where it was let go when that older read comes in and
the page is drawn again. The card made for a provider another is merged
into (Merge into…) lands where it was let go, dragged up and down, and
stays there drawn again and opened anew. Chromium and WebKit, every
language, at 1100px and 420px; `MAGPIE_ASSETS` runs it on older assets,
and `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`TestTrayCellClickReleasedPanel` (darwin, cgo, GUI) runs a separate AppKit
process with an isolated config and a minimal page: a quota click recreates
the released panel, queued ExecJS selects the account once Wails is ready,
the next click closes it, and another release can be reopened and focused.
It requires a macOS graphical session and does not start the magpie backend
or create a status item. Run with
`go test ./internal/gui -run '^TestTrayCellClickReleasedPanel$' -count=1`.

`text-size.test.cjs` checks the Settings page's Text size row (100, 110,
125 and 150%): a pick posts to /api/settings/text-size without scrolling
the page, stays picked after a reload (boot.js carries it, and the page's
`--zoom` has it before the first paint), and a save of the other settings
leaves it be; Ctrl/Cmd + = and − step through the sizes and 0 goes back to
100%, in the window and the tray panel, the other modifier doing nothing.
The zoom is the webview's, so here it is as a browser zooms: the smallest
window at 150% (840×630 points) is 560×420 CSS pixels at a device scale of
1.5, and no view (nor the panel at 150%) runs off to the side, the Mac
header still 50 points tall for the traffic lights. At 150% in a 1440×900
window scrolled down, a click on 100% (the window then 1440×900 CSS pixels)
leaves no `.view-room` and no blank under the page, nor scrolls it beyond
the browser's own fit (#911). English and Chinese, light and dark;
ARTIFACT_DIR gets screenshots at 100% and 150%.

`web-text-size.test.cjs` checks the same row in a browser tab (`magpie
web`, WeltAn_X on X), where the size is the browser's own: shown in all five
languages with its tooltip, at 100% though the app's is 150%; a pick zooms
the root (webzoom.js), is kept in localStorage and applied again before
app.js on a reload, never posts to /api/settings/text-size, and Ctrl/Cmd
+ − 0 are left to the browser. At 150% the language menu opens at its
anchor and inside a 1200px and a 420px tab, and a point read on the page
finds what is drawn there; at 125% a 1200px tab loses the sidebar (960 CSS
pixels, under 1024) and gets it back at 100%; at 150% no view runs off to
the side at 840px or 420px. English and Chinese for those, light and dark;
`MAGPIE_ASSETS` selects older assets, ARTIFACT_DIR gets screenshots.

`settings-groups.test.cjs` puts the Settings page's warm-ups and check-in
under a tab per service (#124): Codex, Claude Code and WorkBuddy tabs where a
heading would be, in the Usage part after its list, Codex's picked to
begin with and each showing its rows alone, named without the service; the
last warm-up and today's check-in still on the short lines, no left-border
stripe; a daily warm-up's time field only while it is on; each control
posting the setting it did and a tab posting nothing, with the page scrolled
and left where it was; the arrows, Home and End along the tabs; a tab picked
at the page's very end (a shorter card, then a taller one) leaving the tabs
where they were; the tab remembered across a reload, Codex's shown when the
remembered WorkBuddy one is gone; the WorkBuddy tab only with an account
signed in; in English and Chinese.

`settings-draw-once.test.cjs` reloads on every Settings tab, in the app and
in magpie web, with the settings read taking 400ms and each module 120ms,
and reads every frame (chen on Discord: General's labels showed a few
tenths of a second before their switches and pickers): no row shows its
label with nothing beside it, no row comes in after the tab first showed,
and the modules that draw General are asked for beside the settings read,
not after it. English and Chinese, Chromium and WebKit; `MAGPIE_ASSETS`
selects older assets to see it fail.

`settings-search-once.test.cjs` types in Settings' search and compares the
whole page after each letter with what a search that keeps nothing draws,
with rows renamed, added and taken away between letters: the same, in five
languages. A letter runs one search, and writes only the marks and results
that change. Chromium and WebKit.

`settings-off-on-order.test.cjs` opens every Settings tab, in the app and
in magpie web, and reads every segmented control on it (LeiCheng42 on X:
On always on the right): one with Off, Paused or Hide has it first (after
only a default Automatic, as Proxy's Auto | Off | Custom), and On or Show
after it. Gateway read On | Paused and Gateway mode Automatic | On
| Off before. All five languages, Chromium and WebKit; `MAGPIE_ASSETS`
selects older assets to see it fail.

`settings-sections.test.cjs` checks the Settings page in parts (#471): a tab
list at its top — General, Usage, Network and sharing, Models, Privacy,
Observability, Sync and backup, About — each tab showing its part's rows
alone, posting nothing and leaving the page and the tab where they were; a
part's controls still posting what they did; one tab in the Tab order and
the arrows, Home and End along them; the part kept in the address
(?view=settings&tab=…) across a reload, out of it on another view, and
remembered for Settings opened again without one; a link to a part opening
on it. The tabs fit, on a line more where they must, in the 560×420 window
at 100, 110 and 125% and in magpie web on a phone, nothing running off to
the side. Chromium and WebKit, English and Chinese; ARTIFACT_DIR gets a
screenshot of each size:

```sh
node --test --test-concurrency=1 internal/gui/tests/settings-sections.test.cjs internal/gui/tests/settings-groups.test.cjs
```

`segs-press-redraw.test.cjs` presses a Settings option, redraws the page
(`renderSettings()`, as a save's answer does) while the button is held and
lets go on the same spot: Lightweight mode → On is posted once and shown on.
Dragged off to the other option, or to the same option of another control,
nothing is posted, and a plain click is posted once, not twice. Drawn
again once more after it is let go and before the click that sets off,
as Browser access is when the answer to its state comes then (#3922),
On is posted once. It then
presses every option control on every Settings tab (49 in English, the
warm-up, check-in, sync and local network ones included) the same way and
checks that the control drawn in its place is clicked once on the same
option. Without the fix no click comes at all. A tap through the redraw is
posted once, not twice (Chromium only: Playwright can't hold a tap in
WebKit). A list of rows, each with its control, drawn again with a row gone,
come in or moved above the pressed one picks nothing, whether its rows have
`data-*` or not, and picks the pressed option when drawn again the same.
Settings › About is drawn anew on each redraw. With the reader wheeled
to its foot, in a window sized so About runs some 50px past it, an
option pressed through a redraw is clicked once, the page is as tall at
the redraw's first layout as before, and it doesn't scroll (#8061:
Download source's line, drawn a moment later, left the page 25px shorter
for a frame). With navigator.platform faked as Win32 and as MacIntel,
a redraw draws every visible control on each tab anew at once, Windows'
tray icon number and the Mac's menu bar Claude logo (traywindows.js)
among them (#6990). Those cases in Chromium and WebKit, English, 900px
wide; the rest in Chromium and WebKit, English, Chinese, Japanese and
German, 900 and 440px wide:

```sh
node --test internal/gui/tests/segs-press-redraw.test.cjs
```

`segs-glide.test.cjs` records every thumb on Settings → General frame by
frame while Lightweight mode is clicked. General is opened from another tab
first (drawn while hidden): every thumb is under its option, and those under
Advanced once it is opened. A save whose
answer comes back mid-glide, one answered at once, and one with the page
drawn twice more on the way each move the clicked thumb one way only, never
back, and end under the option, while every other thumb on the page doesn't
move at all; a refused save glides it back to Off. The click doesn't scroll
the page. Before the fix the redraw restarted the glide from Off and every
thumb on the page grew in from the left on the first save. Chromium and
WebKit, en, zh, zh-TW, ja and de, 900 and 440px wide (`THROTTLE=4` slows
Chromium's CPU):

```sh
node --test internal/gui/tests/segs-glide.test.cjs
```

`thumb-pressed.test.cjs` presses every tab of the header and every Theme in
Settings for 0, 40 and 250ms: the thumb comes to rest at the same place. An
option is drawn smaller while it is pressed, and the thumb was up to a pixel
off after an ordinary press. Chromium and WebKit, English and Chinese:

```sh
node --test internal/gui/tests/thumb-pressed.test.cjs
```

`thumb-reduced-motion.test.cjs` clicks the header's tabs, a switch in
Settings, the tray panel's tabs and the icon rail of the model picker, with
motion allowed, reduced by the system and reduced in Settings. Reduced, no
movement starts on the pill and it is under the pick at every frame;
allowed, it glides once, for as long and on the curve it had. Chromium and
WebKit, six languages, 900 or 440px and the panel's 420px. `MAGPIE_ASSETS`
selects older assets to see it fail.

`update-check.test.cjs` checks the version row: the button stays, dimmed,
through a check, a second click asks nothing, and the answer puts it back.
A read still out cannot draw "checking" over that answer. A row drawn again
while the check runs keeps the button and catches up when the check answers.
A failed check gives the button back, and a check already under way shows
the button without starting another. The page stays where it was. English
and Chinese.

`update-wait.test.cjs` checks a restart to update with the gateway busy
(#577): Settings → Version says what is in flight (requests, Claude Code
turns awaiting tool results), Restart to update then waits with "Restart
now" and "Cancel", the counts follow the gateway, a wait that ran out says
so, and with nothing in flight the click restarts at once. The header's
Update pill waits on its click and restarts at once on the next (not on a
double click's second half). No click moves the page, no coloured left
border. English and Chinese.

`refresh-page.test.cjs` checks the header's refresh reads again what the
page shown draws (#844): on Agents it looks for the agents again (one just
installed shows, and leaves Install another agent), on Usage it reads the
allowances afresh, on Providers it refreshes the model lists. It never looks
for a newer magpie (Settings › About's Check does), its tooltip says what it
reads, and no click moves the page. Window and panel, English and Chinese.

`update-hide.test.cjs` keeps the header's Update pill away when asked (Wang
Hsiaohi on Discord): its ×, shown with the pointer over the pill, hides it for
that version, through a reload, until a newer one is out; a right-click does
the same. Settings → Update button says which version it is hidden for, with
Show again, and turns it off for good; the version row still offers the
restart. No click moves the page. Panel and window, English and Chinese.

`phone-update-pill.test.cjs` measures magpie web's header on a phone (rigentei
on X: the downloading pill pushed Settings off the edge): with the Update pill
in every state, a plugin's page at work and Back beside it, at 320 to 768px,
in every language, light and dark, and in light before `phonetop.js` has
loaded, each button is inside the window, over no other and takes its tap. The
pill at work is a ring with the percent, whose number is inside it up to 100%,
whose words stay for a screen reader, and which doesn't turn under reduced
motion; nothing in the header moves as the percent and the speed change.

`update-download-percent.test.cjs` checks the Update pill while a failed
update downloads again (inaction on Discord): with the size known and
nothing in yet it says 0%, with no size "Downloading…", then the percent —
never NaN, which it said while the answer left `done` out. The click doesn't
move the page. English and Chinese.

`update-auto.test.cjs` checks Settings → Automatic updates (#472): on, every
6 h, with nothing set; Update check interval saves 30 min, 1 h, 6 h or 24 h; Off is
saved and kept through a reload, the interval staying in place, dimmed, for
when it is on again; the version row, not asked yet, says automatic updates
are off and its Check asks the backend. No click moves the page. English and
Chinese, Chromium and WebKit.

`add-sheet.test.cjs` opens the Providers page's add sheet as quiet rows:
Subscriptions, Vendors, Relays and On this machine, each with its word on
what it is; rows with no border, no second line and no overflow, three to a
line at 900px; an added provider not faded but marked by a small green dot
after its name, a grey count only past one account (the Claude subscription's
2); short names with the full name, plans and host in the title; a vendor's
global and China presets one row with no tag, the regions' hosts in its
title, its editor picking the region with the key typed kept; the custom provider a line at the foot,
gone while searching; the dialog growing out of the row clicked on a spring
and folding back into it on close, the focus back on the row it came from;
Duplicate and Add another opening a new editor with no sheet, cancelled back
to the list; the search's Escape emptying it and never hiding the tray; in
English and Chinese.

`add-below.test.cjs` checks that the same catalog is under the Providers
page's own list, reached by scrolling on (the owner: Partners were seen
only behind Add provider): its heading, sections in the sheet's order with
Partners first, Custom provider and Import… inside it, no second search
and no sideways scroll; no partner counted or its news ended before its
tile is scrolled to, each counted once then, not again when drawn again,
and again on another visit to the page. A tile opens its editor with the
page where it was and gets the focus back; the page's search narrows it,
and it goes when nothing matches, while selecting, with the sheet open and
with no provider added. Every language, at 1280px, 900px and 420px, in
Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to see it fail,
`BROWSER` narrows a run.

`plugins-ask.test.cjs` checks that a search of the Providers page ends in a
row to Plugins on the same words, under the list and its catalog and last in
the add sheet, whatever was found; that it is the only way there, keeps the
focus over a redraw, cuts a long name short, and isn't there with nothing
searched for or while selecting. Every language, Chromium and WebKit, at
1280, 900 and 420px, with the API faked. `SHOTS` keeps screenshots.

`add-below-fold.test.cjs` checks that the catalog under the list folds by its
head: open at first, only what comes after the partners folded, the choice
kept over a reload and a redraw, with the focus on the head and no motion; a
search, a sign-in under way and Add provider show it and leave the choice
alone; the pressed head stays where it was, or the page shows its end where
that would leave the window nearly blank. Every language, at 1280px, 900px
and 420px, in Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to
see it fail, `BROWSER` narrows a run, `SHOTS` keeps screenshots.

`add-glide.test.cjs` presses Add provider and follows the page down to that
catalog, frame by frame, on a clock of its own, so a busy machine changes
nothing: no sheet, never back, no leap, soft at both ends, under a second,
and at rest with the catalog's head under the page's held one or at the
page's end. A late frame is a pause; a wheel, a press or a scroll key takes
over; a second press of the button leaves the way, frame by frame, as a
single one's; a row that grows on the way is glided over; the partners' light waits for the landing; the next Tab is the
catalog's; reduced motion goes there at once; a search with nothing to add
is put away, or carried to the sheet when it finds no provider either.
Every language, at 1280px, 900px and 420px, in both engines. A test about
the add sheet opens it with `openAdd` (`reader.cjs`).

`own-signin-remove.test.cjs` opens the Kiro subscription's accounts with
kiro-cli's own sign-in behind one of magpie's, then alone and first: its
Remove is there both times, its title saying magpie only hides it and it
shows again when Kiro signs in anew, and it posts login/forget; magpie's
own account in use first has no Remove; in English and Chinese.

`saved-signedout-remove.test.cjs` shows Claude Code signed out with two
accounts saved in magpie: the Providers line naming them has Remove, whose
dialog lists them; Cancel and Escape post nothing, Remove posts
login/forget once per account and the line goes; in English and Chinese.

`codex-signout.test.cjs` opens Codex with one account (mamba on Discord: it
couldn't be removed while Codex was signed in to it): its row has Sign out,
asked in the app's own dialog; Cancel and Escape post nothing and go back to
the editor, Sign out posts login/forget and says so. The account's allowance
read, held till the question is up and then answered, leaves the question up
(#3943), and one Escape goes back to the editor with the allowance drawn in.
With another account saved the one in use has no Sign out but Remove, which
posts login/forget (vincentzhang1_55530 on Discord: magpie signs Codex in to
another account first), and a signed_in refusal is said in the reader's language. Claude Code
signed in to one of two accounts has Remove too (StringKe, #4532); signed in to
its only account it can be signed in to (the other a setup token) it has neither
Remove nor Sign out and says why in zh, zh-TW, ja and de, and a signed_in_only
refusal is said in the reader's language. No select, no left border, the page
doesn't move; in English and Chinese.

`nokey-editor.test.cjs` opens two local Ollama providers saved with no key,
one from the preset and one custom, as /api/providers gives them: a click
on each row opens its editor (the key box saying one is optional) and
nothing throws, where the row only toggled. A plugin's provider (base
plugin://codearts) has no link in its editor's head, where it said
"codearts ↗" and opened https://codearts (Lemon on Discord), while the
Ollamas keep theirs; in Chromium and WebKit, English and Chinese.

`editor-short-window.test.cjs` opens a provider's editor with 40 models in a
short window (800x500, 600x420, 420x340; 悠悠哥 on Discord: a small window's
WorkBuddy editor stopped part way down its models): the dialog fits the
window with its head and Save in sight and uncovered, and the wheel held
over the model chips runs them to the last one and then takes the editor's
body on to its end, where the chips' held ends stopped it; the page never
moves. In Chromium and WebKit, English and Chinese.

`editor-quota-quiet.test.cjs` holds a subscription's allowance read
(/api/login/usage) while its editor opens, then lets it answer, empty and
with meters, in congee949's fixture (#3492: five accounts, 16 models,
1960x1015): the editor drawn again for it keeps the dialog at opacity 1
and its top in every frame, its body's scroll and the focus, where the
whole dialog played its swap from opacity .5 and 2px down. Codex's only
account's Sign out, and Cancel back to the editor, still play the swap.
In Chromium and WebKit, English and Chinese.

`group-from-model-add.test.cjs` opens the Routing page on a new group made
from a model (?newgroup=, as "Make a routing group of it" does; 悠悠哥 on
Discord: "Hy4 preview" did nothing on Add in a small window). Each label
sits beside its field, where a hidden classifier's empty cell put Levels'
label at the right and its choices under the labels; the wheel reaches Add,
uncovered, and Add posts the group, where its draft had no fast members and
Add threw. A save the server refuses shows its error in sight, the editor
stays, and a second Add is posted, where the button stayed busy. At 600x420
and 1000x700, in Chromium and WebKit, English and Chinese.

`group-pick-filter.test.cjs` covers a group's Add a model picker and the
filter over the routing groups (#907; PAMI on Discord). A model in the group
with its reasoning fixed (a/two:max) is a ticked row of its own, and a click
takes that member out; the model's own row under it is not ticked. A model
that is in other groups names
them, and the whole note shows on hover. The filter keeps the groups whose
name, id or models match every word typed, and the keyboard stays in it.
When nothing matches it says so, and Escape clears it. The page never moves,
and there is no select or left border. In Chromium and WebKit, English and
Chinese.

`group-member-again.test.cjs` covers adding a model to a group a second
time at another reasoning (visamzh on X: gpt-6.2-sol at high and at xhigh).
With sol in the group at xhigh, the picker lists that member ticked and sol
itself not; a click on sol adds it again, its reasoning is fixed at high, and
the save sends both members. A group read with sol at two levels keeps both
rows and sends both back. It fails on the picker that took the model as its
member at a level. In Chromium and WebKit, English and Chinese.

`old-webkit.test.cjs` holds the page to Safari 15.0, the WebKit macOS 12 can
have (#220: a regex lookbehind in app.js, a syntax error before Safari 16.4,
left the panel with its headings and nothing working). Every script in
`assets/`, the built-in plugins' under `assets/plugins/` among them, is parsed (with the Babel parser Playwright bundles) and may have
no regex lookbehind, v flag or modifiers, class static block, decorator,
import attributes or `using`, in a literal or `new RegExp("…")`; no built-in
newer than 15.0 (`.at`, `findLast`, `structuredClone`, `Object.hasOwn`,
`toSorted`, Set methods, `Object.groupBy`, `Promise.withResolvers` …) unless
`compat.js`, loaded before the rest, fills it in; the styles no `:has()`, no
`:focus-visible` in a list with other selectors, no nesting or dvh units, and
container queries, `subgrid` columns and a `color-mix()` custom property
only with an `@supports not (…)` fallback in the same file. Then, in WebKit
with those built-ins deleted, the panel's tabs and the window's pages are
drawn with no page error. It cannot run an old engine, so syntax is judged
by the parse, not by running it.

`add-button.test.cjs` keeps the Providers page's "Add provider" filled in the
theme accent at the top-right of `#pvHead`; the add sheet swaps the page in
place (`.pv-adding`) to `#addSheet` with a "Back to added" button (`#pvBack`)
at the leading edge so only one search box is ever on screen; a 0-match list
search carries into the catalog search; opening and closing an editor keeps
every logo intact; returning via `#pvBack` or Escape restores the list's
saved scroll position and focuses "Add provider" with no blank room left;
first use and removing the last provider open Add mode cleanly without a back
button; and a new partner's dot shows in the button's text colour; in both
engines, English and Chinese, wide, app-sized and narrow.

`provider-back.test.cjs` is the way back from what opens under Providers
(chen on Discord): beside the sidebar the header's path names the Add sheet
or the provider whose editor is open, and its "Providers" closes it; the
editor's head leads "‹ Providers" back to the list, or "‹ Add a provider"
back to the sheet it was picked in; Back (Command-[ or Alt+←) closes the
sheet; in both engines, every language, wide and narrow.

`web-back.test.cjs` is a browser's own Back in magpie web (jimlee0824v2 on
X: on Android it closed the installed web app at once): it closes a menu, a
session's conversation, a request's page, the provider editor, a routing
group's editor, Import and picking several before it goes to the page
before, and only on the first page leaves; unsaved changes ask as on Escape,
and Back on the question keeps them; Forward opens nothing; a reload keeps
the page and the way back; `?view=…&tab=…` and a `#place` open as before; a
list's scroll is where it was; a browser that passes over several entries at
once still goes one step; and the app's own window adds no history and
doesn't load webback.js; on a phone and at 1180px, both engines.

`usage-ledger.test.cjs` opens the Usage page's Requests, a row per request
from a faked `/api/usage/requests`: the columns, the model asked for, the
provider and account, the model sent, "gpt-6-luna" amber by the one a vendor
answered with another model and plain on a dated name, a failure's red dot
and 429 and its agent, on another computer whose magpie passed it on, as
"Codex · via office-mac", the totals over them. Older and Newer page through 130 requests
with the pager held where it was; the agent, Failed and search filters and
the period ask the server again from the first page; Export CSV posts the
filters shown with no page and says where the file went. At the window's
narrowest (560) the table scrolls in its box and no tab scrolls the page
sideways; no left-border stripe; in English and Chinese, light and dark.

`usage-ledger.test.cjs` also follows a request from Usage to its routing
story and back to every usage row sharing that route ID. It checks archived
routes with no live gateway, cleared history, rows recorded before IDs were
kept, clearing the route filter and exporting it, in Chromium and WebKit,
English and Chinese.

`sessions-overview.test.cjs` checks the Usage page's Sessions overview: six
figures (sessions with their median and p90, tokens, cost, cache read, active
time, projects with the top one's share), the range as bars up to 100 days
and a calendar past them, counted in tokens, cost, sessions or active time
(active time off while a model is picked), the week by hour in the local
time zone, projects and models as bars that filter without moving the page,
and the top sessions opened in place from their files; nothing overflowing
at 1100 or 560 wide; in English and Chinese. It also checks the heatmap by
messages and output tokens, the session shape by messages, minutes and
autonomy (remembered, the page left where it was), tool use (the top tools,
their kinds and weeks) and the top skills with their last use, agents and
projects.

`sessions-bar-names.test.cjs` checks the Sessions overview's bar rows
(projects, models, tools and skills: a name, a bar, figures): at 1600 wide
every long name is shown whole, each card's bars start at one place and are
at least 5em, at 420 wide the long names are shortened while no bar is under
5em and nothing runs past its card, and wide again the names are whole; in
Chromium and WebKit, English and Chinese.

`usage-tab-scope.test.cjs` checks that each Usage tab says at its top what
it counts (Langanpaibian on X took the tabs' different totals for a bug):
the Overview's line has a way to Requests › not through magpie, which opens
that cell lent, so the Requests are whole again once left; the Sessions say
it over their figures and no longer in the foot; an empty Overview says it
once. In all five languages at 1180px and 420px on Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `LANGS` and `WIDTHS`
narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each tab.

`usage-annual.test.cjs` opens Overview and checks that the year is read
on demand. The entry shares the totals' colors and fits on one line
above the desktop allowance cards, with a taller target on a phone.
It follows the chapters and calendar, checks the poster's cost
and tokens, the named preferences, a time range across midnight, cache and
privacy switches, language, aspect ratio and PNG handoff. It also enters
from the tray link, switches years with only memory searches, and tries
sessions alone, an unpriced call and an empty year. It closes the player
while its first read is held and retries an unread ledger. Chromium and
WebKit in Chinese, English and German. `ARTIFACT_DIR` keeps images and
`ANNUAL_VIDEO=1` also exercises the twelve-second recording on engines
with an encoder.

`usage-recap.test.cjs` checks the compact year in review (0x0717_ on X
asked for a 2026 recap). The chart beside Play recap opens a sheet of the
year's calls, tokens, cost and days used with the busiest day, where its
calls begin and end, and the models, agents and providers with the most
tokens, lined up as the Overview's lists and under their names when
narrow. The year before is a switch away and, with no priced call, shows
no cost tile; Escape and Close close it; a year with no call says so; the
page asks nothing of another address. In all six languages at 1180px and
420px on Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to see
it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run, and `ARTIFACT_DIR`
keeps a screenshot of each.

`usage-cards-steady.test.cjs` opens Usage › Overview with eight allowance
cards, most still being read (`X-Magpie-Reading`), wheels down and back up
to a card in the middle, then lets the reads and the curves' history in
400ms apart. The card being read must not move a pixel in any frame;
opened again with the heights known, no card in sight may move. All five
languages, 1100px and 420px, Chromium and WebKit; the API is faked.
`MAGPIE_ASSETS` selects older assets for the failing comparison.

`usage-columns.test.cjs` checks how many Usage cards stand side by side
(VIDDsys39 on X): two that fit at 260px do from 560px up, a tall one beside
a short one too, and Settings › Usage › Advanced › Allowance card columns
keeps 1 to 4 at 560, 700, 980 and 1400px, each name in sight, a narrow
card's windows one under another and nothing past a card; two at most in
magpie web at 390px. The pick is saved, kept by another setting's save and
redraws the cards. Chinese and German for the cards, six languages for the
row, Chromium and WebKit; the API is faked. `MAGPIE_ASSETS` selects older
assets for the failing comparison.

`usage-quota-head-fit.test.cjs` checks Usage's Allowances head at 900px and
420px on desktop, in all five languages and both engines, with a single
DeepSeek balance card and with Used/Left present (#8175). The Cards/Table
switch, Mask and the other controls stay in the window and take clicks, and
the page, view and head do not scroll sideways. `MAGPIE_ASSETS` selects older
assets for the failing comparison.

`usage-sessions-agents-fit.test.cjs` checks Usage › Sessions with 15 agents
(#929): the agent filter is a menu button like the model and folder ones, no
segment per agent; at 860 and 560 wide nothing scrolls sideways and the three
filters sit on one line inside the window; the menu lists "All agents" and
every agent, the most used first, a few letters narrow it, a pick shows on the
button and stays checked when the page is drawn again, and "All agents" clears
it. One agent in range leaves the filter hidden. Chromium and WebKit, English
and Chinese.

`usage-unpriced-names.test.cjs` checks Usage › Sessions where an agent
recorded tokens under no model name (tony on Discord: the cost's note read
"未计入：，没有已知价格"): the cost header's note, a session row's cost note
and its models name it "a model with no name", with no blank where a name
goes; in Chromium and WebKit, English and Chinese.

`usage-unpriced-sum.test.cjs` checks that Usage's sum says how many calls it
couldn't price (#1856): Overview's and Requests' heads read "2 calls
unpriced" beside the sum, or alone when none was priced, Overview's calls
tile counts them, and Sessions says how many models. From 360 to 1240 wide
the count and the sum stay whole and the page never scrolls sideways; in
Chromium and WebKit, in every language. `MAGPIE_ASSETS` pointed at older
assets shows it failing.

`usage-price-like.test.cjs` checks that a model a relay renamed
(Kelen_Yc on X: gemini-4-neon-cc-format, unpriced) can be counted at a
known model's price from its Set price… sheet: the likeliest model is
offered with its price, one click POSTs `{model, like}`, Other model…
searches the priced models (by id or name) in a menu over the sheet, the
sheet opened again says which model it is counted at, Restore default
takes the link away, and a model with a list price is offered none of it.
At 420 and 1100 wide, in every language, Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS`
and `WIDTHS` narrow a run.

`usage-price-sheet-layout.test.cjs` checks a model's Set price… sheet
lays out one row under another (Kelen_Yc on X: hy4std's "Use the price of
hy4" took the editor's name column, its price drawn over its words and
the unit line, Other model… alone at the left and the boxes beside it).
The offer, its price and Other model… share a row across the sheet, the
four boxes run its width with each name over its box, nothing the sheet
draws is over anything else, and a model with a list price (no offer) has
its boxes in the same places. Every language, Chromium and WebKit, at
1100, 560 and 420 wide; `MAGPIE_ASSETS` selects older assets to see it
fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run, and `ARTIFACT_DIR`
keeps a screenshot of each.

`usage-loops.test.cjs` checks that Usage says, per model, how many of its
replies magpie ended stuck in a loop (#1858): "2 looped" beside the model's
failures in the Overview's row and the Requests ranking, the ranking's
"Other" adding up those it holds, and nothing for a model with none. At 360
and 1100 wide the page never scrolls sideways; in Chromium and WebKit, in
every language. `MAGPIE_ASSETS` pointed at older assets shows it failing.

`usage-keys-fold.test.cjs` checks the Usage page's card of a provider with
many keys, each its balance (361 on Discord: an OpenRouter card listed every
key's): the first three are in sight, the rest behind "Show N more keys" at
its foot, the keys' sum in its head; the button opens them in place and
folds them again without moving the page, and is remembered across a
reload; DeepSeek's keys fold too, four keys aren't folded, a subscription's
accounts aren't keys, an unread key leaves the sum out, and at 440px nothing
is cut; in Chromium and WebKit, English and Chinese.

`usage-shared-balance.test.cjs` checks that keys found to read one account's
balance (`sharedBalance`, mimi on Discord: a site's three keys each showed
the account's $8.39 and its curve) show it once: one row with one balance
and one curve, "+2 keys" beside the key with the keys on hover, and the
head's sum counting the account once; a key with the same amount not found
to be that account's, and another provider's keys, stay their own rows, and
at 440px nothing is cut; two that may be one account's (`maybeShared`, #4413)
stay apart with no sum, and the account's balance is as the last of its keys
read it; in Chromium and WebKit, English and Chinese.

`upstream-status.test.cjs` checks the vendors' status pages on the
Providers and Usage pages (#971): with Anthropic's page saying its API is
down, the Anthropic provider's row and the Claude subscription's row and
usage card carry "API outage" beside the name, its title naming the part and
the incident; a click opens the incident and not the row; a relay serving
the same models, OpenAI (its page all well) and Moonshot (its page unread)
carry nothing, and nothing does once the page is well again; at 440px the
badge is whole (the name gives way) and nothing spills; in Chromium and
WebKit, English and Chinese.

`usage-accounts-fold.test.cjs` checks the Usage page's card of a subscription
with many accounts (Linx on X: twenty-odd on one plugin made a very long
card): of 22 WorkBuddy AI accounts the first five are in sight, the rest
behind "Show 17 more accounts" at its foot; of nine Trae accounts the one in
full and the one with the check-in switch stay in sight too; eight aren't
folded. The button opens them in place without moving the page, is
remembered across a reload and folds them again from the foot (the page
resting at its end, the button in sight); at 440px nothing is cut, folded or
open; in Chromium and WebKit, in English, Chinese, Japanese and German.

`sessions-calendar-fill.test.cjs` checks that the Sessions overview's activity
calendar fills its card: 118 days (17 weeks) at 1400 wide take over 90% of
it, the weeks before the range coming in as empty cells without tooltips, the
cells square and the month names over their weeks; at 1000 and 560 wide the
weeks before are fewer and nothing runs past the card, narrower still there
are none and the cells shrink, and wide again they come back; in Chromium and
WebKit, English and Chinese.

`usage-ledger-detail.test.cjs` opens the Requests tab's rows: a failure the
gateway logged shows its status and the vendor's error type in the row and,
opened, what the vendor said with the request's id and endpoint; a call read
from an agent's session file carries a "session log" mark, says "Succeeded" or
the error that ended it, and says in its details that the file records no
status; its models are the one asked for, the one sent as asked and the one that answered, its effort is there, and its time is about (≈) what the file's stamps tell. A click opens and closes a row without moving the page, Enter and Space
do the same, text selected in the details is not a click, and the rows stay open
when the list is asked for again; in English and Chinese.

`usage-ledger-bytes.test.cjs` checks that Requests says what a request sent
up and got back (faithleysath): a row's details name "Sent upstream",
"Received" and what DeepSeek's image files saved (#5407), a row from before
they were kept shows none of them, and a saving below 0 shows none. Under
the Requests card the period reads "↑ up · ↓ down" with the saving beside
it, and nothing for a period with no bytes. At 1180 and 420 wide nothing
scrolls sideways; Chromium and WebKit, every language. The old page.js
shows it failing.

`ledger-cache-tokens.test.cjs` (#1839) opens a request's details and finds its
tokens there at every width: in, out, cache read and cache creation, 0 said as
0 for a prompt that missed the cache, with what was written for an hour; a
failure that spent nothing has no tokens row. No click moves the page and
nothing spills out of the details; in Chromium and WebKit at 1100 and 390 wide,
in every language.

`own-requests.test.cjs` (#1839) tells magpie's own requests from the agents':
magpie's row among the agents and its ledger row carry the "magpie's own" mark,
the agent's don't; the account's and the model's rows say how many calls magpie
made itself, the other account's nothing; and the account's card says how many
of the period's requests were magpie's own, also when the summary comes after
the allowances. On the Routing page a classifier on a subscription's model says
every turn starts with a request to it, a group asking a subscription first
while picking the effort too says two, and one on a key says nothing. No click
moves the page and nothing is wider than the window; in Chromium and WebKit at
1100 and 390 wide, in every language.

`own-ask-setting.test.cjs` (freefcw on X) opens each of magpie's own requests
in the Routing page's context window, and the ledger's details: a translation,
a group drafted, an image description, a web search, a routing group's
classifier and Magpie Memory's reading each say what they were for in the
card's path and link where their model is picked or they are turned off
(Settings › Models › Advanced › Translation, … › Image recognition, the Routing
groups page, the Library's Memory tab). The translation's link opens Settings
on its row with the Advanced fold open. Nothing runs over; in Chromium and
WebKit at 1100 and 420 wide, in every language. `MAGPIE_ASSETS` points it at
another assets folder, to see it red on the old code.

`translate-ask.test.cjs` (freefcw on X: "不要擅自发起请求") opens the Plugins
page and the Library's skills with Translation not answered: one line over the
listings asks whether to translate them with the model the route names, the
descriptions stay as written and nothing is saved until an answer; Translate
saves `translateOK` and the descriptions are translated, Keep as written saves
Off and nothing is. In English nothing is asked. Nothing runs over; in Chromium
and WebKit at 1100 and 420 wide, in every language. Off picked in Settings
shows what was translated as written at once, an answer on its way included,
and Automatic translates it, also when the page was opened under Off (zh).
`MAGPIE_ASSETS` points it at another assets folder, to see it red on the old
code.

`skill-abouts.test.cjs` (GoldenLoaf12h on X) opens the Library's skills with
the market's translation already answered yes: a question of their own is over
the list, the descriptions stay as written and one request went; the yes saves
`translateSkills` alone and the rows are translated, the original in each
row's tooltip, the filter finding a skill by either, the skill's page with
Show original. What was sent is the descriptions and nothing else. A no is
kept, an answer that can't be saved and settings that can't be read leave the
originals, 200 skills are 11 requests behind the drawn list and a failure is
one, a project's card is translated too, and Settings' Translation row says
which it is and changes it. When they would go to another provider the
question comes back naming it and what was translated stays; an answer is
saved for its provider alone. In Chromium and WebKit at 980 and 420 wide, in
every language. `MAGPIE_ASSETS` points it at another assets folder.

`usage-ledger-chart.test.cjs` opens the Requests tab on what its requests add
up to: a strip of four totals (tokens, requests, cost, the cache hit rate),
then the trend of one metric — tokens, cost or requests — as columns by the
hour, each told apart by provider, agent or model and standing on the bottom
line in its hour's slot, beside a ranking of the same that is the chart's
legend. The pointer over a column shows what each had of it, over a ranked one
the others fade; a click on a provider or an agent in the ranking, or the
provider picker beside the agent's, lists only its requests while the ranking
keeps the others in sight; the metric and the split are remembered; a click
moves nothing. At 560 the ranking goes under the chart and the totals two to a
row, a wider window redraws it, a metric with no price says so, and with no
request listed there is nothing; in English and Chinese, light and dark.
The daily chart also checks selection, gray bars on other days, filtered rows
and CSV, an empty day, clearing a selection, keyboard input and resizing.

`usage-model-at-provider.test.cjs` splits the Requests tab's chart by "Model ·
provider" (inaction on Discord): one model at two providers is two rows of the
ranking, each named by both with the provider's icon and its own first token,
the faster first by Speed though fewer requests went to it. A click lists that
provider's requests of that model (provider and model both asked for), a click
again all of them, and the page doesn't move. English and Chinese.

`usage-chart-hover-split.test.cjs` checks the Requests tab's chart tooltip
after a while of polls (GoForceX on X: after the page had been open a while,
the hover showed nothing until a reload). On a faked clock the page polls for
minutes, the split goes to "Model · provider", and for each metric the
pointer over a column shows both providers' parts with no page error, and
the tooltip goes when the pointer leaves. Chromium and WebKit, all five
languages.

`usage-chart-axis.test.cjs` checks the usage chart's side labels, in the
window's Requests tab (1180 and 560 wide) and the tray panel's Usage tab (440
and 340 wide): for tokens, cost in dollars and in yuan, and requests, small and
large ("8000 万", "125 亿", "¥2000"), each label starts no further out than the
card's padding, as far in as the tabs above it, ends before the plot, and
nothing runs past the card or scrolls the page sideways; Chromium and WebKit,
English and Chinese.

`number-units.test.cjs` checks Settings' Number units (John on Discord): in
Chinese the Requests tab says a large count in K / M / B ("1.54B", an axis's
"80M") by default, as English does (#740); picking 万 / 亿 saves chineseUnits,
moves nothing on the settings page, and the totals and chart axis then say
"15.4 亿" and "8000 万" while the page stays Chinese, after a reload and in the
tray panel too, each label still ending before the plot. Every other count
follows (#476): the Overview's tiles and chart peak, the Requests summary
line, the Sessions tab's figures, and the panel's Routing "today", which turns
back to K/M/B when the setting does. In English the row is hidden and counts are
K / M / B anyway; Chromium and WebKit.

`panel-usage.test.cjs` opens the tray panel's Usage tab: the totals, a small
chart and a ranking of five at most for today, seven or thirty days, the
metric switch, and a click on a provider (or the picker) that switches to it —
its models then tell the chart apart. A click on a control in sight leaves the
panel where it is, Open Usage takes the window to that provider's requests,
and the window opened so has the Requests tab with that provider and agent
picked and an address without them. Nothing is cut off at 320, where the
totals go two to a row; available allowances keep their tab; in English and Chinese.
Daily bars select that day's totals and ranking while keeping the whole chart;
refresh and metric changes keep the selection, a period change clears it, and
clicking the selected day clears it too, including days with no calls.

`panel-heatmap.test.cjs` checks that the tray panel's Usage tab ends in the
recent weeks' heatmap (eiyuuzaki2333 on X): as many weeks as fit the card (at
least 20 at 440, 8 to 53), the last cell today and the first a Monday, square
cells inside the card with no sideways scroll, a legend of five shades whose
quiet one shows on the light panel's white card, levels that follow the tab's
Tokens/Cost/Requests switch with no new read, a tooltip with the day and its
value inside the window, and a provider picked in the ranking narrowing it
(`usage/heatmap?provider=`). The seasonal link above the period opens the yearly
player in Overview even with no heatmap. Dismissal lasts through January. Weeks with no call show no card. 440 light and
320 dark, in every language, Chromium and WebKit.

`usage-refresh.test.cjs` sets the Usage page's refresh period, with a clock in
place of time: every 5 s to begin with and no read before that, the picker's
five (off, 5 s, 10 s, 30 s, a minute), off reading no more, a minute reading at
its end and not at half of it, the button beside it reading at once, turning
while it does and saying when in its title, on Overview the summary and the
allowances too, asked for (`usage/quotas?asked=1`) as the allowances' own
Refresh did, with no second Refresh on the page and a title saying so (#486),
and the choice remembered by the next window; in English and Chinese.

`usage-ledger-content.test.cjs` opens the rows of the Requests tab on what was
said in them, read from the agent's session file when the row is opened: loading,
then the input and the output as parts (who said each, a tool's call with its
name), the reasoning and the agent's own context folded, a long part showing some
of itself and unrolling, what is left off a part or the whole said; a gateway
request is asked for by its session and the span it took, a call of a session file
at its own time; a request the files can't tell says why (no session, an agent whose
files aren't read, no such call); a row opened again, or the list read anew, asks no
more; the details fit the table's box at 560; in English and Chinese.

`usage-ledger-abort.test.cjs` narrows the Requests tab three times while
each read is still on its way (Vantiboo1ean, ~750k requests): the reads of the
page and of the heatmap no longer wanted are cancelled, not left holding the
browser's connections; Refresh pressed while the page is read sends no second
read and turns until that one answers; the newest answer is drawn and a
cancelled read is never said as an error; a refresh afterwards reads afresh.
Chromium and WebKit, at 1180 and 560. `MAGPIE_ASSETS` points it at an older
assets directory to see it fail there.

`shared-skills.test.cjs` opens the Library's Skills tab with skills found in
the user-wide `~/.agents/skills` (#227): one row for a skill there that
agents link or junction to, "shared in ~/.agents/skills/…" with those
agents' icons and no "differs in"; a link in the shared folder also saying
where it points; a copy of an agent's own still "differs in ZCode"; Bring in
saying it stays where it is and posting the name; in English and Chinese.

`library-toggle-status.test.cjs` opens the Library's Skills and MCP tabs
and clicks an agent's icon on a row (#332): turned on, the status says
"Written to DeepSeek Harness"; turned off again, "Removed from DeepSeek
Harness", and an agent that had it from the start turned off, "Removed from
Codex"; Chromium and WebKit, in English and Chinese, with `/api/plugins`
faked.

`import-all-skills.test.cjs` opens the Library's Skills tab with three skills
found in the agents: Bring in all beside "In your agents" posts every
name at once, the rows go and the toast says "3 skills are in the library
now", or names the one that couldn't be brought in, which stays listed; the
click scrolls nothing; in English and Chinese, with `/api/plugins` faked.

`every-skill.test.cjs` opens the Library's Skills tab with three skills and
three agents that take skills, and one that doesn't (#443): Turn all on
beside "In the library" posts the three agents with on, at once, and every
chip is lit; Turn all off asks in the page first (a browser dialog fails the
test), Cancel posts nothing, and its own button posts them with off and no
chip is lit; each button is greyed once there's nothing for it to do; the
clicks scroll nothing; Chromium and WebKit, in English and Chinese, with
`/api/plugins` faked.

`by-agent.test.cjs` opens the Library's Skills and MCP tabs with Copilot CLI
hidden on the Agents page but still given two skills and a server (#475): By
agent beside "In the library" opens a sheet of the agents that take them,
each with how many it has; the hidden one is tagged Hidden and has no Turn
all on, and its Turn all off posts it alone to `…/agents-all` with off and
leaves it listed with none; Codex's Turn all on posts Codex alone with on and
lights its chip on every row while Claude Code keeps what it had, and for
servers isn't offered again once the only one it can reach (not the SSE one)
is on; the clicks scroll nothing; Chromium and WebKit, in English and
Chinese, with `/api/plugins` faked.

`library-by-agent-twins.test.cjs` checks that agents reading the very same
skills folder or MCP file are one row by agent (xMopf7RF on X: Antigravity
and Antigravity CLI, both on `~/.gemini/config`, were two rows in Skills by
agent and MCP servers by agent). In both sheets the twins are one row,
"Antigravity · Antigravity CLI", titled with what its one switch is for,
counting what the shared file has; Turn all off and Turn all on post both
ids and say so under the joined name. The MCP router's Connect… sheet lists
them as one switch posting both ids, counted as one agent. Grok and Grok
CLI, with files of their own, stay two rows. Every language, Chromium and
WebKit, at 860px and 420px with no sideways scroll; `MAGPIE_ASSETS` selects
older assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run.

`remove-all-skills.test.cjs` opens the Library's Skills tab with three
skills, two kept by magpie and one linked from a folder of the user's
(#449): Remove all beside Turn all on/off is red, and asks in the page first
(a browser dialog fails the test), naming the agents that lose them, the two
folders that go to magpie's backups and the one only unlinked; Cancel posts
nothing; its own button posts every skill's name to
`library/skills/remove-all` once, and no row is left; the clicks scroll
nothing; Chromium and WebKit, in English and Chinese, with `/api/plugins`
faked.

`header-centre.test.cjs` sweeps a Windows window from 1270 to 560 points at
text size 100, 110 and 125%, with an Update pill waiting (emo172, #442): the
header's tabs never touch the buttons; whenever they aren't in the row
they're in the middle of the window, and the closer-together tabs are tried
there before the row; in the row they have as much room either side, give or
take the header's padding against the gap before the buttons; Chromium and
WebKit, in English and Chinese, with `/api/plugins` faked.

`header-fewer-tabs.test.cjs` leaves three pages out of a Windows window 826px
wide from Settings' own menu (煮酒 on Discord): the header is fitted again, so
the six tabs left stand in the middle, and all of them back stand as they
did; and at each width from 1000 to 560 tabs left out or put back, a
plugin's page's among them, stand as a fresh fit stands them; Windows and
Linux, Chromium and WebKit, in English and Chinese.

`header-mark.test.cjs` lets Update's arrow and a page's busy mark come and go
at each width from 1000 to 560 (煮酒 on Discord): the tabs stay in the middle
of the window or in the row, where they were, and in the row move by no more
than half of what came; both marks at once may still take them from the
middle. With every tab and with three left out; Windows, Linux and a Mac,
Chromium and WebKit, in English and Chinese.

`library-row-open-scroll.test.cjs` opens the Default set of Library →
Instructions, wheels down to the foot of the agents' list and clicks an
agent's row open and shut (emo172, #458): the Library draws its whole page
again on a click, and the row clicked still stays where it is on the screen,
under a long set in a short window and a shorter set in a tall window.
Chromium and WebKit, English and Chinese, with `/api/plugins` faked.

`header-zoom-fit.test.cjs` sweeps a Windows window from 1300 to 700 points at
text size 110 and 125%, with an Update pill waiting (emo172, #457): a wider
window is never drawn in more than a narrower one, and with room to spare the
header is as at 100%. Chromium zooms the page as the webview does (its default
zoom level), where the buttons' edge measures a hair past the header's
padding; WebKit, which has no page zoom to set, uses the device scale factor.
English and Chinese, with `/api/plugins` faked.

`header-relang.test.cjs` opens a macOS window in Chinese at 830px, with the
header's tabs picked over the sidebar, and switches it from Settings to
English, Traditional Chinese, Japanese, German and back (kiwiflysky on X).
In English it is handed a wide font (Menlo, as the host hands a saved font)
on the Agents page, swept from 1000 to 640px: each width is fitted to the
system font first and, given Menlo, must match a fresh fit. Each language is
then swept from 1100 to 600px, and the tabs keep 7.5px from the magpie (or
the header's padding past the traffic lights) and from the buttons, which
stay in the header; drawn in all the way, they scroll in the room between.
Chromium and WebKit, with `/api/settings` faked.

`one-language.test.cjs` opens the window with its words files cut to one
language, as the app serves them (onelang.go). For each of the six languages:
opened in it, the page has its words alone and asks for no more; its files
named for another language, it has its own before anything is drawn; picked in
Settings, the page reads as it did until the words are in, "Saved" is said in
the new language, and going back asks for nothing; set in another window, it
follows; its words unreadable, it stays in the language it had, asks no more
than twice and follows once they can be read. Chromium and WebKit; `BROWSER`
narrows a run.

`styles-let-go.test.cjs` switches between Agents and Providers and counts the
rule `letStylesGo` (app.js) puts in a sheet and takes out, which makes WebKit
let go of the styles it kept of pages shown before: none after seven
switches, nor while pages are being switched; one once the page rests after
the eighth, none after that, and one more after eight more. The sheet is left
empty, and a CSS animation that was running goes on as the same one. The
browser's memory can't be read there: it was measured in a real window.
Chromium and WebKit; `BROWSER` narrows a run.

`window-shown-keeps-labels.test.cjs` hides and shows the window and the
tray panel as the app tells the page (Fishking Li on Discord: on Windows
the panel hitched as it opened, and the window opened from minimised came
up wrong, then right). The show reads the state and sets the language
again, and no `[data-t]` label's text, `[data-tt]` tooltip or `[data-tp]`
placeholder is written over in the same words; the language changed while
hidden still reaches every label. Every language, Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER` and `LANGS`
narrow a run.

`strip-scrollbar.test.cjs` lays out an overflowing tab strip (`segs regions`,
the Sessions page's agents and a provider's regions) in Chromium with its
scrollbars shown (ARNO on Discord): off a Mac it scrolls under the app's
6px thumb, not Windows' classic bar; on a Mac the system's bar is left.

`own-skill.test.cjs` opens the Library with Claude Code's own impeccable in
the library skill's way (StringKe, JasonLeeForOnly on Discord): the warning
row says so in the reader's language and has "Use the library's" and "Keep
Claude Code's", which post `skills/use-library` and `skills/keep-own` with
the skill and the agent; the warning goes, the toast says what was done, and
the click scrolls nothing; no coloured stripe down the card or the row. A
found skill with a byte copy in another agent shows both agents' icons and
no "differs in"; one that really differs still says so. Chromium and
WebKit, in English and Chinese, with `/api/plugins` faked.

`own-skill-all.test.cjs` lists four agents' own skills by the library's
names (zysicyj on X: ten agents, a click each): the warning's heading has
two buttons, no menu (aromxLee on X read the old "All agents" menu as a
filter): "Use the library's for all" and "Keep each agent's own" post
`skills/use-library-all` and `skills/keep-own-all` with every agent's
names, each button as tall as an agent's own and inside the card; Claude
Desktop's still stand after "use", with no buttons. One agent's own Keep
says what it did, not the other agents' own skills still listed. One
agent alone, or a write that failed beside them, gets neither. All five
languages, Chromium and WebKit, at 980px and 360px; the API is faked.

`same-name-skill.test.cjs` has Claude Code's own aside-browser beside the
library's aside-browser given to Codex alone (629911dw on X): with Claude
Code picked, In your agents lists its own, "not the library's", with Use
the library's, which posts `skills/use-library-all`, and Keep Claude
Code's too while the library's is given to it (`skills/keep-own-all`).
Lighting Claude Code's chip on the library's row asks first: Keep posts
nothing and leaves the chip dark, Use the library's posts
`skills/use-library-all` and the chip lights; Gemini CLI, with none of its
own, is given it at once through `skills/agents`. All five languages,
Chromium and WebKit, at 980px and 420px; the API is faked.

`library-sections.test.cjs` hides the Library's tabs from Plugins ›
Built-in (lantian_x on X): the Library row's Sections link opens a menu of
the tabs, each ticked; unticking Hooks and Environment variables posts the
plugin's `hide` setting at once and the link says two are hidden; the
Library page's tabs and, from 1024 points, the sidebar's list leave them
out, and Hooks, open last, gives way to Instructions. The last tab shown
can't be hidden and nothing is posted then; nothing but the setting is
posted at all. Every language, Chromium and WebKit, at 1100, 800 and 420
points, with the API faked.

`library-problems-hide.test.cjs` opens the Library with Grok Build's
AGENTS.md failing to stat at every sync (Zachary-wW, #3745), the API
answering as `library.go` does, the error texts as magpie's own sync gave
them in a sandbox. The card's × hides what it lists on every tab, sends
nothing and moves no view; a read, and in the window an Instructions
change and a chip's change that fail only on what was hidden, keep it
hidden, the toast still naming the failure, and so does the same failure
under a temp file named anew at each write. A failure not hidden, one whose item was written in
between, or one after none stood brings the card back with all it lists.
An agent's own skills stay, under their own title, with no ×, and the
keyboard's focus goes to the card's next button or the tab open. The × is
named and inside the card in English, Chinese (both), Japanese and German,
in a browser at 980, 440 and 320px (44px wide on a phone) and in the
window at 980 and 560px, the title's words whole. Chromium and WebKit.

`model-pick.test.cjs` picks Claude Code's model with the Agents page
scrolled while a faked `/api/set` takes 2.5s to answer: the row shows the
new model at once, in the window and in the tray panel's opened row and its
line, the page left where it was; the answer keeps it and says so; a refused
pick puts the old model back with the reason; in English and Chinese.

`claude-direct.test.cjs` shows Claude Code with `"model": "sonnet"` in its
settings.json: the row reads the alias as the model it stands for, with
Claude's logo; its tooltip says a model Claude Code asks Anthropic for
itself isn't through magpie, so settings.json names no magpie endpoint, and
picking one says "straight to Anthropic"; a magpie model says neither, and
no pick moves the scrolled page. Chromium and WebKit, in English and
Chinese.

`omarchy.test.cjs` holds Omarchy's look to Omarchy: with no Omarchy theme in
boot.js the page has no omarchy class or theme style, shows the Appearance
choices and no Bar icon row, and asks nothing of /api/omarchy; with one, the
theme's background, square corners and its name in place of the choices, and
Settings → Bar icon, whose On and Off each post and move nothing, hidden when
the app says Omarchy's bar isn't there; in English and Chinese.

`brand.test.cjs` holds the header's logo and name: shown in `magpie web`
on Windows, macOS and Linux alike, beside the tabs; hidden in the Windows
window, whose title bar has them; shown in the Mac window.

`model-test-one.test.cjs` tests one model on its own from a provider's
editor, in Chromium and WebKit, English and Chinese: a model chip's
right-click opens "Test this model", which posts provider/test with that
model alone; its dot and title show the answer, a second model's test keeps
the first's, and the footer names the model. The right-click neither picks
the chip nor moves the page, Esc closes the menu only, and Test models still
asks every model. The API is faked.

`model-rate.test.cjs` shows a model's credit rate by it (01huadalang on
Discord: pick the cheap Qoder or WorkBuddy models without opening their
apps), in Chromium and WebKit, English and Chinese: the provider editor's
chips carry a small grey badge, Qoder's 0.5× or WorkBuddy's 0.03×, a
discount's price before it struck through (0.5× 0.2×; a free model's FREE
then 0.1× struck through), its title saying what a request costs; a model
with none has no badge. The badge is the context badge's grey, not FREE's
green, and no stripe. A click on it picks the chip and moves nothing. An
agent's model picker shows the same badges. The API is faked.

`provider-detect-models.test.cjs` asks which API serves which model, in
Chromium and WebKit, English and Chinese: Detect APIs' "Each picked model"
posts provider/detect with every model picked (detectModels) and shows model
by API, each a ✓ with the time or a ✗ with why; "Use these" sets the URLs
that answered and gives each model that answered on one API only that API in
Model settings, unsaved, sending nothing until the Save carries them as
modelPrefs, while a model answering on two stays Auto. A chip's right-click
Test says the API it was asked on ("answered via Responses"). No click moves
the page, nothing has a left-border accent, and every string has its
Chinese. The API is faked.

`provider-detect-tab.test.cjs` holds the Base URL's tab to the detection
taken (the owner: a relay's root typed under OpenAI compatible, where only
Anthropic answered), in Chromium and WebKit, in every language: "Use these"
moves the tab, its thumb and the URL to an API that answered, and the Save
carries it as baseAPI; the tab stays when its own API answered, and when one
saved model alone is asked on another API; an API not found at …/v1 of the
root typed loses that root. The click moves nothing on the page. The API is
faked.

`provider-add-test.test.cjs` tests a provider being added, before its Save
(star_flow_ai on X: a model could be tested only once the provider was saved
and its form opened again), in Chromium and WebKit, English and Chinese:
the custom provider's add form has Test models beside Fetch models, which
says so and asks nothing without a URL or a model, then posts provider/test
with new, no id, and the URL, key and models typed, and says which didn't
answer; at 420px the field keeps room and the two buttons go under it
together; a fetched chip carries its model's dot and its right-click tests
it alone; a preset's add form has Test under Endpoints, posting new with its
preset. Nothing is saved, and no click moves the page. `MAGPIE_ASSETS`
selects older assets to see it fail; `BROWSER` and `LANGS` narrow a run.

`provider-add-models.test.cjs` picks a provider's models from its vendor's
list while it is added (#578: 添加供应商的时候，希望添加可以获取全模型的按钮),
in Chromium and WebKit, English and Chinese: the custom provider's add form
has Fetch models beside its Models field, which asks nothing without a URL,
then posts provider/list with the URL and key typed and no id; a vendor
refusing says why in the form; the list comes as chips, a model's name with
its id in the title, filtered when long; a chip ticked is in the field and
an id typed ticks its chip; Pick those shown, Pick none (one typed by hand
stays) and Pick all; the Add sends the models picked. No click moves the
page, nothing has a left-border accent, and every string has its Chinese.
The API is faked.

`whats-new.test.cjs` shows what changed after an update (a Discord user:
to see whether their issue was fixed): after an upgrade the window opens a
dialog with every release's notes since the version last run, newest first,
once (the app is told they were seen, and a reload shows nothing); a fresh
install and the tray's panel show nothing, and magpie web's page shows it as
the window does. Headings, bullets, bold and code are drawn, #464 links the
issue and, like a markdown link, opens in the browser through the app (in a
tab in magpie web) without moving the page; a javascript: link stays text and
HTML in the notes is shown as text, never run. Settings' What's new row (under
Version) opens them again, the waiting update's notes first, marked Not installed
yet. The dialog shown by itself has "Don't show again today" (#525), told
to the app (whatsnew/today) as it is ticked or unticked, without moving the
page; Settings' notes have no such box. Whether it shows at all after a
restart to update is the app's (TestWhatsNewQuietAfterRestartToUpdate). No
left-border accent, every string in Chinese. Chromium and WebKit,
English and Chinese, API faked.

`whats-new-outline.test.cjs` gives long notes an outline (tw2k on X).
Two releases' notes in three kinds and eleven areas: the outline beside
the notes lists each kind with its areas indented under it, in the notes'
order; a click (and Enter after Tab, Alt+Tab in WebKit on a Mac) scrolls
the item's heading to the notes' top and never the page, and marks it;
the mark follows the reader's scroll, with the kind it is under, and at
the end marks the last area. At 420px there is no outline: a bar pinned at
the notes' top names the kind and area being read once the kind's heading
has scrolled out, over the notes and no wider. One long release does the
same, short notes get neither and keep the 600px sheet, and the update's
ask has the same outline. English, Chinese headings for zh, zh-TW, ja and
de; 900px and 420px; Chromium and WebKit; `MAGPIE_ASSETS` selects older
assets to see it fail, `BROWSER` narrows a run. The API is faked.

`sessions-manage.test.cjs` opens the Sessions page (TJHHHH on Discord): an
agent's sessions by the folder they ran in, the latest folder open, each with
its resume command; unfolding a folder, opening a row and picking a session
leave the page where it is. Delete asks in magpie's own dialog (a browser
`confirm()` fails the test), Cancel sends nothing, Delete posts the ids
picked to sessions/delete, a session still being written to is said so, the
Trash lists what went and Restore posts its key; an agent whose sessions
magpie can't delete (OpenCode) shows no delete. No left-border accent, every
string in Chinese. Chromium and WebKit, English and Chinese, API faked.

`sessions-talk.test.cjs` shows a session's conversation and carries a Pi
session on in oh-my-pi (sxwedo, #845). Show conversation in a session's
details reads sessions/transcript by agent and id, once, and lists the
user's words, the model's, each tool call by name and its result, thinking
folded; an agent magpie can't read (OpenCode) has no such button. Continue
in is the app's menu, not a `<select>`: copy posts the `omp --fork` command,
the terminal posts agent, id and `in: "omp"`; the details say the command.
No click moves the page, no left-border accent, every string in Chinese,
Japanese and German. Chromium and WebKit, English and Chinese, API faked.

`sessions-usage-open.test.cjs` keeps one list of sessions (#752): each
Sessions page row shows the tokens, cost and models Usage → Sessions showed,
its details what each model spent and where magpie routed it, and its filter
finds a model. Usage's latest sessions keep their numbers but no Resume; a
row there opens the session on the Sessions page (its agent, its folder
unfolded, the row opened and brought into sight by that click, with no
scroll refused), another agent's switches the page to it, and All sessions
opens the page. At 420px a row still fits with its title readable. English
and Chinese, WebKit (Chromium too where it launches), API faked.

`sessions-purge.test.cjs` erases sessions in magpie's trash for good (#487):
a trashed row's Delete forever and the Trash's Empty trash each ask in
magpie's own dialog (a browser `confirm()` fails the test), Cancel sends
nothing and leaves the page where it is, the confirm posts sessions/purge
with the row's key or `all`, the list empties, and the note says magpie
never erases them by itself. No left-border accent, every string in Chinese.
Chromium and WebKit, English and Chinese, API faked.

`sessions-folder-delete.test.cjs` deletes every session of project folders
at once (#527): each folder's row starts with a box, as each session's does,
that picks every session of the folder shown, folded or not; the bar counts
sessions, not folders, a session's own box part-ticks its folder's, and a
filter picks only what it shows. The bar's Delete asks in magpie's own
dialog (a browser `confirm()` fails the test), naming the folder and its
path for one whole folder and how many folders for several; Cancel posts
nothing; the confirm posts sessions/delete with their ids, so they go to
magpie's trash as single deletes do; a session still being written to is
left and said so, other folders stay, and an agent magpie can't delete from
has no boxes. No click moves the page, no left-border accent, every string
in Chinese. Chromium and WebKit, English and Chinese, API faked.

`sessions-codex-provider.test.cjs` moves Codex sessions made with another
provider to the one Codex uses now (#887): the Codex tab says how many there
are and which provider, tags each, and Move opens magpie's own dialog with
each ticked; Cancel posts nothing, an unticked one isn't moved, Move posts
sessions/codex-provider with each id and Codex's provider, and Undo posts
each back to the provider it had. No click moves the page, no left-border
accent, every string in Chinese, Japanese and German. Chromium and WebKit,
English and Chinese, API faked.

`sessions-codex-provider-stuck.test.cjs` checks the refusal of a Codex
session that can't move at all (a paginated rollout with no row in Codex's
database, @xMopf7RF on X): the status says why, that it stays on its
provider, and that Delete clears it into magpie's trash. All five
languages, 900px and 420px, Chromium and WebKit, API faked.

`sessions-toolbar.test.cjs` uses ten agents to check that fitting tabs stay
visible at 1800px, while 900, 660 and 320px windows use a compact agent menu.
Resizing keeps the current agent; search and Trash fit, the menu fits the
narrow window, arrow keys choose, Escape returns focus, and an outside click
closes it. Choosing an agent leaves Trash and keeps keyboard focus through
loading; 150% CSS zoom switches to the menu and back. Light and dark themes,
English and Chinese, Chromium and WebKit, API faked. Run it with:

```sh
node --test internal/gui/tests/sessions-toolbar.test.cjs
```

`sessions-head-widths.test.cjs` opens the Sessions head at 17 widths from
360 to 1100px, an unfolded Galaxy Fold7's among them (jimlee0824v2 on X): the
agents' tabs are all there or the menu stands in for them, whole; the search
is wide enough to type in; nothing is cut, drawn over or past the page's
edge. The web page under a finger and under a mouse, and the app's window,
with the trash open and closed. Then the width goes up and down a pixel at a
time across every switch: the choice is the same over several frames and
never flips back. Chromium and WebKit, API faked; `MAGPIE_ASSETS` runs it on
another copy of the assets.

`routing-wb-refused.test.cjs` opens a request WorkBuddy refused "from an
unapproved channel" (Codex's system prompt, #182) on the Routing page: the
vendor's words are given without the hint the gateway adds, and the hint is
on its own line in English and Chinese; another 400 gets none, and picking
the request leaves the page where it is. Chromium and WebKit, API faked.

`routing-blocked.test.cjs` opens a request a vendor's edge firewall blocked
(Alibaba Cloud's 405 page in front of zcode.z.ai) on the Routing page: what
the gateway made of it is given without the hint it adds, and the hint (the
firewall blocked this IP; wait, or switch network or proxy) is on its own
line in English and Chinese; another 405 gets none, and picking the request
leaves the page where it is. Chromium and WebKit, API faked.

`routing-zcode-blocked.test.cjs` opens a request ZCode's Start Plan turned
away (#425: 405 "request has been blocked due to unusual activity") on the
Routing page: what the gateway made of it is given without the hint it adds,
and the hint (ZCode still turned it away though magpie sends it as the ZCode
app does: the network blocked this IP, or ZCode checks something new; use a
GLM Coding Plan or another provider in the group) is on its own line in English and Chinese;
another 405 gets none, and picking the request leaves the page where it is.
Chromium and WebKit, API faked.

`conversation-held.test.cjs` opens the Grok account and the xAI key that
refused conversations (IAn2018cs on X): the row says how many and after
when to retry, xAI's words, that every other conversation goes on, and Try
now, clear of the line, lifts them by its key. Chromium and WebKit, six
languages, at 980 and 420 px, light and dark, API faked. `ARTIFACT_DIR`
keeps the pictures.

`routing-xai-refused.test.cjs` opens a request two Grok accounts refused
(IAn2018cs on X). The account xAI refused three times in a row says how long
it rests, the one xAI suspended says it is disabled, with magpie's hint on
its own line in the page's language, and the account left out for refusing
the conversation says so. Chromium and WebKit, six languages, at 1100 and
420 px, API faked.

`routing-shape.test.cjs` opens a group request whose first member answered
422 because its API couldn't read the request (#350: SuperGrok and Codex's
additional_tools item) and whose next member answered: the Routing page says
it went on to the next and that the first doesn't rest, tagged "request not
understood", in English and Chinese, never "an error another account
wouldn't fix"; picking the request doesn't move the page. The API is faked.

`routing-bun-not-ready.test.cjs` opens a group request and one of its own to
a plugin's provider while magpie's Bun isn't there yet (#11615): the story
says so, that the vendor was never reached and that the provider doesn't
rest, in every language.

`routing-proxy.test.cjs` opens a group request whose first member's proxy
wasn't listening (#381: "proxyconnect tcp: … 127.0.0.1:1082: connection
refused") and whose next member answered: the Routing page says the request
never reached the vendor, went on to the next and that the first doesn't
rest, tagged "proxy not reachable", in English and Chinese, never "an error
another account wouldn't fix"; picking the request doesn't move the page.
Chromium and WebKit, API faked.

`proxy-down.test.cjs` opens Settings → Network with the proxy on Auto and
a system proxy on loopback that nothing listens on (@bitssly on X: a VPN
app turned off left Windows' proxy at its port). The proxy line names the
address found and says requests go direct until it runs again, in all five
languages, at 1100px and 420px, Chromium and WebKit. The API is faked.

`s3-sync.test.cjs` sets up sync to an S3 bucket from Settings (#296). It
works as follows, in English and Chinese:

- WebDAV is picked first. Picking S3 shows the fields for the endpoint,
  bucket, prefix, region, access key, secret and path-style, each label
  fitting its column. Switching between WebDAV and S3 leaves the page where
  it was, and what was typed for WebDAV is still there after switching back.
- With no bucket, the form says so and posts nothing.
- Save posts `s3://bucket/prefix`, the access key as the user and the
  secret as the password, together with the endpoint, region and path-style.
  The row then reads "S3 sync" with the bucket and server.
- Edit opens the form with S3 picked, marked "S3 · on", and the fields as
  saved. The secret field is empty, with "saved" as its placeholder.

`sync-user-agent.test.cjs` checks the User-Agent of S3 and WebDAV sync, for
a server that takes a key only from the app it was made for (zxg1350480 on
X, #11241). It is under Advanced, folded while there is none, and an empty
one posts no field. A server's refusal and a value with a control character
are said in the page's language, the sentences read from
`internal/davsync/useragent.go`. One typed is posted, shown with Advanced
open when the form is opened again, and posted empty when taken away. Each
kind has its own, the other kinds none, and a pasted setup fills it in. All
six languages at 390, 420 and 980px, Chromium and WebKit, nothing wider than
the window or cut off. The API is faked.

`sync-rows-narrow.test.cjs` checks the rows of Settings › Sync in a phone-wide
window: a row's words keep 180px, its title is read whole, and its buttons and
choices are inside the row, under the words where both don't fit (German's "Jetzt
synchronisieren" and "Bearbeiten" cut the title at 390px); at 980px they are
beside them. Sync refused, with a restore to undo, following the server, and
off, in all six languages at 360, 390, 420 and 980px, Chromium and WebKit. The
API is faked.

`phone-settings-segs.test.cjs` checks the strips of choices on Settings' rows on
magpie web's phone page (rigentei on X: 检查更新间隔 left 24 小时 alone on a second
line beside an empty half). Every tab, folds open, in all six languages at 320,
360, 375, 390 and 430px, Chromium and WebKit: a strip that fits its row's line is
on one line and a longer one fills each of its lines; labels are read whole, the
highlight sits on the picked choice, and nothing beside a strip runs past the
row. The API is faked; `MAGPIE_ASSETS` selects older assets to see it fail.

`github-sync.test.cjs` checks that Settings offers GitHub beside WebDAV and
S3 in English, Chinese, Traditional Chinese, Japanese and German at 900px and 440px. It verifies
the owner/repo, optional folder and branch, separate GitHub token, passphrase
and sync toggles are posted as expected, rejects an incomplete binding and
reopens the saved setup with the token kept secret. The API is faked; the
test never contacts GitHub.

`sync-other-kind.test.cjs` checks that moving sync between WebDAV and S3
keeps the other's settings (ARNO on Discord: trying S3 wiped the WebDAV
address, user and password). With S3 synced to and a WebDAV server kept,
the row ends "WebDAV settings kept", the form marks S3 "on" and says the
WebDAV settings are kept; picking WebDAV, which leaves the page where it
was, shows the kept address and user, the password as saved, says saving
moves sync there and the button reads "Move sync to WebDAV". Saving posts
that server with the password left empty for the one kept, and the row
then reads "WebDAV sync", "S3 settings kept". English and Chinese,
Chromium and WebKit, API faked. Before the fix the WebDAV fields were
empty and nothing said which was on or kept.

`webdav-settings-refresh.test.cjs` checks the Settings page's sync row
against a setup changed behind the window (#305: magpie webdav / magpie s3
at the terminal): the faked `/api/davsync` answers differently between
reads, and the window's focus — or the page becoming visible again — must
re-read it, the row, its status and the form's ticks following what the CLI
left (a WebDAV setup with agents and the library out, then an S3 one) rather
than what the page first read. A focus while a form is open never rebuilds
it: what was typed stays (#104). Off, the description is built from the
view's toggles and names only what is turned on — providers without their
API keys, no agents' models — as the CLI's list does; a view that says
nothing of the toggles reads as the whole lot. English and Chinese,
Chromium and WebKit. Before the fix, the row kept the first view it had
read and the description was the hardcoded whole list.

`market-have.test.cjs` checks that the Library's Discover cards follow
the library without the window being focused again (#300). Removing a
server (Remove from the library) turns its card from "✓ Added" back to
Add at once and asks the market again; a server added by hand with the
same name is marked added; a skill removed turns its card back to Add. No
window focus or visibility change happens during the test, the click does
not scroll the page, and the checks run in English and Chinese.

`sessions-today.test.cjs` checks that today's bar in Usage › Sessions › By
day keeps its tooltip while the sessions are read again (#309). The fake API
has 30 days up to today (Asia/Shanghai), and today's tokens grow with each
read. The last bar is today, and its title gives today's usage. With the
pointer on it and the page clock run past the 15-second reread, the same bar
element is still there and hovered, its title shows the new total, the
chart still has 30 bars and the page has not scrolled. A metric picked after
that draws the latest numbers. The checks run in English and Chinese.

`provider-remove.test.cjs` checks Remove in a provider's editor. If the
delete fails after the provider is already gone (an agent's file could not
be rewritten), one click closes the editor, the provider's row disappears,
the other rows stay, and the status line shows the error; no second Remove
is needed. If the delete succeeds but leaves an agent on a model magpie no
longer serves, the status line warns about it and has no left-border
accent. If the delete fails while the provider is still there, the editor
stays open and shows the error. The checks run in English and Chinese, in
Chromium and WebKit.

`signin-link.test.cjs` checks a sign-in that is waiting (Factory's device
flow). Its link appears on one line inside the box and is selected whole
with a click, with no left-border accent. The copy button beside it
(titled Copy link) posts the whole link to /api/copy, and the status line
says it was copied. Open again is still there, and nothing scrolls. The
checks run in English and Chinese, in Chromium and WebKit.

`signin-link-only.test.cjs` checks Settings › Privacy & Security › Sign-in pages (max2020
on Discord, who signs in from a separate fingerprint browser). "Open sign-in
pages in the browser" is On by default, and Off saves signInLinkOnly without
moving the page or scrolling sideways, at 900px and 360px. A sign-in the
server kept to its link (linkOnly) opens no tab. It says so, shows the link
with Copy link, and offers Open where it would say Open again. A sign-in
without linkOnly opens its page once, as before. Every language, in Chromium
and WebKit; the API is faked.

`skill-check-switch.test.cjs` checks the skill check's switch (gandli on
X). The page's tab reads Privacy & Security (隐私与安全), and "Check
plugins and skills before use" sits under its one Advanced, On and folded
by default. Off saves skillCheckOff with the page's other settings kept,
On saves it back, and neither click moves the page; a page drawn with it
off opens Advanced on it. A market skill's report made with the check off
draws nothing where a clean one says "Nothing of note found in its
files", and the switch has the skills list read its check again. Every
language at 900px and 360px, in Chromium and WebKit; the API is faked,
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER` and
`LANGS` narrow a run, and `ARTIFACT_DIR` keeps a screenshot of each.

`copy-command.test.cjs` copies from a tab with no clipboard API, as
`magpie web` on a NAS is when opened from another computer over http:
/api/copy refuses and navigator.clipboard is missing, so the copy command
copies the sign-in link, the status line says it was copied, the textarea
it used is gone, and nothing scrolls. English and Chinese, in Chromium and
WebKit.

`signin-close.test.cjs` puts away a sign-in for another account left
unfinished (#526). In Qoder's editor at the issue's window size, Add another
→ Sign in anyway waits with Qoder's long device link: the box and every
button in it stay inside the account list (the link is cut short, Cancel in
sight), and Cancel is the one button that puts it away: Open again stands
alone, with no Close beside it doing the same. Cancel posts
signin/<id>/cancel, stops the polling and brings Add another back without
moving the page, and so do the editor's Cancel and Save, so the editor
opened again has no box. English and Chinese, Chromium and WebKit;
the API is faked.

`signin-paste-codex.test.cjs` checks a ChatGPT sign-in finished from its
pasted address, for a magpie the browser can't reach (on a server, in
Docker). While the sign-in waits, the box says to copy the address of the
page that won't load, and a Callback URL field sits inside it with no
left-border accent. Finish sign-in stays off until something is typed, then
posts the address to the sign-in's callback route once, and the account is
named in the status line. Nothing scrolls. The checks run in English and
Chinese, in Chromium and WebKit.

`signin-port-blocked.test.cjs` checks a ChatGPT sign-in whose port 1455
couldn't be opened (#1782): the box says why, Windows reserving the port or
another program holding it, with the port named, in place of the
server-or-Docker guess, and the pasted address finishes the sign-in. Every
language, Chromium and WebKit, 900 and 420 wide.

`signin-paste-key.test.cjs` checks Command Code signed in to from a browser
that can't reach magpie (on a server, in Docker), where Command Code's page
posts its key to magpie unseen and leaves no address to paste. While the
sign-in waits, the box says to make an API key on Command Code's keys page,
a link opens that page from magpie's dialog naming its host, and a hidden API key field sits inside the box with
no left-border accent; Finish sign-in posts the key once to the sign-in's
callback route. A plugin's browser sign-in offers "Use an API key instead"
while it waits: the click cancels it and asks the plugin's API key way.
Nothing scrolls. The checks run in English and Chinese, in Chromium and
WebKit.

`tray-inuse.test.cjs` checks Settings, Allowances in the menu bar. A
subscription with two accounts lists "Account in use" before each account;
one with a single account does not. Ticking it saves `claude|*`, the pill
names the subscription, and reopening the menu shows it ticked. No click
moves the page. The checks run in English and Chinese, in Chromium and
WebKit.

`codex-auto-reset.test.cjs` checks a Codex account's resets used by
themselves, on the Usage page's card and on the menu bar panel's: the two
times one is used, its week used up and one about to expire, each on its own
line with its own switch (#2078). Each is off until turned on; a click posts
`settings/codex-auto-reset` for that account and that time (`when`), turns
that switch alone, and says what the account does now; the resets-held line
says the one about to expire is kept only while that time is on. An account
in brief has one switch for both, posted without `when`, its title naming
each time. A GLM team's resets get no switch. No click moves the page, the
switches fit the card, nothing has a left-border accent and there is no
native select. The checks run in English, Chinese, Traditional Chinese,
Japanese and German, 1100 and 420 wide, in Chromium and WebKit.

`library-all.test.cjs` opens the Library with an All chip ahead of each
server's and skill's agent chips (Discord: MCP 服务器 SKILL 都得一个个选):
one click posts the agents that can take it in one write — not Pi for a
server (no MCP file), not Codex or Droid for an SSE server (no SSE), a
hidden agent keeping what it has — the chips light, the toast says it is on
for all of them or, when one couldn't take it, "on for 1 of 2 agents" and
which and why; a second click takes it from all; the click scrolls nothing
and doesn't open the row. Chromium and WebKit, in English and Chinese.

`library-own-folder.test.cjs` (#595) shows a skill put in the library's own
folder by hand among the skills found, said to be "in the library's folder,
not listed" with its path, and Bring in saying it is listed where it is; a
library skill kept in ~/.agents/skills has Codex's and Gemini CLI's chips
lit and disabled, each saying it reads that folder itself, and a click on
Pi's chip or on All never sends them; Remove says a linked skill's folder
stays and the library's own is moved to the backups. No click scrolls the
page, and nothing has a left-border accent. In English and Chinese.

`routing-auto-reset.test.cjs` checks the Routing page's story for a Codex
reset used by itself: a try out of its week says whose reset was used and
that the request was asked again, and Codex's own sign-in answering after
one says so before it answered; English and Chinese, Chromium and WebKit.

`claude-risk.test.cjs` checks starting a Claude sign-in first says Anthropic
may ban the account, as Command Code's does, and asks nothing of the backend
until "Sign in anyway"; the click moves nothing, no left-border accent.
English and Chinese, Chromium and WebKit.

`claude-download-signin.test.cjs` checks Claude's sign-in, with no Claude
subscription yet, offers "Download Claude Code automatically" under its
proxy, posts settings/claude-code-download on each click, and with it off
fails "Sign in anyway" with "install Claude Code first" instead of hanging.
Every language, 900 and 420 wide, Chromium and WebKit.

`signin-proxy-first.test.cjs` checks Claude's Add another account asks
where, with the proxy and its Test, before anything starts (YaCo on
Discord): a proxy picked or typed there is kept and nothing is posted, Test
sends `{choice}` to `/api/proxies/test` and says what it found, a dead
proxy's line says the sign-in won't go direct in its place, and Sign in on
this computer then starts once through the picked proxy. Every language,
Chromium and WebKit, 900 and 380 wide; `MAGPIE_ASSETS` selects older assets
to see it fail.

`provider-proxy-custom-test.test.cjs` checks a provider's Custom proxy is
tested from its editor as typed, with no proxy saved (7up6666 on X): the
Test shows beside the address in Custom only, on its line at 420 wide too,
posts nothing before a click, then sends `{custom, url, user, pass}` (the
login apart, the password in no address) and says the latency and region,
or why it failed in red, in the hint; typing over the address or login or
another mode puts the hint back, a server's refusal is translated, and an
empty address is focused with nothing sent. Every language, Chromium and
WebKit, 900 and 420 wide.

`account-proxy-test.test.cjs` checks each account's and key's own proxy
line has the same Test beside its Custom address or Saved proxy (#10939):
hidden for Provider's proxy and Direct, shown beside the address on its
line at 420 wide too, sending `/api/proxies/test` only on click (`{custom,
url, user, pass}` or `{id}`), showing latency and region or red failure in
the line's `.proxy-out` slot, clearing on edit or mode/proxy change,
translating refusals, and focusing an empty Custom address without
sending. Every language, Chromium and WebKit, 900 and 420 wide.

`claude-usage-asked.test.cjs` checks a Claude account's usage is only asked
for when the reader opens Usage or presses Refresh (the header's, the only
one since #486): opening the page and Refresh load `usage/quotas?asked=1`, the timed reload and the window coming
back don't; an asked load isn't swallowed by one already on its way.
Chromium and WebKit.
The same test covers cached Claude snapshots on Usage, the tray's Allowances
tab and the provider's account editor: historical percentages stay dated
and visibly say when an expired window's current allowance is unknown;
past reset times say they have passed. A fresh reading clears those markers.
The tray's cached subscription date is as short as a balance card's, while
expired-window warnings remain visible and the tooltip keeps the explanation.
English and Chinese, Chromium and WebKit.
`panel-effort.test.cjs` opens a row in the tray panel whose effort is not one
of the levels offered (omp at auto, an agent with none set): the slider shows
it as it is ("auto", "default"; 自动 in Chinese) at a stop of its own, a touch
there posts nothing — it had shown the lowest level and a touch wrote it —
and the next stop is the lowest level. A level past the ones offered (max,
the levels going to high) stands after high, both ends reading "low … max"
(低 … 最高) rather than "max … high", and a touch on it posts nothing. The
effort icon and the panel's bars light as far as the slider's stop goes: max
past high all of them, medium between low and high two of three. auto, none
and the default light no bar, where minimal lights one, and none is no level
to count: Hermes at low, second of five, lights one of three. Chromium and
WebKit.

`claude-effort.test.cjs` checks Claude Code's effort and ultracode by its
model (#352, #353, #354): Opus 5.5's row has an ultracode square, and Opus
4.5's and Haiku 4.5's rows don't; Haiku 4.5 has no effort control. With the
page scrolled, a click on the square posts `ultracode` `on`, lights it and
says that an open Claude Code session must restart. A second click posts it
off. Neither click moves the page. In the tray panel, Opus 4.5's slider ends
at high, and a step posts that level and says the same restart. Chromium and
WebKit, in English and Chinese, with `/api/plugins` faked.

`remote-magpie.test.cjs` adds a Remote magpie (another computer's magpie,
shared on its network) from the Add sheet: its tile, the address field with
its placeholder and a hint on where the other magpie shows its address and
key; saving without an address says the other magpie's address is needed,
and saving posts the `remote-magpie` preset with the key and the address as
typed. OpenAI's editor has no address field. No click moves the page;
English and Chinese, Chromium and WebKit.

`qoder-cn-tile.test.cjs` checks Qoder CN (#349): the Add sheet has a Qoder CN
tile beside Qoder's, which is labelled the international site's (qoder.com);
each tile's title says which accounts it is for, Qoder CN's sign-in warning
says it takes qoder.cn accounts (Alibaba Cloud or phone number) above Qoder's
risk note, nothing is asked of the backend until "Sign in anyway", which asks
for `qoder-cn`, and the click moves nothing; English and Chinese, Chromium and
WebKit.

`library-loading.test.cjs` holds the Library while it loads: the real tabs,
the last one open picked, its rows in outline that come in only after a
moment; a tab picked while waiting shows its own outline and stays picked;
the Library folder waits. When the library comes the outline goes, the tabs
get their counts and don't move.

`provider-typed.test.cjs` tries a key pasted over a provider's saved one
before a Save: Refresh, Test models, a model's own test and the endpoints'
Test send the editor's form with `typed: true`, the editor stays open with
the key still typed, nothing is saved; a new key's box focuses the key and
its name says it is optional. In English and Chinese, Chromium and WebKit.

`phone-web.test.cjs` opens magpie web on an iPhone 13: the magpie and the
icons over the tabs, which take a row of their own at a size to read and tap
and slide to keep the one open (Plugins) in sight, nothing wider than the
screen, iOS kept from zooming into a field; no setting's name cut short. A
flick's scrolls after the finger lifts stay the reader's (they were put back,
the page jerking), while a tap's click is no flick. A desktop browser and the
app's window keep the one-row header. Chromium and WebKit.

`phone-more-all.test.cjs` opens magpie web on a 390px touch screen
(gaubeebangeel on X) and checks that More lists every page in the sidebar's
groups, the bar's too, with each page's own tabs under it (the Library's
dozen, Usage's four, Plugins' three, Settings') before those pages were
opened. The list scrolls inside the window over the bar, and a pick opens
that page on that tab. A touch screen at 768x1024, 820x1180, 1024x1366 and
1024x768 keeps the sidebar; a phone upright or on its side keeps the tab
bar. In all five languages, in Chromium and WebKit.

`usage-alert.test.cjs` sets the usage alerts (#368) on the Settings page:
"Allowance alert" and "Low balance alert" start Off; On saves 80% (and 5 for a
balance), the field beside it saves the number typed and puts back a share
past 100 unsaved, and a setting saved later (the currency) keeps both
alerts. With magpie's notifications turned off in the system, both rows say
so. No click moves the page and no row has a coloured left border; English
and Chinese, Chromium and WebKit, with `/api/plugins` faked.

`quota-families.test.cjs` checks Antigravity's allowance one figure a model
family (01huadalang on Discord: several accounts, every level of every
model, read as bloat): windows that name a `family` show as one a family,
Gemini and Claude first, each the most used of its models, on the Usage
page's card, the menu bar panel's rings and the provider's account rows;
each family's tooltip lists its models level by level, and "Every model"
turns an account's card to each window and back without moving the page.
Claude Code's windows, naming no family, are as they were. No left-border
accent; English and Chinese, Chromium and WebKit, with `/api/plugins` faked.

`provider-search.test.cjs` checks a custom provider's "Searches the web by
itself" (#359): the editor's Web search row opens as saved, ticked for one
saved as searching, and Save posts `searches` ticked or not. A relay with
only a Chat address has no such row; it comes once an Anthropic URL is
typed under More endpoints and goes with it, and Save then posts
`searches: false`. The row says the relay can be named as the searcher but
is not picked automatically. A signed-in account (Codex) has no such row.
Every string has its Chinese; English and Chinese, Chromium and WebKit.

`lan-docker.test.cjs` checks Share on local network in a container (Discord:
magpie in Docker on a NAS showed the container's own 172.17.x address).
Opened over the network from `magpie web`, the address is the host the page
was opened at, on the gateway's port, with an "In a container" row saying so;
the OpenAI/Anthropic switch keeps that host and doesn't move the page. Opened
at localhost, the container's address stays and the row says it is the
container's own and to set `MAGPIE_PUBLIC_URL`. Outside a container nothing
changes. No coloured left border; English and Chinese, Chromium and WebKit,
with `/api/plugins` faked. With `MAGPIE_PUBLIC_URL` at the NAS's private
192.168.31.218 (jiezhengj on Discord), the Gateway page's list, Connect's
menu and About name it the local network's, not "Public address", and the
Docker bridge's 172.17.0.1 other containers'; an internet address is named
the internet's. Every language, at 1100 and 420 wide.

`routing-time.test.cjs` checks a routing group's rule for hours of the day
(Discord: send a provider's peak-price hours, DeepSeek's or GLM's, to
another). The group's rule and the trace read it as its hours and days
(22:00–08:00 Mon–Fri; 周一–周五 22:00–08:00); in the editor the hours are two
times typed into one pill, a click on it types the first and moves nothing,
past midnight is noted, a time that isn't one is marked once left, the days
are picked like the agents (weekdays, then Saturday too: Mon–Sat), and the
rule is saved as `time: {from, to, days}`. English and Chinese, Chromium and
WebKit, with `/api/plugins` faked.

`unlisted-models.test.cjs` checks a provider set to "Only through routing
groups" (只通过路由组使用; 悠悠哥 on Discord: hy4 vanished from the pickers).
The model picker's filter, finding such a model, says why it isn't offered:
hy3, in the group Mine, is reached by picking Mine ("Pick Mine" sets it);
hy4, in no group, can't be used, and "Make a routing group of it" opens the
Routing groups page on a new group of it, added with `members: ["hunyuan/hy4"]`.
The provider's editor names its models in no group under the menu (not once
it is All models), each a click from a group; `?view=groups&newgroup=` opens the
window on one, and the tray panel asks `window/main` for it. The page doesn't
move, no left-border accent; English and Chinese, Chromium and WebKit.

`lists-as-menu.test.cjs` picks each of the three ways a provider's models are
in agents' lists (T_t__biu on X, #2105) from the menu in its editor: All
models, Hide those in a routing group, Only through routing groups. Each is
saved as picked and shown when the editor opens on it, for a preset and a
provider of one's own; a model left to a group names it in its chip's tooltip
and one in no group doesn't. The menu is the app's own, a pick doesn't move
the page, and the row fits. Every language, 980 and 420 wide, Chromium and
WebKit.

`request-archive.test.cjs` turns the request archive on and off from its
switch at the top right of the Usage page's request list (Jorben on Discord):
off unless turned on, refused with sync not set up with an s3:// bucket (the
reason in the footer, the switch left off), on with one, the bucket in its
tooltip, and a failed upload said beside it. The Gateway page has no switch
any more, and its recent calls, even one the archive kept, show their own
bodies with no "Fetch from archive" under them. No click moves the page; no
left-border accent. English and Chinese, Chromium and WebKit, with
`/api/plugins` faked.

`request-archive-usage.test.cjs` opens the request archive from the Usage
page's Requests (jorben, #447): a request the archive kept names it in its
row's details, with "Fetch from archive" and "Download"; fetched, a body past
256 KB is said by its size and a note to download it, and an archive too large
to read on the page says so. Download in the app posts `archive/export` and
says where the file was saved; in magpie web it follows a download link to
`archive/file`. A request with no copy, with the archive on, says "Not
archived". No click moves the page; no left-border accent; every new string
has its Chinese. English and Chinese, app and web, Chromium and WebKit.

`providers-off-fold.test.cjs` checks that providers switched off are kept
apart (01huadalang on Discord): the Providers list holds the ones on, and the
ones off sit below it under a "Turned off (N)" fold (已关闭的供应商), folded at
first. Opening it with the page scrolled leaves the head and the page where
they are, the fold is remembered across a reload, and a provider switched
off moves under it. English and Chinese, Chromium and WebKit, with
`/api/plugins` faked.

`account-return.test.cjs` checks the accounts of Codex after magpie signed
it in to another because the first was all but used up (#408: 智能路由会自动把
所使用账号设为首选). The account it stands in on says "First for now" (暂为首选),
its title naming the one it goes back to, and that one "First again once it
has room" (额度恢复后切回首选); with nothing to go back to, the account Codex
is on is just "First". The Routing note says magpie moves back. The page
doesn't move; English and Chinese, Chromium and WebKit.

`keep-login.test.cjs` checks the tick under Codex's accounts that keeps
Codex signed in (#524: 始终登录首选账号), and the pick beside it that keeps
it signed in to an account of the user's choosing rather than the first
(Koohoko on #524: 首选只是为了按顺序先消耗它的额度). Picking one posts
provider/keeplogin with keepLoginAs; the order holds, the first saying First
and the chosen one Signed in (已登录), Make first on it posting
provider/arrange rather than a sign-in; picking "the first account" goes
back. The Routing note follows each, In order says magpie moves Codex on
once used up (#530), and one account has no tick. The page doesn't move;
English and Chinese, Chromium and WebKit.

`signin-again.test.cjs` checks a sign-in to an account magpie lists
already (#413: WorkBuddy's page offers the account WorkBuddy is signed in
to). Adding another WorkBuddy account comes back done with `again`: the
status says it is already listed and its sign-in renewed (该账号已在列表中，
已更新登录), not "added"; a new account still says added. The page doesn't
move; English and Chinese, Chromium and WebKit.

`web-page.test.cjs` checks the page `magpie web` serves to a browser (Jorben
on Discord: no request archive switch and no usage chart icons in the remote
web UI, and a 404 for `/wails/runtime.js`). With `web` set the page never
asks for `/wails/runtime.js`, which the browser has none of, and nothing
fails to load; the app's window still loads it. The request archive's switch
over the Usage page's requests is there and posts `settings/archive` without
moving the page, and the Usage page's chart draws its columns with each provider's icon
in its ranking. English and Chinese, Chromium and WebKit, with the API and
`/api/plugins` faked. Go's `TestPageFilesRevalidate` checks that the page's
files go out with `Cache-Control: no-cache` and an ETag of their content, so
a cache in front of `magpie web` can't keep an older version's `app.js`.

`balance-parts.test.cjs` checks a custom provider's balance card (#420): a
balance field with several amounts shows each on a line of its own, the
user's label quiet and the first amount the larger, "Balance" only where no
label was given; a percent is a meter, amber from 90%. Each card says when it
was read ("Updated 3 minutes ago", 3分钟前更新), or "As of … — couldn't be
read just now" (截至 …，暂时无法获取最新额度) when it stands in for a reading
that failed, windows' cards too; the menu bar panel's Balances show the same
amounts, the meter and "As of" (截至). One amount reads as it did. No
left-border accent, nothing runs out of a card; English and Chinese, Chromium
and WebKit, `/api/plugins` faked.

`search-api.test.cjs` checks Settings' Web search section (#419: a search API
of one's own for when no provider can search). It lists the search APIs in
the order they are tried and has a row to add one: picking SearXNG asks for
its address, Add posts `{vendor, key, url}`, an API that needs a key sends
nothing without one, a key magpie refuses is said in the row with the API
and what was typed kept, and Remove posts `{vendor, remove: true}`. No click
moves the page. English and Chinese, Chromium and WebKit, with `/api/plugins`
faked.

`search-signs-in.test.cjs` checks a plugin's search API that signs in as the
plugin's provider (axelburks on Discord): the add row says "Signs in with
{provider}" where the key field and Get a key were, Add posts it with no key,
and each added one's row says how many of the provider's accounts are on, or,
as an error, that none is signed in or none is on. All five languages, 980px
and 420px, Chromium and WebKit, the API faked.

`search-no-key.test.cjs` checks a plugin's search API that takes no key
(`key: false`, as one whose keys are typed on the plugin's own page): the add
row says "no key" in the key field's place, with no Get a key or base URL, the
picker where it was, Add posts it with no key, one typed for the API picked
before it not sent along, and its row lists no keys, unless it kept some from
before. One that asks for an address still
does, and one that answers with no key can still be given one. All five
languages, 980px and 420px, Chromium and WebKit, the API faked;
`MAGPIE_ASSETS` selects older assets to see it fail.

`searcher-pick.test.cjs` checks the Web search section's "Searches for other
models" row (01huadalang on Discord: pick which provider searches for a model
that can't). With none named it shows Automatic and magpie's own pick; its
picker offers Automatic first, each provider that can search by its small
model, and each of its models, including a relay said to search; the row says
those relays require manual selection and are not automatic fallback choices.
Costs and fallback are explained for every search provider; providers left out
are described as unavailable in the current configuration, with both other
search providers and configured search APIs named as alternatives.
A model picked is saved as `searcher:
"<provider>/<model>"`, a provider by its small model as `searcher:
"<provider>"`, and shown; another setting saved still sends the pick; one
named that magpie can't use (turned off) is said in the row with magpie's
pick shown instead; Automatic sends `searcher: ""`. No click moves the page.
The picker is checked in English and Chinese; the help also in Japanese and
German, at 560 and 1000 pixels in light and dark themes, including a selected
relay and empty relay/unavailable lists. Desktop text keeps its single-line
ellipsis and full hover title; the existing narrow-web layout is unchanged.
Chromium and WebKit, with the API faked.
Set `ARTIFACT_DIR` to retain screenshots of the help.

`provider-file-error.test.cjs` checks a providers.json that is there but
can't be read (#415's review): the Providers page says over the list that the
file can't be read (无法读取供应商配置文件), was left unchanged and is to be
fixed or moved aside, with magpie's reason; the Add sheet doesn't open as for
a first use, a signed-in account still listed stays under it, and a file that
reads shows none of it. English and Chinese, Chromium and WebKit, with
`/api/plugins` faked.

`public-url.test.cjs` checks the address MAGPIE_PUBLIC_URL puts beside this
computer's on the Gateway page's Connect section, and what its hint says
about the gateway: loopback, open to the network (listening beyond loopback
with nothing shared), and a network address that needs an enabled gateway
key. English and Chinese, Chromium and WebKit, with `/api/plugins` faked.

`public-url-default.test.cjs` checks that Connect starts at MAGPIE_PUBLIC_URL,
labelled Public address (对外地址) when it is a name, with the snippets on it, until an address is
picked, and that a pick (this computer's) is kept after a reload (#1551).
About shows the public URL beside the local one; magpie web shows it as the
gateway's address and the MCP server's, the app keeps those local. Without
MAGPIE_PUBLIC_URL Connect starts at this computer's. Every language,
Chromium and WebKit, at 1100 and 420 wide.

`provider-picks-stay.test.cjs` checks that the models picked in one
provider's editor never go to another's (#464): a Refresh or a Forget whose
list comes back after the editor was left for another provider's leaves that
editor with its own picks only, none shown as added by hand, and its own
Refresh and Forget keep them. In the editor they were pressed in, a pick not
yet saved and an id typed in that the vendor doesn't list (added by hand)
outlive both, and Save sends them. No click moves the page. English and
Chinese, Chromium and WebKit, with `/api/plugins` faked.

`quota-curve.test.cjs` checks the quota cards' curves (#651): a line a
window under the meters, broken at a reset, a dashed even burn and a now
line, the 2 days / Cycle control turning every card without moving the page,
no curve without readings, the theme's chart colours in light and dark, and
the tray card's thin current-cycle line, in Chinese and English.

`quota-gap-why.test.cjs` checks a quota curve's stretches with no readings
(shangyuan0818 on Discord): the break between two cycles and the time since
the last reading are shaded, and pointing at one names it and says why, a
failed read in its own words, a reading that stood in with its time, and
magpie making no reading for the rest. A reading taken just past a reset
the vendor then tells a few minutes later is one line with the one before,
not a dot. Every language, Chromium and WebKit, the API faked.

`default-curve-palette.test.cjs` checks the default chart colours (#8403):
each neighbouring pair of `--c1`…`--c7` at CIE76 ΔE 40 or more and every
colour at least 3:1 on its card, a quota curve's first two lines and their
legend keys drawn in `--c1` and `--c2`, and the Context tab's good grade and
tools kept apart from fair's amber and results' orange. Light and dark, 900
and 420 wide, English and Chinese, Chromium and WebKit, the API faked.

`quota-window-segments.test.cjs` checks that a quota window's figure keeps
every " · " piece (#7396): a plugin's display with four, a text row, a
metered window whose display has one of its own, one and two pieces as
before, no readings, and a narrow window wrapping at a · rather than cut
short. English and Chinese, Chromium and WebKit, the API faked.

`balance-curve.test.cjs` checks a key's balance over time on the Usage page:
its readings as a line, the least-squares line since the last top-up dashed
on to zero, "Runs out in 3d at this pace" and the spend a day, a click (or
Enter) enlarging the plot and another taking it back without moving the
page, no curve for a key of one reading, and the allowances' Off taking it
away, in Chinese and English, light and dark. A key's balance typed by
hand (TonyRL on Discord) has the same curve, its title naming the balance
typed less what was spent as well as the one read. A balance read at zero or
below (nb5p on Discord: ¥-0.03 said to run out in 2 days) says "Used up"
with its spend a day and no dashes past now, even with a runsOut sent, in
all five languages at 900px and 380px; `MAGPIE_ASSETS` selects older
assets to see it fail.

`usage-accounts-off.test.cjs` checks that an account turned off or paused
(a card marked `off`) is none of what a provider has left (蛋仔 on Discord:
a ChatGPT Plus account in use and three Free ones turned off, and the tray
panel listed all four as "All 4 accounts · 30 days · free"). In the tray
panel's Usage tab the reporter's case shows the Plus card alone, with no
count and no strip; with two Plus accounts in use and a Free one off, the
panel lists the two, and its strip and the Usage page's are their 5 hours
and 7 days, the Usage page's headed "2 accounts in use", and the Usage
table's row of the provider's accounts is their mean alone. In all five languages, the panel at 320px
and the Usage page at 1200px and 560px, on Chromium and WebKit, the API
faked; `MAGPIE_ASSETS` selects older assets to see it fail.

`segs-contrast.test.cjs` reads every Off / On control on Settings › Privacy & Security
(big_yooooo on X: in the dark theme the chosen side couldn't be told from
the other). In dark the chosen option's thumb is lighter than its track by
1.5:1 or more (it was darker, 1.14:1), in light it stands off by its edge,
and its word reads at 4.5:1 and more strongly than the other's; the context
card's look buttons and the import sheet's app tabs are read the same way.
Light, dark and system dark, English and Chinese, Chromium and WebKit; the
API is faked, `MAGPIE_ASSETS` selects older assets to see it fail.

With Node.js and Playwright available, `make test-ui` manually runs the whole suite:
every `internal/gui/tests/*.test.cjs`, discovered automatically. Files are
independent and run a few at a time (`UI_TEST_CONCURRENCY`, default 2); set
`UI_TEST_CONCURRENCY=1` to run one at a time when diagnosing a flaky file.
A test that runs past `UI_TEST_TIMEOUT` (default 30 minutes; a test's own
`timeout` wins) fails, and its file's process exits with its browsers, so a
hung file can't hold a machine's suite lock (#8534).

```sh
make test-ui
```

If Playwright is installed outside the repository, set `NODE_PATH` to the
directory containing its package. The suite uses Playwright's Chromium and
WebKit binaries (`playwright install chromium webkit`). No frontend dependency
is needed by the app itself. Tested with Playwright 1.62.1.

For the callback test, `PLAYWRIGHT_CHANNEL=chrome` uses an installed Chrome
instead of Playwright's Chromium.

Set `BROWSER=chromium` or `BROWSER=webkit` for one engine. Set `ARTIFACT_DIR` to
an external directory to retain screenshots and Playwright traces, including
failed assertions. These browser checks run through `make test-ui`, separately
from `make test` (which is Go only) and from the UI preview workflow (which
only records screenshots).
The Test workflow does not run this suite.

`quota-refresh-plan-balance.test.cjs` refreshes an Ollama Cloud key whose
plan and credits are two cards of one account (one key, and two named keys),
alone and with an older whole-page read landing under it, and checks that the
page keeps one card a key, each card replaced by its own reading, in English
and Chinese on Chromium and WebKit. `MAGPIE_QUOTA_ASSETS` points it at an
older asset directory to see it fail. The API is faked.

`quota-refresh-order.test.cjs`, `usage-stale-answer.test.cjs` and
`providers-fetching-retry.test.cjs` use Node's VM and need no browser. Set
`MAGPIE_APP_JS` to another revision's `app.js` to run their behavior checks
against that source.

The request-ledger review regressions also cover the explicit data-source notes
(including the exclusion of local rejections), the local-session label, and native
panel fitting including Usage (with the desktop's 560px maximum). The detail
and content tests, along with ledger pagination and filters, bring controls into sight through real wheel input before a
click, so WebKit's wheel steps and the app's scroll protection do not fight
Playwright's automatic scrolling. Empty allowances hide their panel tab.

`session-identity.test.cjs` checks historical emails and recorded official vendors
on session-log rows. Models and current configuration do not establish historical
routes; session rows without routing evidence display "Local session", including
with a known session creator. Unknown gateway providers retain their own label.
Creator emails and recorded provider IDs appear separately in request details.
Third-party OpenCode gateway calls retain the actual relay. These regressions
run in Chromium and WebKit, English and Chinese.

`otel.test.cjs` checks OTLP export and metrics start off, endpoint and masked
headers save in English and Chinese, environment overrides are indicated, and
other preference saves retain OTLP choices. It also checks all three content modes,
reload persistence, and readable consent and full-width fields in narrow windows.
It runs in Chromium and WebKit
with the real assets and an isolated API fixture:

```sh
node --test internal/gui/tests/otel.test.cjs internal/gui/tests/otel-langfuse.test.cjs
```

`otel-langfuse.test.cjs` checks the Langfuse setup: picking Langfuse and giving
two keys saves Cloud EU's endpoint, the Basic header, the ingestion header,
metrics off and export on, and nothing is saved on one key alone; Cloud US,
Cloud Japan (still picked after a reload) and a self-hosted address change only
the endpoint. A Langfuse set up by hand opens
with its keys filled in, nothing saved on opening, and a changed key keeps its
other headers, metrics and export choice; another collector's headers aren't
carried over. Every language at 1100, 520 and 360px, in Chromium and WebKit.

`account-arrange.test.cjs` drags a subscription's accounts and a provider's
keys by their rows (no handle) in every routing mode, and by Alt+↑/↓: the
first row, its First mark and the order saved for routing agree, one save
goes out per drop, Escape and a failed save put the rows back, a disabled
account is not made first, and account text stays selectable. Each editor
is acted on once its accounts' allowances are in and drawn, as that answer
draws every row again (#4468). It runs in Chromium and WebKit with an
isolated API fixture:

```sh
node --test internal/gui/tests/account-arrange.test.cjs
```

`key-rename-once.test.cjs` renames a provider's key in its editor and counts
the page's own keys/rename requests (#3944): Escape keeps the name, typed over
or not, and draws the editor once; Enter saves it with one request, and Enter
again before the save answers sends no other. Chromium blurred the input as
the redraw took it out, and the blur saved the name after Escape and sent
Enter's twice. In Chromium and WebKit, English and Chinese.

`routing-account-order.test.cjs` checks that Routing's live stage seats each
provider's accounts and keys in the order its page lists them and a drag sets
— the order the gateway tries them — not by name nor as one request weighed
them (#217): one request through a group of a subscription, a provider's keys
and a plugin's accounts, weighed least used first, reads in each list's order;
after the subscription's accounts are moved with Alt+↓ in its editor and the
plugin's rearranged, the stage, shown again without a reload or a new request,
reads in the new orders. It runs in Chromium and WebKit, in English and
Chinese:

```sh
node --test internal/gui/tests/routing-account-order.test.cjs internal/gui/tests/update-auto.test.cjs
```

`seg-contrast.test.cjs` checks the header's view switch and the text buttons
against WCAG AA (#477): with the window light, dark, and dark by the system's
choice, it reads the colours the browser computed, each background laid over
the ones under it, and asserts that the switch's other views on its track, the
view shown on its thumb, and a text button on the page, a card and the inset
editor read at 4.5:1 with margin (4.7), and that the thumb stands off the
track by more than it did (1.2:1 light, 1.5:1 dark). It runs in Chromium and
WebKit, in English and Chinese:

```sh
node --test internal/gui/tests/seg-contrast.test.cjs
```

`agent-grip.test.cjs` checks an agent row's grip: with the pointer away no
row in the Agents list draws it (always there it was clutter, the owner:
一直出现太丑了), the row under the pointer draws it in its left margin, beside
its logo, and it goes again when the pointer leaves; the logo stays the logo
on hover (no second grip over it); dragging the grip
moves the row, and clicking it opens the row's menu, whose Hide puts the row in the fold
at the foot of the list. Opened, the fold's Show button is there without the
pointer on its row, and brings the row back; no click moves the page. It runs
in the window and the tray panel, in Chromium and WebKit, in English and
Chinese:

```sh
node --test internal/gui/tests/agent-grip.test.cjs

`account-models.test.cjs` keeps an account of a subscription, and a key of a
provider, for some of the provider's models only (#474): an account with a
list of its own has a badge saying how many, always shown, and one without
says All models on hover; a click opens the provider's models under the row
as chips, Save waits for one picked and posts `provider/accountmodels` with
the account (or the key's id) and the models picked, All models posts none,
and the badge then says what it has. A click moves no row and scrolls
nothing; a subscription with one account has no badge; no border stripes,
every string has its Chinese. It runs in Chromium and WebKit, in English and
node --test internal/gui/tests/account-models.test.cjs

`favorite-star.test.cjs` checks a model's favourite star in the model
picker (#482): not a favourite, an outline star on hover; a favourite, a
filled star shown always, with its title and aria-pressed to match. In the
window and the tray panel, light and dark, English and Chinese, Chromium and
WebKit:
node --test internal/gui/tests/favorite-star.test.cjs

`claude-picker-fold.test.cjs` checks Claude Code's model picker (#496): the
models magpie serves on the very account Claude Code is signed in to fold
into one row after Claude Code's own, though the account comes after the
providers the user added (Claude Code headed once); a click or Enter opens
and closes it in place, the page not moving and the keys left to the
filter (the arrows, Esc); the value set is a row of its own; a query shows
every row it finds, so an id typed in full is picked with Enter; an alias
and its dated id are one row, the dated one's while it is the value set or
starred where the alias isn't. Chromium and WebKit, English and Chinese,
the API faked:
node --test internal/gui/tests/claude-picker-fold.test.cjs

`list-sort.test.cjs` checks the installed lists' order, the reader's pick
(#481): the Library's MCP servers and the installed plugins by name A→Z (the
plugins no longer in the order they were installed) or Z→A, and the
Library's skills by source, as before, or as one flat list by name A→Z or
Z→A; each list keeps its own pick through a reload, and a pick leaves its
control where it was on the screen. It runs in Chromium and WebKit, in
English and Chinese:
node --test internal/gui/tests/list-sort.test.cjs

`quota-name-translated.test.cjs` holds the rule that a window's name is
what magpie translates while its display is shown as it came (#1001): a
plugin that puts its sentence in the display keeps the card English in
every language, as the ZCode plugin's claim line did. The fixture is that
line with its name a sentence magpie knows and a display of the plugin's
own ("1 · ZCode Trust Build"); the name reads in the language and the
count and plan name do not. It covers every language magpie has (en, zh,
zh-TW, ja, de), and each is rendered at 440, 560 and 1000px in Chromium
and WebKit — a translated name is a sentence, and `.quota-labels > span`
is nowrap with no ellipsis, so one wider than its `.quota` is cut off
mid-word in silence. 440 is the narrowest the card is seen at and 560 the
window minimum; 1000 alone could never catch a name that is too wide:
node --test internal/gui/tests/quota-name-translated.test.cjs

`quota-pools.test.cjs` checks Antigravity's allowance a row a pool of
models, each with its 5-hour and its weekly window (a user on Discord: the
three models read the same, show the 5 hours and the week left): windows
that name a `pool` show as the pool's 5 hours then its 7 days, Gemini
first, on the Usage page's card (the pool's models in the tooltip), the
menu bar panel's four rings (Gemini 5h, Gemini 7d, Claude 5h, Claude 7d,
each label whole) and the provider's account rows (a pool's name, then its
5h and 7d meters); "Every model" lists the models' own windows, not the
pools' again, and back, without moving the page. Claude Code's windows are
as they were. No left-border accent; English and Chinese, Chromium and
WebKit, with `/api/plugins` faked:
node --test internal/gui/tests/quota-pools.test.cjs

`plugin-progressive.test.cjs` checks the Plugins page is drawn in parts
(#488) while `/api/plugins/market` never answers: Installed from
`/api/plugins` at once (no skeleton, no update chip yet), Discover's cards
from `/api/plugins/listings` with their buttons waiting on npm, and once
`/api/plugins/npm` answers (held until then) the downloads, the version,
Install and the installed plugin's "v… out". It runs in Chromium and
WebKit, in English and Chinese:
node --test internal/gui/tests/plugin-progressive.test.cjs

`plugin-readme-math.test.cjs` opens a plugin whose README has TeX math
(magpie-speed-lab's own lines, KaCli on Discord) and checks it is drawn
as MathML by Temml, which the page asks of magpie (`vendor/temml`) only
then, once, and never of another host; a README with none loads nothing.
Both display formulas are block math, the inline ones keep their place in
bold and emphasis, prices ($5 and $10), code spans, a fence and an
escaped `\$` stay words, and math Temml can't read keeps its source. A
display formula wider than a 420px window scrolls inside its own line and
never the page. All five languages at 980px and 420px, Chromium and
WebKit; the API is faked, `MAGPIE_ASSETS` selects older assets to see it
fail, and `ARTIFACT_DIR` keeps screenshots:
node --test internal/gui/tests/plugin-readme-math.test.cjs

`plugin-readme-mermaid.test.cjs` opens a plugin whose README has
```mermaid diagrams (magpie-advanced-provider's own lines, then
privacy-gate's flowchart and powercontext's sequence diagram) and checks
each is drawn by Mermaid, which the page asks of magpie
(`/vendor/mermaid/mermaid.min.js`, unpacked here from
`internal/artifact/libs/mermaid.js.gz`) only then, once, and never of another host; a README
with none loads nothing. Each is a picture of well-formed SVG with its
labels as SVG text (edge labels, a `<br/>` as two lines), in the window's
colours, light and dark; HTML and a `click` in a label neither run nor
load, and a block Mermaid can't read keeps its source. A wide diagram
scrolls inside its own box at 420px and never the page. Words on a box the
author coloured without a text colour can be read (4.5:1 against the fill
the block names) in both themes, one block for each way a fill is set, and
a text colour the author gave is kept; so can the words Mermaid colours
itself in a mindmap's root, a git graph's branch names and a C4 diagram,
whose lines show on the card; a mindmap's words are inside their nodes and
centred, whatever the node's shape; a pie's slices, a chart's bars and
lines and a radar's curves are `--c1` to `--c7`, and a diagram's own theme
or colours stay. All five
languages at 980px (light) and 420px (dark), Chromium and WebKit; the API
is faked, `MAGPIE_ASSETS` selects older assets to see it fail, and
`ARTIFACT_DIR` keeps screenshots:
node --test internal/gui/tests/plugin-readme-mermaid.test.cjs

`lightweight.test.cjs` checks Settings → General's Lightweight mode row
(#580): off for a user who never chose, On and Off saved as `lightweight`
true and false without the page moving, another setting's save keeping the
choice or leaving it unchosen (no `lightweight` posted), no left-border
accent, and no such row on a browser's page (`web`). English and Chinese,
Chromium and WebKit, with `/api/settings` faked:
node --test internal/gui/tests/lightweight.test.cjs
```

## Mobile Web

`mobile-web.test.cjs` checks all eight web pages and their navigation in
Chromium and WebKit, English and Chinese, at touch widths 360/390/430/820.
Agent fixtures include model/effort controls, Codex's subagent/sign-in squares
and omp's three role squares. Every phone field must stay inside its row, model
names must be readable, and each picker must open; desktop comparisons use
those same populated rows.
It checks that Library's folder button is reachable, Usage tokens, costs and
stat explanations are readable, and chart dates do not overlap. The buttons
to play the recap, see the yearly totals and fold the entry must all fit.
A released touch's continuous scroll can outlast the input window, while scripts cannot
move an idle page, including after momentum stops. This uses Settings → Allowances
at 390×600, where the real settings rows leave room to scroll. The API is faked;
no user configuration is read or changed.

At desktop widths 900/1280, screenshots are compared with the same pages from
`origin/main`. Dimensions must match; a pixel counts as different only when
any RGBA channel differs by more than 48, and more than 300 such pixels fails.
This tolerates Chromium's small antialiasing differences while still detecting
layout changes. Fetch that branch before running; set `BASE_REF` to another
local Git ref (`HEAD` for a self-comparison) to select a particular baseline.
PNG decoding uses the copy bundled with Playwright, without another dependency.
Both pages wait for the totals to appear and for the empty allowances
heading to disappear before comparing. If the earlier page names the year
in its scope line, it must match the new heading. The screenshots leave
out just those two entries and compare the rest of Overview.

```sh
node --test internal/gui/tests/mobile-web.test.cjs internal/gui/tests/old-webkit.test.cjs
```

`phone-no-sideways.test.cjs` (#4943) opens every top-level view, Usage's four
tabs and Settings' tabs on an iPhone 13 in the dark theme, filled with long
names (accounts, a group, sessions, model ids, 30 requests). The document and
the open view are no wider than the phone, nothing runs past its sides outside
a box that scrolls on its own, and no empty band is held sticky at the view's
foot (bars of buttons held there are meant); the Requests table's stand-in
scrollbar stays hidden on a touch screen.
At 375px in all five languages and at 390 and 430 in English, Chromium and
WebKit. `MAGPIE_ASSETS` points it at older assets to see it fail.

```sh
node --test internal/gui/tests/phone-no-sideways.test.cjs
```

## Routing request metrics

`routing-request-metrics.test.cjs` checks request-row cache hit rates (cache
reads divided by uncached input, cache reads and cache writes across billable
tries) and output speeds (reply output over the time after its first token).
It covers known zero hits, missing historical tiers, unstreamed and burst
replies, retries, unfinished and failed requests, the cache-rate description
in the story, weighted session cache rates and decode speeds (with coverage
in tooltips), folds, history, live updates, narrow layouts and persisted
metric choices. Missing values are omitted from request rows and session
headings; known zero cache rates and costs remain visible. The first-token
label matches the metric picker and the Chinese routing story.
Request and session token totals have tooltips with exact uncached input,
output, cache-read and cache-write counts. Billable retries are included and
explained; missing historical tiers and partial session coverage are explicit.
The six choices apply immediately while the menu stays open, with focus
kept on the checkbox. Mouse and keyboard changes work in both directions,
including when none are selected.
It runs in English and Chinese on Chromium and WebKit. Set `ARTIFACT_DIR`
to keep screenshots. APIs are isolated fixtures.

```sh
node --test internal/gui/tests/routing-request-metrics.test.cjs
```

`routing-columns.test.cjs` checks that side-by-side requests get more room
than accounts, whose column stays between 280 and 400 CSS pixels. It checks
aligned list bottoms, account model labels, and no horizontal overflow at
940, 1100, 1440 and 1920 pixels, then the full-width stack at 700 pixels.

```sh
node --test internal/gui/tests/routing-columns.test.cjs
```

`routing-scroll-end.test.cjs` wheels the Routing page to its end while the
trace redraws it, at 440x620, 600x700, 900x500, 1200x600 and 1400x700, and
checks that it stays there (#1249: in WebKit, container queries pulled it
back). It also checks the stage, request and column layouts that those
widths select. `context-scroll-end.test.cjs` does the same on Usage's
Context tab, with a session open, across its timed reads. Both run in
English and Chinese, on Chromium and WebKit.

```sh
node --test internal/gui/tests/routing-scroll-end.test.cjs internal/gui/tests/context-scroll-end.test.cjs
```

`routing-scroll-while-flying.test.cjs` wheels the Routing request list down
while a request comes in every 600ms, the magpies flying (@shittosurunano
on X), then holds it still as more come. Frame by frame, the row in sight
must never move down on the screen, the page must not move under the
list's wheel, and a list back at its top stays there. The tray panel's
Routing tab, scrolled down, must keep its scroll as requests come. Chromium
and WebKit, at 986 and 560 pixels, in English, Chinese, Traditional
Chinese, Japanese and German; `MAGPIE_ASSETS` points it at other assets.

```sh
node --test internal/gui/tests/routing-scroll-while-flying.test.cjs
```

## Automatic Codex title grouping

`routing-sessions.test.cjs` checks automatic grouping after a Codex title write,
conflict revocation, costs and folds, plus name refresh on large history days.
It uses isolated API fixtures in English and Chinese on Chromium and WebKit.

```sh
node --test internal/gui/tests/routing-sessions.test.cjs
```

## Names on an agent's settings

`agent-field-names.test.cjs` checks that every setting in a connected agent's
opened row is named, in the window and in the tray panel, in English and
Chinese. A setting nobody has picked is the agent's own logo on the shut row,
for want of room, so Aside's four task roles and its picture model all read
"default" under one logo there; the panel already names them as its rows open
and the window now does the same. It also checks that no name is cut short by
its column (Aside's `standard`, Claude Code's `thinking`, in the panel's 44px).
It uses Settings → Agents at 1240×900 and the panel at 440×720. The API is
faked; no user configuration is read or changed.

```sh
node --test internal/gui/tests/agent-field-names.test.cjs
```

`import-row.test.cjs` checks the row of an app magpie is added to by a link
of its own (Cindy) on the Agents page: a line under its name says whether
magpie is added (green once it is), its button stands where the other rows'
model picker does, as wide and lined up with it at 960 and 700px, and a click
opens the app's link. English and Chinese, Chromium and WebKit.

`omp-profile-connect.test.cjs` checks an omp named profile's switch (#1187):
clicking **omp · work** posts `/api/agents/connect/omp%23work`, not a path the
browser cuts at `#`. A query string on the same page (`/api/usage?period=today`)
stays a query. English, Chromium and WebKit. The API is faked. Without the `#`
encoding in `api()` the posted path is `/api/agents/connect/omp`.

```sh
node --test internal/gui/tests/omp-profile-connect.test.cjs
```

`privacy-hides-accounts.test.cjs` checks that Privacy's Mask personal data
hides the accounts on screen too (inaction on Discord): until Hide accounts is
chosen on a computer it follows the setting, so Usage's email address is
blurred and its button pressed; an address shown on purpose with the button
stays shown; on Settings › Privacy & Security, turning Mask personal data on turns Hide
accounts on, and Privacy's own Hide accounts row says so and turns it off,
without scrolling. English and Chinese, Chromium and WebKit.

`cli-path.test.cjs` checks Settings › About › Command line (PAMI on Discord):
it says what `magpie` in a new terminal runs, with a dot for each shell (no
left border, no native select); Add to PATH posts `/api/cli` with no shell and
the row turns green, a shell whose PATH lacks the folder has a button naming
its profile that posts that shell alone, and no click scrolls. On Windows it
lists PowerShell and cmd with no profile buttons, and a program not named
magpie.exe (the site's portable download, #942) is said to get a magpie.cmd
that runs it, in Add's tooltip, the row and the status; a translocated app gets no
button. Every string has zh, ja and de. English and Chinese, Chromium and
WebKit; the API is faked, no shell profile is read or written.

```sh
node --test internal/gui/tests/cli-path.test.cjs
```

`update-mirror.test.cjs` checks Settings › About › Download source (#893):
the row says updates come from usemagpie.ai, then GitHub; Use a mirror… opens an address field,
an http:// address is refused with the reason in red and the draft kept, an
https:// one saved with Enter posts `/api/settings/update-mirror` and is
shown, and Remove mirror posts an empty mirror. A download that failed through
the mirror says so on the Version row and offers Download from GitHub, which
posts the empty mirror then `/api/update/install`. No native select, no left
border, no click scrolls. English and Chinese, Chromium and WebKit; the API
is faked.

```sh
node --test internal/gui/tests/update-mirror.test.cjs
```

`update-network.test.cjs` checks the Version row after a download the
network broke off (`network` in `/api/update`, AIMetaPhD on X): it says
the download broke off, a network problem, and that Check tries again or
the release page has it, with no address and no raw error in the row.
Check asks `/api/update/check` again, and the release page is offered.
Every language, Chromium and WebKit, at 1100 and 390 wide, no sideways
scroll; the API is faked.

```sh
node --test internal/gui/tests/update-network.test.cjs
```

`lane-limit.test.cjs` checks each key's and account's own limit on requests
at once (#892): its row's pill says what runs and waits under it while
requests are out ("1/1 running · 2 queued"), read again from `/api/lanes`
every two seconds and written into the same pill, else its limit (its own or
the provider's); a row with none shows it on hover only. A click opens the
app's menu (no native select, no scroll): a number, the provider's (null) or
Other… typed in place, each posted to `provider/accountconcurrency`. The
editor's Queue size and Queue wait sit under Concurrency, as narrow, labels
on one line, saved with it and refused out of range. No left border; every
string has zh, ja and de. English and Chinese, Chromium and WebKit.

```sh
node --test internal/gui/tests/lane-limit.test.cjs
```

`ledger-protocol.test.cjs` checks the protocol each request was sent
upstream in, on Usage › Requests (蓝猫 on Discord): a row translated from
its agent's protocol is tagged "Chat → Anthropic", one sent as it came
"Anthropic" or "Responses", one read from a session file nothing. A
request's details say Protocol and the upstream's own stop reason, when it
gave one. A click opens the details and moves nothing; no left border;
every string has zh, ja and de. English and Chinese, Chromium and WebKit.

```sh
node --test internal/gui/tests/ledger-protocol.test.cjs
```

`ledger-badge-narrow.test.cjs` checks the badges under Usage › Requests'
provider and account at 1400, 900, 700 and 420 wide (@moonnoon94237 on X,
magpie web in Firefox): a long one too wide for the capped cell ends in an
ellipsis inside it, with a letter left, and its tooltip starts with it
whole; a short one stays whole; every badge keeps its height and nothing
runs past the cell. magpie web and the app, every language, Chromium and
WebKit, and Firefox with `BROWSER=firefox`. `MAGPIE_ASSETS` points it at
older assets; `ARTIFACT_DIR` keeps a screenshot of each.

```sh
node --test internal/gui/tests/ledger-badge-narrow.test.cjs
```

`library-rtk-nohook.test.cjs` checks that an agent RTK has no hook for
(DeepSeek Harness) is listed in Library › RTK with a No RTK hook tag saying
why, and that its switch can't be turned on, while Pi's can. Grok Build's
tag gives its own reason and rtk-ai/rtk#2136, never dsh's #3847. English
and Chinese, Chromium and WebKit.

```sh
node --test internal/gui/tests/library-rtk-nohook.test.cjs
```

## Local Provider Discovery

`provider-discovery.test.cjs` checks the automatic Providers-page hint on
Chromium and WebKit: discovery runs without blocking the list or resetting an
Add-sheet search, details are read only when the picker opens, and only selected
entries are imported. It covers refresh after partial and complete imports,
late scan responses, a prominent first-use hint and a compact entry beside Add
provider for existing users, a later visit finding new configurations,
persistent dismissal across reloads and partial imports, newly added or changed
configurations without selecting previously ignored entries, manual import of
ignored entries, a scan containing only an ID collision or a disabled Alma
provider (no hint, but both remain selectable in manual import), an empty scan,
a failed scan, and a narrow window. The main flow runs in English and
Chinese; all credentials and API responses are fixtures. Run with
`node --test internal/gui/tests/provider-discovery.test.cjs` and the Playwright
environment described in this file. `TestLocalProviderDiscovery` exercises the real
readers and summary endpoint in an isolated home, including duplicate and
unimportable entries, unreadable sources, stable fingerprints despite ID
collisions, changed configuration fingerprints, excluding unticked collision and
disabled Alma entries while preserving the add-key case, and keeping credentials
server-side.

## Filters typed through an IME

`filter-ime.test.cjs` covers #1055: a digit typed into the Routing page's
group filter went in twice (1, 2 → 1122), because the filter's own input
event drew its row again and took the field out of the page while an IME
committed. It types into the routing group filter, a provider's keys filter
and the plugins search, through an IME in Chromium (CDP's
`Input.imeSetComposition`, then `Input.insertText`) and by key in WebKit,
and checks one character a key, the focus, the caret, and that the field
never leaves the page. The rows around each still follow it: the groups and
keys it matches, the routing header in the other language after
`setLocale`, the plugins listings arriving while the reader types. In
English, Chinese, Japanese and German, at 1100px and 440px. `MAGPIE_FILTER_ASSETS` points it
at another assets folder, to see it fail on the old code.

## Volcengine Ark access key

`volc-access-key.test.cjs` covers #1427: an Ark provider's editor (saved or
being added) asks for the account's AccessKey ID and Secret Access Key, which
the Usage page reads the Coding or Agent Plan's windows with. The saved Secret
is never in the page: only that one is saved, as the placeholder. Save posts
the ID and a Secret only when a new one was typed; Remove posts
`clearAccessKey`; an ID with no Secret is refused before anything is posted.
A relay and DeepSeek have neither field and post none. Every string is in
zh, zh-TW, ja and de. English and Chinese, Chromium and WebKit.
`TestProviderSaveKeepsVolcengineSecret` checks the server side.

```sh
node --test internal/gui/tests/volc-access-key.test.cjs
go test -tags nogui ./internal/gui -run TestProviderSaveKeepsVolcengineSecret
```

## Tencent Cloud SecretId and SecretKey

`tencent-access-key.test.cjs` covers #1574: Token Plan 企业版's usage is told
only to the account's SecretId and SecretKey, so a Tencent Cloud provider's
editor asks for them, named so, with Tencent's hint, at the two Enterprise
plan regions alone (the preset's `accessKeyRegions`). At the personal plan
or pay as you go they are hidden and come back when an Enterprise region is
picked; a SecretId with no SecretKey is refused only where they are shown.
The saved SecretKey is never in the page; Save, a new SecretKey and Remove
post as Ark's do. Saved at Enterprise, saved at the personal plan, and being
added; 420px wide with no sideways scroll; every string in zh, zh-TW, ja
and de. English and Chinese, Chromium and WebKit.
`TestProviderListTellsTencentAccessKey` checks what the listing tells.

```sh
node --test internal/gui/tests/tencent-access-key.test.cjs
go test -tags nogui ./internal/gui -run TestProviderListTellsTencentAccessKey
```

## Alibaba Cloud Token Plan AccessKey grants

`alibaba-ram-grants.test.cjs` covers MetalHqa's report on X: what an
Alibaba Cloud Token Plan's AccessKey needs to read the plan's usage is said
under the editor's AccessKey ID (`ALI_RAM`), in the reader's language, and
the Secret's hint no longer says any Model Studio RAM user will do. A card
refused with `aliRAMHint`, read from `alibaba_usage.go` itself, says the
same grants in the reader's language with the raw refusal in its tooltip.
@ZDegress on X: the note names the custom policy allowing
`modelstudio:GenerateCLIAccessToken` too, and a card whose token mint was
refused `NoPermission` (`aliNoPermission`'s words, read from the Go source)
names that action and the custom policy in the reader's language, not the
key or the whole list, with the policy in its tooltip. Volcengine's editor has no such note. 420px with no sideways scroll; all
five languages, Chromium and WebKit.

```sh
node --test internal/gui/tests/alibaba-ram-grants.test.cjs
go test ./internal/provider -run 'TestAliGatewayRAMNotAuthorised|TestAliMintNoPermission'
```

`plugin-kernel.test.cjs` holds the window's plugin kernel (`kernel.js`) to
its error boundary, with the Gateway page, the first page a plugin draws
(`assets/plugins/gateway/`). With the page's drawing made to throw, the page
says "This page stopped working", the error and Try again (role alert,
translated, no sideways scroll); nothing escapes as a page error, Providers
still opens, and back on the page nothing half drawn shows. Fixed, Try again
draws the page whole, translated, with its Connect fold working. The page's
`callsPage` setting shows 10 calls at a time from boot.js's `pluginConfig`,
and 50 once Plugins › Built-in sets it. Chromium and WebKit, every language,
1100 and 420 points.

```sh
node --test internal/gui/tests/plugin-kernel.test.cjs internal/gui/tests/builtins.test.cjs
```

`quota-curve.test.cjs` also checks per-account historical cycle selection in
all five languages and both engines at 440px: natural expiry, an early
manual reset and an unscheduled refill with an unchanged deadline. The
historical legend and pace use the selected readings; other accounts stay
on their own cycle, missing short-window history is not invented, and
selecting a cycle does not scroll. `MAGPIE_QUOTA_ASSETS` selects an older
assets directory to verify the regression fails before the picker existed.

Historical quota selections also update the 5-hour and weekly meters from
the last readings inside the selected interval. The cycle menu describes
observed duration rather than the nominal window name. Regression checks
cover missing windows, historical end and sampling dates, Used/Left,
restoring live values on 2 days/current cycle, and hiding live account
controls while inspecting history.

A past cycle lists the windows recorded in it, whatever the plan has today
(Norethcy on X): a 5-hour window gone with Plus is back, first, in the cycles
it was read in, also for a remote card and a pool's window; one the account
has only since isn't in the cycles before; a window named anew is one row
with the readings of both names; a window without a limit since keeps its
one row; what the user hid stays away; and a window gone has no estimate.
The current cycle, 2 days, 7 days and the tray stay with today's windows.


`quota-curve.test.cjs` also checks that a completed cycle loads its own
5-hour and weekly whole-window estimates from
`/api/usage/quotas/history/holds`, never today's (#2009). It shows
"Loading…" while the answer is pending and drops an answer that arrives
after another cycle was picked. It reuses a cycle's answer until the card's
Refresh. A window the server can't reckon says "not enough data" with its
reason, and one with no estimate and no reason shows nothing, as a live card
does. Both engines, at 440px. The reckoning itself is covered by
`TestHistoricalWindowHoldsUsesEachWindowsOwnReading`,
`TestWindowHoldsResetBeforeRefillReading` and
`TestWindowHoldsDryAgainAfterReset`.

## Browser access

`browser-access.test.cjs` checks Settings › Network and sharing › Browser
access, the app's own page served to a browser: Off, This computer and
Local network posted to `/api/web-page`, the link shown with its key as
"…" and copied whole, New key, the port with Apply and a taken port's
reason, the "Not encrypted" row on the local network, no native select or
left border, nothing wider or cut off at 360px, and no such section (nor a
read of it) in a browser on the page. Every language, Chromium and WebKit,
with the API faked.

## Instance name

`instance-name.test.cjs` checks a browser tab's title names the magpie it
shows (starballl on X): "<name> · magpie" from the first paint with
MAGPIE_NAME's name, the Name field under Settings › Network and sharing ›
Advanced (closed until a name is set, the variable's name its placeholder),
a saved name trimmed and in the title at once, a cleared one back to the
variable's, Advanced open after a reload with a name, nothing wider than
360px, and the app's own window still "magpie". Every language, Chromium
and WebKit, with the API faked.

## Inner scroll boxes keep the wheel

`inner-scroll-contain.test.cjs` wheels a box that scrolls inside a page past
its foot and its top and checks the page's scrollTop didn't move: Routing's
requests list grouped by session (the reporter's "No session ID" rows, en
and zh, two sizes), and boxes of each kind added to the same page (calls'
bodies, Sessions' talk, model lists, Library picks, diffs, and a new box
naming no rule). A list too short to scroll and boxes that scroll only
sideways still let the wheel move the page, and the model chips in a short
window still pass it on (#833). Every rule in every stylesheet under assets
that scrolls a box vertically is built from its selector, filled and pointed
at, and has to hold the wheel; one that doesn't is named by file and
selector. With the engine made to lack overscroll-behavior (Safari 15),
compat.js still keeps Requests' list's wheel. Chromium and WebKit.

## The sidebar's icons play on hover

`nav-motion.test.cjs` checks the icons' motion (the owner, 12-18: an icon
acts out what it means). With no browser: every part class an icon in
`index.html` or `NAV_SUB_IC` names has a rule in navmotion.css, each
keyframe it names is there, nothing runs past 450ms with its delay, and
nothing eases in. In the browser, on Library, Usage, Plugins and Settings:
each page's row, each sub-list row and Settings' gear plays as the pointer
comes onto it, and comes to rest after (no `.nav-play`, no part moved, a
part shown only in play hidden, a drawn line whole); moving about inside a
row plays it once, coming back plays it again; Agents is a bot, not a
prompt. With the system's reduced motion, and with Settings' Reduce motion
turned on before the motion loads and after, nothing plays. At rest the
Library is a book closed along its spine, its pages turning from there, the
< > of Artifacts are open and keep off the window's frame as they part, and
a Sessions bubble's left edge runs into its tail in one line, wherever each
is drawn (the sidebar, Usage's Sessions row, the Library's part bars;
kolapapa2021 on X). Every language,
Chromium and WebKit; `MAGPIE_ASSETS` selects older assets to see it fail,
`BROWSER` and `LANGS` narrow a run.

```sh
node --test internal/gui/tests/nav-motion.test.cjs
```

## A link out opens something

A box with an arrow leaving its upper right corner says "opens somewhere
else". m0eaki on X took the button that keeps a skill out of the skill
router for a link to the skill's page, as it was drawn that way.
`linkglyph.cjs` tells that drawing by its shape, however its path is
written. `skill-router.test.cjs` holds the button to another drawing, a
different one on than off, `group-share.test.cjs` a routing group's Share…,
and `usage-count-client.test.cjs` Usage's Count … on its own. A new control
that opens nothing asks `linkglyph.cjs` too. `MAGPIE_ASSETS` selects older
assets to see each fail.

## Boxes read in one step

A page that is still loading, or watching a run, draws its rows and cards
anew. `locator.boundingBox()` and `locator.evaluate()` find the element in
one message and measure it in the next, so one replaced in between has no
box and no style: the test fails on a page that is right, or an `if (box)`
skips what it was to check (#7735, the Library's memory rows). Look up and
measure in one `page.evaluate`, or in `locator.evaluateAll()`, which does
both in one message: `one-step.cjs` has `boxes` (every box wanted, all at
one moment), `cutOff` (parts that reach out of their box) and `overflows`
(text wider than its element). A control is brought into sight
by the reader's wheel before it is pressed (`reach` in `reader.cjs`): the
page puts back a scroll of Playwright's own, sometimes only once the next
control is being pressed (#9012, `library-memory-scope.test.cjs`).

## A page's first load has a minute

`nav-timeout.test.cjs` reads every GUI test file, with no browser: a page
given a default timeout under a minute (most files give 5s, a click's bar)
is given `setDefaultNavigationTimeout` of at least a minute too, as
Playwright otherwise holds `page.goto` and `reload` to the click's bar and
a busy machine's first load of app.js, i18n.js and the plugins takes
longer (claude-switch-only, #4470). It names each file and page that
hasn't.

```sh
node --test internal/gui/tests/nav-timeout.test.cjs
```

## A read asked as the page goes isn't a page error

From when a page's next document is asked for (a reload, a `goto`, a link)
until it comes, WebKit refuses each read the page still asks for and calls it
a page error, "… due to access control checks.", even when the page catches
it. A test with a plain `page.on("pageerror", …)` went red the first time a
busy machine left a read to ask then, some 40 files one at a time (#9680).

So `require("playwright")` in this folder loads `playwright.cjs`: this
folder's `package.json` has that name, and Node looks there before
`NODE_PATH`. It is the Playwright installed, except that a WebKit page
doesn't report those reads (`page-going.cjs`). A test file needs nothing for
it, run alone or with the rest. A read that fails on a page that stays is
still a page error, whatever its words. For another file of the installed
Playwright's, ask `require("./playwright.cjs").installed("playwright/…")`.

`page-going.test.cjs` checks which errors are left out, with no browser, and
`page-going-browser.test.cjs` asks Chromium and WebKit.

```sh
node --test internal/gui/tests/page-going.test.cjs internal/gui/tests/page-going-browser.test.cjs
```

## A ResizeObserver loop's notice isn't a page error

A page whose size watch changes a size it watches makes WebKit log
"ResizeObserver loop completed with undelivered notifications."; the rest is
told at the next frame, and nothing is lost. Playwright gives it as a page
error, so any test that asks for none went red on it now and then, in WebKit
only (#9155). `playwright.cjs` leaves it out for every WebKit page
(`page-loops.cjs`), so a test needs no filter of its own. A test about a page
whose sizes must settle at once asks to be told, before it listens:

```js
const { loopNoticeCounts } = require("./page-loops.cjs");
loopNoticeCounts(page);
```

```sh
node --test internal/gui/tests/page-loops.test.cjs
```

## A page error no one listens for

A test that forgot its `page.on("pageerror", …)` stayed green while its page
threw. In Chromium and WebKit, `playwright.cjs` now throws an error no one
listens for from the test's own process (`page-unheard.cjs`), and Node's
runner fails the running test with it. A test that listens, on the page or for
its context's `weberror`, judges its errors itself. The blank page a context's
init scripts run on before the test gets its page is left out: localStorage
refuses them there.

```sh
node --test internal/gui/tests/page-unheard.test.cjs
```

## Logos that show on both grounds

`icon-one-tone.test.cjs` draws every logo that `icon()` shows as a picture
(`*-color.svg` and the PNG set) on the dark and the light card, and measures
from a screenshot how much of each stands apart from the ground. It also
opens the Plugins page's Installed row for Open Design, whose picture
(`fixtures/opendesign-favicon.svg`, the real open-design.ai favicon) is one
tone, #26251E. It checks that the row draws that picture as a mask in the
text colour, and that it shows in both themes, all five languages, at 980px
and 420px, in Chromium and WebKit (chen2652). `ARTIFACT_DIR` keeps the row's
screenshots.

The community badge's shield and the card's counts (star, person, heart,
downloads) are held level by `icon-text-align.test.cjs`, with every other
glyph beside words. `plugin-badge-align.test.cjs` is gone (11-23): it
measured the icon against the words' whole ink, descenders and "/week"
included, so it asked for a .1em nudge down that sat the person 1.5 device
px below its count in the real app. Against the digits, headless Chromium
and WebKit read the same row 0.4 to 1.3px apart by language (each picks
its own font for the digits), so a screenshot bound of 1px held either way.

`icon-text-top.test.cjs` holds the rule beside it (the owner, 11-28): an
icon beside words of two or more lines, taller than the icon, meets the
top of the first line's capitals, and beside one line it stays centred. It
finds the pairs by geometry on eleven pages (Agents, Providers, the Add
sheet, the three Plugins tabs, Library, Sessions, Usage, Settings and the
tray panel), in Chromium and WebKit, all five languages, at 1180px and
420px, with the Installed list the owner showed: a five-line Providers Hub
among two- and three-line rows. It reads the capitals' top off an H put
before the first line's words, at 4x, and allows 0.75px, as a row at a
fractional height has its text and its picture snapped to device pixels
apart. Its `ALLOW` leaves the Add sheet's partner tiles and the Usage rows
to partner-tile-top and usage-row-logo-top, which hold a logo to its
name's own letters. `SHOW=1` prints every pair; `PAGES`, `LANGS`, `WIDTHS` and
`BROWSER` narrow a run.

`settings-name-centre.test.cjs` holds the other side of that rule
(selenoskia on X, 11-30): a row with no icon keeps its words centred. In
Settings a row's line rests out of sight, so its name is one line beside a
taller control, and held at the top it sat 4.4px high (Allowances' Menu bar
cost, Allowance display, Currency, Number units; Tracing's rows by a rule
of their own) while rows with no line were level. It opens every tab
Settings shows, in Chromium and WebKit, all five languages, at 1100px and
420px, and names each row whose one-line name is more than 1px off the
middle of its box inside its padding. `MAGPIE_ASSETS` runs it at older
assets.

## Requests' In without the cache

`ledger-in-uncached.test.cjs` checks Settings › Usage › Advanced › In
without cache (JonahFu on X): folded and Off at first, in the app and in a
page served to a browser; On saves `inUncached`, another save keeps it, Off
saves false, and no click moves the page. With it on, the Requests list's In
is the vendor's in beside the cache columns and with them left out
(`.led.tight`), and the header says so; with it off, the whole prompt as
`ledger-in-whole` has it. Every language, 1100 and 390 wide, Chromium and
WebKit; the API is faked.

## A page whose frames are slow still scrolls

`view-slow-frames.test.cjs` makes every frame take 400ms, the one right
after a wheel or a lift too, as WebKitGTK drawing the Library's long MCP
list on a slow Linux machine did (aublurer on X, Omarchy). The wheel still
moves the Library's MCP list and the Agents page as far as it asks, the
scrollbar's drag follows the pointer (lifted at once, as WebKit sends its
scrolls only after the lift), the wheel goes back up once frames are
fast again, a scroll by code at rest is still put back, and Page Down whose
own frame takes 600ms (past the 400ms a key's window lasts) still scrolls
the page, all of WebKit's animated scroll. Every language,
Chromium and WebKit; the API is faked. `MAGPIE_SLOW_ASSETS` points it at an
older assets folder, where the wheel leaves the page at 0.

```sh
node --test internal/gui/tests/view-slow-frames.test.cjs
```

## Labels keep their glyphs whole

`label-ink.test.cjs` covers CattenLinger's KDE report on X: the words sat
high in their lines, and every one-line label cut short with an ellipsis
lost its top strokes, since `overflow: hidden` clips up and down. Such
labels now clip only at their sides (`--line-clip` in app.css). The test
font, `fixtures/line-mid.otf`, is Noto Sans CJK TC's Latin (SIL OFL 1.1)
with its ascent and descent made equal, which puts the baseline at the
line's middle as on KDE. Every page and Settings tab, both navigation
layouts, at 100% and 110%, every language, Chromium and WebKit: no line of
words loses more than 0.5px of its ink to a box around it
(`ink-clip.cjs`). Boxes cut to N lines with line-clamp are left out
(#9891). Its last test reads every style sheet for a one-line rule
(`text-overflow: ellipsis` or `white-space: nowrap`) with a bare
`overflow: hidden` and no height of its own; `go test ./internal/gui` has
the same check (`TestLabelsClipAtTheirSidesOnly`), which CI runs, as it
doesn't run this file. `LANGS` and `BROWSER` narrow
the run, `MAGPIE_ASSETS` points the style sheet test at older assets, and
`INK_LOG=1` prints every measurement. The API is faked.

```sh
node --test internal/gui/tests/label-ink.test.cjs
```

`control-ink-middle.test.cjs` covers his next words on X, 「有些控件裏仍然
向上偏」: in Copilot's editor and the top navigation, under the same test
font, the capitals of every choice (`.opt`), text button, model chip,
context pick, plan pill and tick sit within 1.2px of their box's middle (a
tick: its checkbox's). The words are trimmed to their capitals and
baseline (`text-box` in app.css), and a box sized by its padding gets the
trimmed part back (`--trim`). So it also checks that no control changes
size: each is as tall as with the trim taken away, in the test font and the
system's, in the editor and on every page `app-pages.cjs` visits. Every
language, the window and a phone's browser, Chromium and WebKit.
`MAGPIE_GUI_ASSETS` (the editor) and `MAGPIE_ASSETS` (the pages) select
older assets to see it fail, and `LANGS` and `BROWSER` narrow the run.

```sh
node --test internal/gui/tests/control-ink-middle.test.cjs
```

## A field typed in stays put

`modal-field-holds.test.cjs` covers CattenLinger's recording on X (KDE,
Wayland): typing a proxy address at the foot of Copilot's editor moved the
fields up by steps with each key. The page here has no scroll anchoring,
as WebKitGTK has none. Typing in the proxy field, a scroll no one asked for
is put back within 1px, and three redraws of the editor leave the field
where it was, focused, with what was typed in it. The reader's wheel still
scrolls the fields and Tab still moves on. Every language, his window's
size (655x771) and a phone's browser, Chromium and WebKit.
`MAGPIE_GUI_ASSETS` selects older assets to see it fail.

```sh
node --test internal/gui/tests/modal-field-holds.test.cjs
```

## Controls laid out whole

`button-text-center.test.cjs` walks Plugins, Library, Usage (its cards
both ways and Requests' speed table by provider), Providers and Settings in
all five languages, Chromium and WebKit, and holds every control's one line
of words within 0.5px of its box's middle, against the same words centred
in a box of that height in the same font (`btn-align.cjs`). Its third test
reads app.css: no rule for a class given beside `text` comes before
`.text`'s own, which would win over it. `control-overlap.test.cjs` walks
the same pages (`app-pages.cjs`) at 1180px and 420px and fails when two
controls a pointer can reach cross, opacity 0 included, or when a control's
middle is under something else (`control-room.cjs`). `MAGPIE_ASSETS`
selects older assets for the failing comparison; `BTN_LOG=1` prints every
measurement. The API is faked.

`panel-balance-user.test.cjs` puts two balances under one provider
(sub2api's accounts WaWa and YunDou, broven/magpie-sub2api#4) and DeepSeek's
in the menu bar panel's Usage tab: each sub2api card names its account under
the provider's logo and name, uncut, by the name the user gave it before the
account itself, as an account's card does; the balance without a user is its
provider's name alone. With Hide accounts on, account names and tooltips
are masked, while the user's own named label keeps its words even when
one is also another account's name. Alias-only cards and cards without
accounts are covered. Every language, Chromium and WebKit.

```sh
node --test internal/gui/tests/panel-balance-user.test.cjs
```

`routing-balances.test.cjs` covers #7466: live Routing accounts and keys
show the already-read API balance beside their success and failure tallies,
match the exact provider and unique key name, and keep zero, stale amounts,
reading times, expired-window warnings and part/read errors visible.
Names containing punctuation are literal, case-distinct names stay distinct,
duplicates never pick an arbitrary card, and a provider's sole unnamed card
can serve its key row. Remote/plan/empty cards are not balances for that row.
Manual refresh reuses the allowance query and historical dates show none of
today's balances. Chromium and WebKit, five languages, plus 420px identity
boundaries, with every API served by the local fixture.

```sh
node --test internal/gui/tests/routing-balances.test.cjs
```

`routing-fwd-client.test.cjs` draws requests an ingress passed on (a
route's `clientFwd`): each client its own Routing node named "client via
proxy", the proxy's word under the pointer, in the request rows, the tray
panel and the Usage page's request, in all five languages at 1100px and
420px on Chromium and WebKit. The APIs are fixtures.

```sh
node --test internal/gui/tests/routing-fwd-client.test.cjs
```

`routing-card-rows.test.cjs` draws chen's routing group on the stage
(Opencode's one account, Command Code's three, WorkBuddy's four on credits,
WorkBuddy AI's four) and checks every member is the same card: its name and
one figure on the first line, the bar, its other windows, and a third line
only on the card the latest request was picked for, which keeps it while
idle and loses it when the next request goes elsewhere. No card says a
window, a figure or a reset twice. All five languages at 1600px and 420px
on Chromium and WebKit; the API is faked, `MAGPIE_ASSETS` selects older
assets to see it fail, and `ARTIFACT_DIR` keeps screenshots.

```sh
node --test internal/gui/tests/routing-card-rows.test.cjs
```

`main-go-keeps.test.cjs` checks that the window, already up, asked for a
page again keeps what is open in it (gpt666666 on X: a custom provider half
filled in while signing in in the browser was gone once the panel brought
the window back). It runs what `openMain` hands the page (`goJS`): the page
shown stays as it is, sheet and typed text too; another page asks first
when typed text or a sign-in under way would go, Cancel keeps it all and
Discard goes there; with nothing typed it goes there at once. All five
languages at 980px and 420px on Chromium and WebKit; `MAGPIE_ASSETS`
selects older assets to see it fail, `BROWSER` and `LANGS` narrow a run.

```sh
node --test internal/gui/tests/main-go-keeps.test.cjs
```

`remote-rows-in-body.test.cjs` opens a Remote magpie's editor from the
Add sheet and a saved one's (LOYSoLuI4PG4WlN on X: "Model names" stood
alone at the far right of a row above the fields, its tick at the far
left) and checks that its Model names row, and the saved one's Update
row, are in the dialog's scrolling body: each label in the label column
and its tick or button where MCP servers' tick is, under that row, and
the dialog nothing but its head, body and bar. In all five languages at
947px and 420px on Chromium and WebKit; `MAGPIE_ASSETS` selects older
assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run, and
`ARTIFACT_DIR` keeps a screenshot of each.

`skill-found-skip.test.cjs` checks leaving an agent out of finding skills
(windy on Discord: Hermes has many skills for itself only). Under Skills'
Advanced, "Look for skills in" reads All agents, then All but the ones left
out; its menu ticks this computer's agents with skills, a twin with its
agent, and posts the ones unticked once it closes, only when changed. One
left out that isn't shown stays left out, and Advanced opens by itself while
one is. Every language at 980px and 420px on Chromium and WebKit, with no
click moving the page; `MAGPIE_ASSETS` selects older assets to see it fail,
`BROWSER` and `LANGS` narrow a run.

`provider-added-flash.test.cjs` checks that adding a provider on the
Providers page reveals the new row and flashes a rounded accent outline
around it once the editor or import dialog closes: a long list scrolls the
new row into view, an already-visible row flashes without scrolling even
when the server assigns another id, a hiding search filter is cleared and a
folded group that collects the new row is unfolded, Import from other apps
flashes every newly imported row, a newly signed-in subscription waits for
its editor to close before flashing, editing an existing provider does not
flash, and system or Settings Reduce motion keeps a static outline with no
animation. In English (1100px) and Chinese (420px) on Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail.

`provider-head-sticky.test.cjs` checks that the Providers list's head (the
search, Select, Hide accounts and + Add provider) stays at the top of the
page as a long list scrolls (chen on Discord): at the top it is in its
place, not frosted, over the first row; scrolled down it is held at the
view's top with `.stuck`, and every tool in it is clear to press; a click
in its search moves nothing; Add provider opens the add sheet from there
and Back to added returns to the same place; the Select bar holds under
the head, its Done clear; back at the top `.stuck` clears. Every language
at 1100px and 420px (the head's two rows) on Chromium and WebKit;
`MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS` and
`WIDTHS` narrow a run.

`held-head-ring.test.cjs` checks that a page's head held at the top while
the page scrolls keeps the whole focus ring of each control in it (the
owner: the Providers search's was cut at its top). Each head is wheeled to
where it is held and every control in it that draws a ring is focused and
measured against the view's edge: the Agents, Settings, groups, Library and
Plugins toolbars with the tabs across the top, and the Providers list's, the
add sheet's, the gallery's and an open masked request's in both layouts. At
1100px and 420px on Chromium and WebKit. `focus-ring-room.test.cjs` reads
every page unscrolled. `MAGPIE_ASSETS` selects older assets to see it fail,
`BROWSER` narrows a run, `RING_SHOTS` is a folder for pictures.

`plugin-check.test.cjs` checks the skill check on the Plugins page (gandli
on X). On Installed, a plugin whose package warns has the check's tag on
its row and the reminder over the list once, a clean one has neither, and
the tag opens the plugin's sheet with the findings. Install of a new
plugin that warns is held: the page opens its sheet with what was found
and says nothing was installed, and Install there sends the warnings seen.
Every language at 520px on Chromium and WebKit; `BROWSER` narrows a run.

`library-plugin-check.test.cjs` checks the skill check on the Library's
Claude Code plugins (gandli on X): the tag on a row that warns and the
reminder once, its dialog's findings, none on a clean one, and the tag
and reminder on Find plugins' picks, in Chromium and WebKit, every
language, 420 wide.

`library-pi-check.test.cjs` checks the plugin check on the Library's Pi
packages tab (gandli on X): the tag beside a package's tags, the reminder
once, the findings opened under its row and closed, none on a clean one,
in Chromium and WebKit, every language, at 380 and 980px.

`library-prompt-check.test.cjs` checks the skill check's text rules on
the Library's subagents and slash commands (gandli on X): the tag on a
row that warns and the reminder once, the findings in its editor, none
in a clean one's, and the tag and reminder on the picks found in a
folder or in the agents, in Chromium and WebKit, every language, 420
wide.

`library-market-check.test.cjs` checks the skill check on the Rules and
Instructions markets (gandli on X): a card's Import whose text warns opens
its sheet with the findings and imports nothing, Import there takes it, a
clean card's sheet has none and its Import goes on as before, in Chromium
and WebKit, every language, 420 wide.

`account-find.test.cjs` checks a subscription with 400 ChatGPT accounts
(zaizai on Discord). Its editor's Accounts box has a search by email or
given name, and a plan menu that is the app's own (no `<select>`) with
each plan's count. Select sits in the same bar. The search narrows the
rows, says when nothing matches, and Escape clears it with the editor
left open. The Resets, Warm up and Proxy lists are folded under their
count, narrowed by the same search, and a click opens them without
moving the editor. Eight accounts get neither the search nor the folds;
nine get the folds only. Runs in every language at 420px, and in English
and Chinese at 1100px too, on Chromium and WebKit; `BROWSER` narrows a run
and `ARTIFACT_DIR` keeps a Chinese screenshot.

`account-proxy-select.test.cjs` gives one proxy to several accounts of a
subscription with 12. Select at the folded proxy lines opens them with a
tick on each, without moving the editor, and one line with Apply for the
ticked. Applied lines keep their tick, an account left unticked keeps its
own, and Select all takes only the accounts the search leaves. Save posts
each account's proxy and never the Select line's, after Done and with the
Select still open. Runs in every language at 420px and in English at
1100px, on Chromium and WebKit.

`seg-track-dark-accent.test.cjs` checks the segmented strips' track with an
accent picked (CNYellowMaster on X: Sessions' agent tabs sat on a pale grey
strip in the dark theme). With teal and the reporter's six agents, it reads
Sessions' agent tabs and the Agents manager's `.am-seg` and `.am-by`, each
background laid over the page: in the dark theme the track is as dark as the
page, in the light one light, and unselected and hovered options read at
4.5:1 on it. At 360px the menu button stands in for the tabs and fits. Runs in
every language, dark and light, on Chromium and WebKit; `BROWSER`, `THEME` and
`LANGS` narrow a run and `ARTIFACT_DIR` keeps screenshots:

```sh
node --test internal/gui/tests/seg-track-dark-accent.test.cjs
```

`routing-groups-first-pin.test.cjs` checks the Routing groups page's pin
for a group pinned on Routing (chen on Discord, B18): a hollow pin in muted gray (`--ctl-fg`, matching Show plans)
right after the group's name, saying whether an account or a provider group
is pinned, and none for a group with nothing pinned or one magpie found. Its
click unpins (`first: ""`) without opening the editor, the foot says "Pinned
route unlocked" for five seconds with an underlined Undo that pins it back,
and the Routing stage's circles follow both ways. The pin is black in the
light theme and light in the dark one over a wallpaper. Runs in English and
Chinese on Chromium and WebKit; `BROWSER` narrows a run and `ARTIFACT_DIR`
keeps screenshots:

```sh
node --test internal/gui/tests/routing-groups-first-pin.test.cjs
```

`gateway-lan-fold.test.cjs` checks the Gateway page's Share on local
network list on a computer with many local network addresses (rgb_cn on X:
25 of them, and the list couldn't be folded). Three are shown, the rest
fold under Show all {n}, which opens them and turns into Show fewer with
the focus kept on it; an internet address is never folded away, and four
local ones are listed whole. Every language, Chromium and WebKit, at 900px
and 420px; `BROWSER`, `LANGS` and `WIDTHS` narrow a run:

```sh
node --test internal/gui/tests/gateway-lan-fold.test.cjs
```

`provider-replay-thinking.test.cjs` checks a provider's Thinking tick under
Advanced (mx_albert on Discord): off by default and posted once ticked; one
saved on opens with Advanced open; left alone, a Save sends none; it shows
only with a Chat address, as the address is typed or its API picked, and a
signed-in account has none. Every language, Chromium and WebKit, at 1100px
and 420px; `BROWSER` narrows a run:

```sh
node --test internal/gui/tests/provider-replay-thinking.test.cjs
```

# A plugin's ban risk before it is added

`teleagent-risk.test.cjs` checks that a plugin whose vendor bans accounts
says so before it is installed (qtwaiter on X: his TeleAgent account was
banned, and nothing had said it could be). Discover's card, the week's
ranks and the plugin's page carry the "Ban risk" mark, with magpie's words
for the two TeleAgent plugins and the package's own for one that declares
a risk; one that declares none has no mark. The Add sheet's tile and the
first sign-in say the same words. Every language, 980 and 420 wide, both
engines; `MAGPIE_ASSETS`, `BROWSER`, `LANGS` and `ARTIFACT_DIR` as above.

# Labels on sessions

`session-labels.test.cjs` checks the labels a user puts on sessions
(cheez_ai on X): put on an opened session or on several selected, from one
menu that finds a label or makes the one typed, in another case no second
one; set once the menu closes; shown on the session's row, found by the
page's search; what the server refuses is said and no chip shows it. Usage ›
Sessions and Usage › Requests ask the server for a picked label alone, the
heatmap too, and a late answer of a label no longer picked isn't drawn. With
no label there is no chip and no filter. Every language, Chromium and
WebKit, 980 and 420 wide; `BROWSER` and `MAGPIE_ASSETS` as above.

`sync-session-titles.test.cjs` checks the tick that shares session titles by
sync (cheez_ai on X): there only with the usage ticked, off unless picked,
with what a title can hold said while it is on, and GitHub's history only for
a GitHub sync. Saved, it is sent with the usage, and as off when the usage is
turned off. Every language, Chromium and WebKit, 980 and 420 wide.
