# GUI app shell

The desktop app has a tray (menu bar) icon whose click drops a compact
panel, and a regular window. Both show one small web UI served from
embedded assets. The page talks to Go over a JSON API on the same handler,
with no binding generator and no bundler. `magpie web` serves the same page
to a browser for a machine with no desktop. Package `internal/gui` hosts all
three.

## Responsibilities and sources of truth

| Part | Responsibility | Source |
| --- | --- | --- |
| Native host | `Run` starts the Wails v3 app: the tray icon, the panel, the main window, single-instance handover, `magpie://` import and plugin links (`magpie://plugin?name=` for an npm package or `github:owner/repo` opens Plugins on the plugin's sheet, `pluginView`; a plugin's detail sheet copies a `https://usemagpie.ai/p/…` share link through `pluginlink.js`, whose landing page in `site/pluginpage.js` opens that `magpie://plugin` link automatically) and open at login. magpie claims `magpie://` only. v0.1.3981 to v0.1.4454 also claimed CC Switch's `ccswitch://` (Info.plist, `HKCU\Software\Classes\ccswitch`, `magpie-ccswitch.desktop`), and a start leaves what they wrote. A `ccswitch://` link that still reaches magpie that way (`magpie ccswitch://…` on Windows and Linux, before anything is read or started; the URL event on the Mac) is opened with CC Switch when it is installed, and the claim goes back to it: Launch Services registers magpie's bundle again from its Info.plist (`lsregister -f`), the per-user handler that runs this magpie is pointed at CC Switch's exe as its MSI writes it, and the desktop default that is `magpie-ccswitch.desktop` goes to CC Switch's entry, with magpie's entry removed while it runs this magpie or a gone one. With no CC Switch the link and the claim are left as they are (`ccswitchlink.ErrNotInstalled`; [`ccswitchlink`](../../internal/ccswitchlink/link.go)). `host` implements `Windows` for the API: show and hide, open URLs and folders, copy to the clipboard, fit and tint the panel, and set the text size. A copy on Linux sets PRIMARY before CLIPBOARD, since GTK 3 serves CLIPBOARD empty when PRIMARY is set after it on a compositor with no primary selection (KDE Plasma with middle-click paste off, #1881); on Wayland the copy is read back through the compositor, and one that doesn't read back whole answers `/api/copy` with 501, so the page tries its clipboard API, then the copy command, then says the copy failed with the text to copy by hand (`copy-fallback.test.cjs`). On Windows, Wails reads the screens again on each display change (`WM_DISPLAYCHANGE`, and `WM_SETTINGCHANGE` for the work area) through `w32.GetAllScreens`, which makes a new Win32 callback each time; Go never frees one and throws past about 2000, killing the app and its gateway after hours of display changes (1111_13879 on Discord). `screensWndProc`, the app's `WndProcInterceptor`, takes those messages on Wails' main-thread window first and reads the screens with one callback made once (`allScreens`), then hands them to `Screen.LayoutScreens` as Wails would; see `TestScreensReadFarPastTheCallbackLimit`, `TestDisplayChangesAreReadOnWailsWindowOnly` (Windows) and `TestWailsScreensAreReadOnTheMainThreadWindow`, which fails when a Wails upgrade changes what that relies on. Wails fits a maximised frameless window (the main window) to the work area in that copy, in its `WM_NCCALCSIZE`, and a copy read while the taskbar wasn't back on its monitor (two monitors after the display was off) is as tall as the monitor, so the page ran under the taskbar (chenxiang on Discord, lightweight mode remaking the window). `freshWorkArea`, which `appWndProc` asks first, holds the work area Windows gives now for the monitor of a maximised window's new rect (`MonitorFromRect`, `GetMonitorInfo`) against Wails' copy (`keptWorkArea`) and reads the screens again when they differ; `placeAt` reads them again before the main window is placed (`screensNow`, a no-op elsewhere); see `TestMaximisedWindowIsNotFittedToAStaleWorkArea` (Windows). On Windows `appWndProc` also installs a thread-local `WH_CBT` hook (`hookNoActivate`, `noActivateCBT` in `noactivate_windows.go`) on Wails' main thread to turn down `HCBT_ACTIVATE` for hidden windows and windows shown quietly (`showQuietly`, `showMinimised`), and unhooks it (`unhookNoActivate`) when the main-thread window is destroyed or the app shuts down so `ExitProcess`'s FLS cleanup (`msctf!CicFlsCallback`) cannot call back into Go while `runtime.exit` holds `runtime.finlock` (#6705, `TestUnhookNoActivatePreventsExitDeadlock`). On Windows battery power or Energy Saver (`proc.PowerNow` via `GetSystemPowerStatus`), while none of magpie's visible unminimised windows is in the foreground (`windowInForeground` across `WM_POWERBROADCAST`, `WM_ACTIVATEAPP`, `WM_ACTIVATE`, `WM_SHOWWINDOW` and `WM_SIZE` in `appWndProc`), `startEfficiencyMode` puts `magpie` and running `magpie-bun` plugin hosts in Windows Efficiency Mode (`SetProcessInformation` with `ProcessPowerThrottling` / `PROCESS_POWER_THROTTLING_EXECUTION_SPEED`, leaving process priority unchanged and child processes unthrottled) and lifts it on AC or when a GUI window comes to the front (`TestEfficiencyActivePolicy`, `TestSetEfficiencyModeMarksEcoQoSWithoutChangingPriority`, `TestChildrenStartedInEfficiencyModeRunNormally`, `TestPluginHostEfficiencyModeFollowsLiveAndRestartedHosts`, `TestEfficiencyCoordinatorAppliesTransitionsOnce`, `TestWindowInForeground`). The tray menu's words change with the language, an update and a pause (`relabel` in `app.go`) through each item's own `SetLabel` (`labelTray`), never with `Menu.Update` after it: on Windows and Linux that builds a menu of its own for the items and points them at it, while the tray keeps showing the Win32 popup or dbusmenu it built at `SetMenu`, so after one pause and resume the menu said Resume Gateway for good (ZacLille on X; `TestTrayMenuFollowsPauseAndResume` reads the popup's HMENU on Windows and the dbusmenu's layout on Linux). The menu's Lightweight mode (LockUrLep on X) is a ticked line under Open magpie, not beside Pause Gateway, so a click one line off opens the window and doesn't stop the gateway. A click saves that setting alone (`setLightweight`); `onLight` turns the tick when the setting changes anywhere else, and back when it couldn't be saved. | [`app.go`](../../internal/gui/app.go), [`screens_windows.go`](../../internal/gui/screens_windows.go), [`noactivate_windows.go`](../../internal/gui/noactivate_windows.go), [`efficiency_windows.go`](../../internal/gui/efficiency_windows.go), [`clipboard_gtk3.go`](../../internal/gui/clipboard_gtk3.go), [`clipboard_gtk3.h`](../../internal/gui/clipboard_gtk3.h), [`mainwindow.go`](../../internal/gui/mainwindow.go), [`traymenu.go`](../../internal/gui/traymenu.go) |
| Backend | `startBackend` starts the gateway this process serves, unless another magpie already serves it. In that case this process only shows the other one's status (`gw` is nil), and `watchGateway` looks at it again every 15 s (`gatewayWatch`). A magpie of another version there (`otherServes` in `gateway_older.go`) is told the page as `gatewayOther` in `/api/state` and said over the Agents list (`gatewaySkewLine` in `plugins/gateway/client.js`), in the panel and the window: pi got 404 for a model the newer app had written it while an older copy of the app kept the gateway, and only the Gateway page said so (matrix0487 on Discord). An older released copy of the app (`serves` app or tray, with a pid) is this app's own predecessor: once its `/v1/magpie/concurrency` says nothing is in flight (`gateway.ServedBusy`; unknown is never idle) the app quits it as the Gateway page's button does (`quitMagpieOnPort`, a magpie only) and serves the gateway, so no stream is cut; at most three times a run (`replaceMost`), and a quit that fails is left to the button. Any other (magpie serve or the service, `magpie web`, a TUI, a newer magpie, a build of its own) is left running, with what to do; a dev build of this magpie says nothing. A request that starts between the idle read and the quit gets the older app's short drain. See `TestAppReplacesItsOlderGatewayOnceIdle`, `TestGatewaySkewOfAnotherIsSaidNotQuit` and `gateway-skew.test.cjs`. `magpie serve` (the service's, launchd's `com.yetone.magpie.serve` or systemd's) does the same beside a magpie serving or another program holding the port: before it moves or starts anything (`startUp`), it waits, looking every 15 s, and serves once the port is free (`awaitGatewayFree` in [`serve_wait.go`](../../internal/cli/serve_wait.go); `--web` excepted, which shows the other one). Before, it ran the start-up moves, the plugin host and every account's model fetch, failed to bind, exited 1 and was started again by the service, 6,035 times in two days with a 279MB serve.log and requests 504 behind it (#4938, `TestServeWaitsForTheGatewayBeforeStartingUp`). `stopServing` drains requests in flight. A restart to update can hand the listening socket to the new version instead (see [A restart to update hands the gateway over](#a-restart-to-update-hands-the-gateway-over)). | [`backend.go`](../../internal/gui/backend.go), [`gateway_older.go`](../../internal/gui/gateway_older.go) |
| API and assets | `Handler` serves `assets/` (embedded with `//go:embed assets`) and the `/api/*` routes, such as `/api/state`, `/api/set`, `/api/agents/{action}/{id}` and `/api/agents/restart/{id}` (a desktop app's Restart, after the row's confirm). `held` lets one API request's reads share one catalog build (`provider.Hold`), and drops it after any write. `revalidated` and `versionedPage` name each script by its content hash, so a cache never serves an old `app.js` under a new page; a file asked for under its current hash (`?v=`) is cached for good (`immutable`), anything else is revalidated by its ETag. The page is written for the language it will read in (`readsIn` in `onelang.go`): `spokenPage` adds that language to each words file's address (`i18n.js?v=…&l=zh`), and `serveWords` answers it with that language's block alone, since WebKit keeps a script's source for as long as the window is open and all five were ~30 MB of it. `words.js?l=ja` is one language's words from every file, for a page that changes to it. `servedPage` adds an import map (`moduleMap`) that names every other script by its hash too, so a reload has a module imported later (Settings' controls, a page's own module) at hand without a round trip each; a browser without import maps asks for the bare names (chen on Discord). Settings' modules are asked for beside the settings read (`setPreload` in app.js), and its pages stay hidden in the layout (`set-wait`) until their first draw's modules and the open tab's reads (`setHold`) are in, 1.5s at most (`setShow`), so a tab shows its rows with their controls (settings-draw-once.test.cjs). | [`api.go`](../../internal/gui/api.go) |
| Settings from the terminal | `POST /api/settings` saves through `settingsapi.Apply` (`internal/settingsapi`, outside the GUI so the `nogui` build has it): the carry of keys a page leaves out (`Merge`), the vision, image and searcher checks, `settings.Save`'s own checks, and `catalog.Touched`. `magpie settings list\|get\|set\|reset` (#4745) builds the same body with `settingsapi.Body` (the whole file with one key changed, so a key the save keeps when it isn't sent is set even to off) and calls the same `Apply`; a refused value writes nothing. A save writes what its caller changed since its `settings.Load`, onto what settings.json holds at that moment (`internal/settings/over.go`), so another save, a sync or the user's editor in between keeps its own change; settings built anew from loaded ones, as a page's body is, are saved by `settings.SaveOver(was, s)`. `settingsapi.Keys` names what the save writes; `TestKeysAreWhatTheSaveWrites` fails when a field of `settings.Settings` is saved without it, `TestSettingsCLISetsWhatTheWindowSaves` when a key the page's `savePrefs` sends isn't one, and `TestEveryRouteHasACommandOrIsNamed` when an `/api` route has neither a command nor a reason in `notYet` (`internal/cli/settings_parity_test.go`). What the running app is told of a changed setting (fonts, Dock, the bird, the menu bar's allowances, tray menu language, alerts, Skydive's look, the quick panel's shortcut, the background read of allowances, the update check: `settingsChanged`) follows settings.json whoever saved it: the page's saves have it followed before they answer (`settingsFollowed.saved`), and the app and `magpie web` look at the file every two seconds (`keepSettingsFollowed`), so a change from the terminal, an agent's MCP call, sync or an editor needs no restart (huipeng on Discord). One change is told once, a file that can't be read changes nothing, and the look stops as a handover begins (`keepReaching`). A new hook that follows a setting goes into `settingsChanged`, not into a route. | [`internal/settingsapi/settingsapi.go`](../../internal/settingsapi/settingsapi.go), [`settings_cli.go`](../../internal/cli/settings_cli.go), [`settings_follow.go`](../../internal/gui/settings_follow.go) |
| Browser mode | `StartWeb` serves the page and the gateway for `magpie web`. The browser signs in with a run key in a link. A short `MAGPIE_WEB_KEY` (under 32 characters) can't be guessed at speed: past 20 different wrong keys from an address, no key is read from it but a signed-in browser's (`webKeyTaken`, `gateway.PageKeyHeld`, `TestWebKeyGuessesAreHeld`; gateway-routing.md, Guessing a gateway key). With `MAGPIE_WEB_KEY` set, what `printWeb` prints leaves the key out when stdout isn't a terminal or magpie runs in a container (`keyLeftOut`: a log is kept and pasted into reports; sppp on Discord), and `magpie web link` (`webLinkCmd`) prints the link with it; a key made for one run is nowhere else, so it stays in. `cli.Main` takes the key out of magpie's environment as it starts, with the update hook and telemetry's headers (`internal/ownenv`), so no agent, tool or plugin magpie runs is handed it (`TestMainTakesItsOwnEnvironment`, #12057); only a magpie this one starts in its own place gets it back (`ownenv.With`, `TestTheNextMagpieGetsItsOwnEnvironment`). Each of them but a run's own key can stand in a file that the variable with `_FILE` at its end names, as Docker's secrets are given (`ownenv/file.go`, `TestValueFromAFile`, #12249): read once, as the variables are, and a file that can't be read, an empty one or the two both set stops the start (`TestFileThatCannotBeRead`), since a page going on without its key would make up another. The user's other programs can still read what the process was started with (`/proc/<pid>/environ`). On a LazyCat box `MAGPIE_WEB_SIGN_IN=lazycat` lets the box's administrators in without it, signed in to the box (`webBoxSignIn`, `lazyCatSignIn`): the box's ingress names the account, its role and what sent the request (`X-HC-User-ID`, `X-HC-User-Role`, `X-HC-Source`) in place of the caller's own, and an `ADMIN` from a browser (`client`), each named once, gets in with no cookie of the page's own, asked for each request. The box's sign-in is the box's cookie, which a browser may send with another app's page's requests (the box's apps are one site), so it takes only what the page or a browser opening it asked for (`boxFetched`: Sec-Fetch-Site same-origin or none, or a GET or HEAD navigation to a document from another page); any other request, and one from a browser without Fetch Metadata, is turned away with the reason. `StartWeb` refuses another value, and lazycat without `LAZYCAT_APP_DOMAIN`, where no box's ingress sets those headers; that is all it can check: the setting is the package's word that the ingress is the only way to the page's port. The app's Browser access page takes its key alone (`apppage.go`), and the client routes on the page's port never take the box's sign-in. See `TestLazyCatSignInOpensThePage`, `TestLazyCatSignInTurnsAway`, `TestLazyCatSignInAsksWhereFrom`, `TestLazyCatSignInIsAskedEachTime`, `TestLazyCatSignInIsNoGatewayKey` and `TestWebBoxSignInChecksItsValue`. Added to a phone's home screen the page opens as an app of its own, with no browser bars (ninja_s6114 on Discord): `index.html` names `manifest.json` (display standalone), an apple-touch-icon and the iOS meta tags, the status bar keeps its own ground (`default`), and its theme colours match only `(display-mode: standalone)`, so a browser's tab and the app's windows take none. `webGuard` serves those three files (`webAppFiles`: the manifest, `icons/apple-touch-icon.png`, `icons/icon-512.png`) without the key, to GET and HEAD at those exact paths alone, as a home screen may ask without the cookie; see `TestWebAppAddsToHomeScreen` and `web-app-standalone.test.cjs`. With an accent of the user's own, the favicon, those icons and the manifest are drawn in it (`webappmark.go`, eachg0 on X: several magpies in the Dock, each with the one black bird): `markRoutes` serves the bird in the accent darkened until it reads on the light ground (`markInk`, the light theme's ink; the svg's dark-scheme fill is the dark theme's), its belly left white, and the manifest's icons and theme colours are the window's ground as the accent tints it. The icons' addresses carry `?accent=`, so a browser holding the old picture asks again, but the file is drawn in the saved accent whatever the address says; they are `no-cache` with an ETag of the colour and the version. With no accent, or under Omarchy, each is the build's own file. `boot.js` points the page's icon links and theme colours at them before the first paint (`markBoot`), and `/api/appearance/css` hands them to a page whose accent changed (`mark`, `markApp` in `appearance.js`), so the tab's favicon changes at once. An installed web app takes the new icon when its browser reads the manifest again: Chrome checks it on its own, Safari's Add to Dock and the iOS home screen keep the icon they were added with until added again. See `TestWebAppIconsTakeTheAccent`, `TestDefaultMarkIsIndexHTML` and `web-app-accent-icon.test.cjs`. The cookie is SameSite=Lax, which a browser sends with any request from the same site, other ports and sibling subdomains included, so `webOwnPage` answers `/api` for the page's own origin only: a write goes through net/http's `CrossOriginProtection` (Sec-Fetch-Site same-origin or none; from a browser without it, an Origin that is absent or names the Host or `MAGPIE_PUBLIC_URL`), and any request whose Sec-Fetch-Site says another origin sent it is refused, a GET too; see `TestWebAPIAnswersItsOwnPageOnly`. Nor may another origin show the page in a frame, which the cookie would sign in on the same site: a click led to it there is the page's own (`notFramed`: `frame-ancestors 'self'` and X-Frame-Options, the sign-in form too; `TestWebPageInNobodysFrame`). The desktop window's `/api` is in-process with no cookie and isn't held to it. Gateway mode shows every page but Agents on a machine that is only a gateway (`GATEWAY_HIDES`, through `gatewayHides`). On by itself for no agent found here (boot.js's and `/api/state`'s `gatewayWhy` `no-agents`), it keeps Agents, which says none is found and lists the install commands, and the page still opens on Providers: a server whose agents are yet to be installed is where magpie takes them over (WaiooT on X, `gateway-mode-no-agents.test.cjs`); `--gateway`, a container that runs magpie as its app and On leave it out. A container is that when PID 1 is magpie or starts it (tini, docker-init, a shell's -c), as the image and a LazyCat app do (`gatewaymode.ContainerApp`, meili145 on X); one that is a machine someone logs into (an LXC VPS, a cloud server or GPU box that is a Docker container, PID 1 an init system, sshd or a shell) is decided by the agents found there, as any server is, and an unreadable PID 1 counts as magpie's (WaiooT on X, eight agents installed by their scripts and no Agents page; `TestMachineContainerKeepsItsAgents`); the Library has its MCP servers and the MCP router, for other computers' apps to reach with a gateway key (treeman_26897 on Discord, `gateway-mode.test.cjs`, `library-mcp-agentless.test.cjs`), and its Skills and Instructions with nothing of agents, for a Remote magpie's clients to take (fenglian980510 on X, `library-agentless-skills.test.cjs`), and Memory, for the owner to read and tidy what other computers' agents saved through Magpie Memory (ZeroRay_1995 on X, `library-memory-agentless.test.cjs`). `webHandler` gzips the page's text files and the API's JSON for a browser that takes gzip (`webCompressed`, with a `-gzip` ETag that still answers 304; never an event stream, which gzip would hold back until its buffer fills); the app's own windows read the page in-process and get it uncompressed. The page's port answers the gateway's client routes too (`onePort`, `gateway.ClientPath`: `/v1/…`, `/v1beta/…`, `/mcp/…`, the Codex backend path and the routes without `/v1`; never `/api/*` or `/_magpie/*`, never a path that isn't clean), so one reverse-proxy location serves the page and the agents (zgcwkj on Discord). They skip the page's key and gzip and go to the gateway's own guards, always as a request from another machine (`gateway.FromPagePort`, the `X-Magpie-Page-Port` mark: `local` is false for it, from loopback too and under `MAGPIE_TRUST_PROXY`, so magpie must be shared and the request carry an enabled gateway key), since a raw TCP forward or a proxy that adds no forwarding header reaches this port from loopback looking like an agent here (reported privately by Coffemon); agents here use the gateway's own port. `Server.Front` (lanGuard over Handler) serves them in process when this process serves the gateway, or `toGateway`, a reverse proxy to `gateway.URL()`, when another magpie does; it keeps the Host, the forwarding headers and the mark, adds X-Forwarded-For for a peer that isn't loopback, and the peer's loopback address as X-Forwarded-For when none came, so a gateway of an older magpie that doesn't know the mark still asks for a key. `lanGuard` moves the mark into the request's context and takes the header off, so it never goes upstream. The page itself calls no client route. See `TestWebOnePortServedHere`, `TestWebOnePortServedElsewhere`, `TestWebOnePortAgentsHereUseTheGatewayPort`, `TestPagePortMarkIsNeverLocal` and `TestClientPathCoversHandler`. | [`web.go`](../../internal/gui/web.go), [`web_lazycat.go`](../../internal/gui/web_lazycat.go), [`gatewaymode.go`](../../internal/gui/gatewaymode.go), [`oneport.go`](../../internal/gateway/oneport.go) |
| Headless daemons' memory | `magpie serve` and `magpie web` (so `magpie daemon`'s service and the Docker image) start with a soft Go memory limit, `softMemoryLimit`: a quarter of the memory the process may use, 256 MiB at least. That memory is the least of MemTotal and the cgroup's `memory.max`, `memory.high` or v1 `memory.limit_in_bytes` on Linux (`proc.MemLimit`, so a container's or a systemd unit's limit), and the computer's memory elsewhere (`proc.MemTotal`). It is `debug.SetMemoryLimit` only: Go collects sooner as the heap nears it, and nothing is refused or stopped. A `GOMEMLIMIT` in the environment is the user's and is left as it is, and memory not known sets none; one log line says which. A 2 GiB server's `magpie serve` was killed by the kernel beside its Codex CLIs (KoiLx0 on X). Ten Codex turns of 8 MB histories at once, three times over HTTP and the WebSocket, peaked at 693 to 767 MiB without a limit and 530 to 557 MiB under 2 GiB's 512 MiB, at the same CPU time; `magpie web`'s peak (343 to 520 MiB) stayed near the limit either way. The app sets none: its session reads tune GOGC instead (`tightenGC`, `steadyGCStart`), since a limit near a cold start's live heap had it collecting all the time (#2278). See `TestDaemonsSetASoftLimit`, `TestUsableMemoryEachOS` and `TestSoftLimitKeepsTheUsersGOMEMLIMIT`. | [`softlimit.go`](../../internal/cli/softlimit.go), [`memlimit.go`](../../internal/proc/memlimit.go) |
| Config on a network filesystem | On Linux, `netfs.Magpie` asks `statfs(2)` once a run what `appdir.Config()` and `appdir.Cache()` are on, the folders with magpie's own SQLite files (Artifacts' `data.db`, the Sessions search index `said-v4.db`). NFS (0x6969), SMB (CIFS 0xFF534D42, SMB2 0xFE534D42, smbfs), CephFS, AFS, Lustre, Coda and NCP are network filesystems; FUSE (0x65735546) is one only for a mountinfo subtype in `networkFUSE` (sshfs, s3fs, rclone, juicefs…), so Docker Desktop's grpcfuse, OrbStack's virtiofs bind mounts and mergerfs aren't. 9p, virtiofs, GFS2 and OCFS2 aren't warned about. A folder not made yet is judged by the nearest one above it; any other failed statfs, or an unread mountinfo, is unknown and says nothing. On one, `magpie serve` (`printServe`) and `magpie web` (`printWeb`) print `netfs.Warning` once as they start, and `/api/state`'s `netfs` has the page tell it once (`netfsOnce`, a warn toast, as `recoveredOnce` does). magpie still starts. kitemoon_X on X ran the image in Kubernetes with `/config` on an NFS-backed volume and its SQLite files were corrupted; the Docker page says to keep `/config` on block storage (`#block-storage`). Other systems read nothing (`statfs` is nil off Linux). See `TestNetworkFilesystemsAreNamed`, `TestFUSEByItsSubtype`, `TestUnreadableFilesystemIsNoWarning`, `TestWebStartSaysTheFolderIsOnNFS`, `TestServeStartSaysTheFolderIsOnNFS`, `TestStateNamesFoldersOnNetworkFilesystems` and `netfs-warning.test.cjs`. | [`netfs.go`](../../internal/netfs/netfs.go), [`netfs_linux.go`](../../internal/netfs/netfs_linux.go), [`netfs_cli.go`](../../internal/cli/netfs_cli.go) |
| The app's page in a browser | Settings › Network and sharing › Browser access (`renderWebPage` in `plugins/gateway/settings.js`, drawn with the Web pages rows) has the app serve its own page to a browser while it runs, so a tunnel (Cloudflare Tunnel, SSH) or a computer on the network can reach it without `magpie web` kept running in a terminal (jiakun_zhao on X). Off, This computer (`127.0.0.1`, which a tunnel's service points at) or Local network (every address; a "Not encrypted" row without `--tls-cert`). It is `magpie web`'s page and guard, not a second kind: `startAppPage` (from `Run`, after `startBackend`) serves `webServed` over a `Handler` of its own, whose `Windows` is `appWebHost` (a browser tab for `isWeb`, but not `ownWeb`, so the app's windows aren't taken for `magpie web`'s: `webPage` and gateway mode stay the app's; quitting quits the app, and a restart to update from it brings back the windows the app has up, `restartFrom`). The key is always asked for: no mode serves without it. It lives with the mode and port in `web-page.json` beside settings.json (0600, never in settings.json, so sync and backup don't carry it), is made the first time the page is turned on, kept across restarts (a browser's cookie stays good), and replaced by New key, which turns away every browser signed in with the old one (the guard is swapped atomically, `appPage.cur`). A file that can't be read, or names no known mode, is off and says why; Settings rewrites it only given a whole choice. A port another program holds (`magpie web`; the magpie before a restart to update) is said and tried again every 4 s (`appPageRetry`); the port must be 1024 up and not the gateway's. `GET/POST /api/web-page` are on the app's own windows' API only, never a browser's, so a browser on the page can neither read the key it came in without nor turn the page off under itself. `magpie web` on the port the app serves prints the app's link and opens it rather than starting a second (`gui.AppPage`, `samePort`). Sessions are warmed once a process however many `Handler`s there are (`warmOnce`). See `TestAppPageServesOnlyWithItsKey`, `TestAppPageWaitsForABusyPort`, `TestAppPageUnreadFileServesNothing`, `TestAppPageTurnsDownBadChoices`, `TestAppPageBrowserIsATab` and `browser-access.test.cjs`. | [`apppage.go`](../../internal/gui/apppage.go), [`web_cli.go`](../../internal/cli/web_cli.go) |
| Passkeys | A browser signed in to the page with its key (`magpie web` or the app's Browser access) can add a passkey, so another browser or computer signs in without the key pasted (weixiongbirnary on X). Settings › Network and sharing › Passkeys (`passkeys.js`, imported by `renderWebPage` in a browser only; the app's windows have no such section and never ask) adds one under a name (the browser and system by default), lists them with when each was added and last used, and removes one (and tells the browser's password manager, `signalUnknownCredential`, where it can). `webGuard` serves `GET /api/passkeys` and `POST /api/passkeys/{options,add,remove}` to a browser signed in with the key alone (never the LazyCat box's sign-in) and its own page alone (`ownPageCheck`, a GET too), and `POST /_magpie/passkey/options` and `/_magpie/passkey/sign-in` before sign-in, from the page's own origin alone; the 401 page (`webTurnedAwayAt`) shows Sign in with passkey when the key has one, and on success sets the same cookie the key does and goes back where the browser was going. The check is magpie's own, the standard library and no WebAuthn package (`passkey_verify.go`): the challenge (32 random bytes, once, 5 minutes, for the one purpose and key it was made for, at most 128 waiting), the client data's type, its origin (exactly the request's Origin, never in another site's frame), the rpId's hash (the page's host name), user presence and user verification (a PIN, fingerprint or face: the options ask `userVerification: required`, and an answer without the UV flag is turned away, so a security key touched by whoever holds it signs no one in), the signature over ES256, EdDSA or RS256 (2048 bits up), and a count that only goes up. `attestation: "none"`; the passkey is discoverable (`residentKey: required`), so the sign-in names none. A passkey needs a secure context at a name: an IP address is never an rpId and plain http is secure on localhost alone, so an IP or plain http on a network address makes none (the server refuses, and Settings and the 401 page say in a line to open the page through `tailscale serve`, a proxy with TLS, or `MAGPIE_TLS_CERT`, judged in the browser, as behind a proxy that ends TLS the server sees plain http). `passkeys.json` beside settings.json (0600, through temp-and-rename, never in sync or backup) keeps each passkey's id, name, origin, public key (PKIX), algorithm, count and dates, and which key it was made under as a salted scrypt hash, never the key: a passkey signs in as exactly that key, and no longer once the key is gone (`magpie web` with another `MAGPIE_WEB_KEY`, or the app's New key, which also deletes them, `dropPasskeysUnder`). A run's own key (no `MAGPIE_WEB_KEY`) is new each start, so Settings says passkeys last until then. A file that can't be read signs no one in. At most 50 a key. See `TestPasskeySignsInAsItsKey`, `TestPasskeySignInChecksEachPart`, `TestPasskeyRegistrationChecksEachPart`, `TestPasskeyGoesWithItsKey`, `TestAppPageNewKeyDropsItsPasskeys`, `TestPasskeyNeedsHTTPSAtAName`, `TestPasskeyUnreadFileSignsNoOneIn`, `TestTurnedAwayOffersAPasskey` and `passkeys.test.cjs`. | [`passkey.go`](../../internal/gui/passkey.go), [`passkey_verify.go`](../../internal/gui/passkey_verify.go), [`passkeys.js`](../../internal/gui/assets/passkeys.js) |
| Password managers | Chrome fills and saves an `autocomplete="off"` password field as a sign-in, its user name in the text box before it (#2844). `noFill()` in `app.js`, called by `input()`, makes a key's field `one-time-code` and gives every field the ignore marks of 1Password, Bitwarden and LastPass; the search boxes in `index.html` have them too. A field made a password by hand calls it (`key-autofill.test.cjs` reads the page scripts for one that doesn't), and nothing sets `autocomplete` on an `input()` password afterwards. The gateway's join password is `new-password`. The pages magpie is signed in to with its key (`web.go`, the gateway's `keypage.html`) stay fillable. |
| Another magpie in a window | Settings › Network and sharing › Another magpie (`renderRemote` in `plugins/gateway/settings.js`) opens a magpie elsewhere, a server's (`magpie daemon install --web`, `magpie web`, another app's Browser access), in a window of the app's own, so its routing and usage are read from the desktop (xuanwo on X). The window (`OpenRemote`, `remote_app.go`) loads that magpie's own web page with `?k=` and signs in through its `webGuard` as a browser does: nothing is served here, and the page in it reaches that magpie alone (a remote page gets no bound calls). The address is the link that magpie printed (its `k=` taken out as the key) or a bare address, https:// when no scheme is typed; plain http only where the key stays off the internet or Tailscale's WireGuard carries it (`plainHTTP`): localhost, a `.local` or one-word name, a private, loopback or link-local address, a Tailscale address (100.64/10, fd7a:115c:a1e0::/48), or a `.ts.net` name that resolves to Tailscale addresses alone (MagicDNS; one that resolves to Funnel's public relays, or not at all, is refused); a public address is refused on every system (#7488). An address reached over Tailscale this way is said in one line once the window opens (`tailnet` in the reply, @baysonfox on X). A Mac's webview applies App Transport Security: it loads http from private and link-local addresses and local names, from `ts.net` through the exception in `build/darwin/Info.plist`, and refuses a 100.64/10 or public address (-1022, tried on macOS 27), so on the Mac `plainHTTP` refuses a 100.64/10 address too and names the `.ts.net` name instead. Before the window opens, `remoteProbe` asks for the link without following it: only a 303 setting a `magpie_web_*` cookie is that magpie taking the key; a 401, a 403 (allowed addresses), an untrusted certificate, no answer or anything else is said in Settings. Address and key live in `remote-magpie.json` beside settings.json (0600, never in settings.json); `GET /api/remote` says the address and whether a key is kept, never the key, and `POST /api/remote` with no key uses the one kept for the same address. The routes are on the app's own windows' API only (`!isWeb`), and a host that can't open windows refuses. See `TestRemoteAddr`, `TestRemoteTailscale`, `TestInfoPlistExceptsTailnetNames`, `TestRemoteOpensTheOtherMagpie`, `TestRemoteNotMagpie`, `TestRemoteNotOnBrowserPages` and `another-magpie.test.cjs`. | [`remote.go`](../../internal/gui/remote.go), [`remote_app.go`](../../internal/gui/remote_app.go) |
| The page | `app.js` keeps one state object per view and renders it into a list, with no framework. The views have their own files: `plugins.js` and `context.js`, and those a plugin adds under `assets/plugins/<id>/` (the Gateway, Sessions, Library, Routing and Usage pages, see [plugin runtime](plugin-runtime.md)) (Usage's Context tab, and the context window card the Routing page draws under a request's story, fed by `/api/context` in `context.go`, which scores and tags each agent; a client whose User-Agent names only an HTTP library, a runtime or an API SDK (`usage.IsLibrary`: curl, Bun, python-httpx, Go-http-client, OpenAI/Python), or a browser without a named agent (`other`, `Mozilla` in older history), or nothing (`other`), goes on one card, `scripts`, named Scripts with its libraries listed, read from each route's kept agent so older history folds too, while the Usage page's Agents list keeps each by its own name (theforeveriris on X, `context_scripts_test.go`, `context-scripts.test.cjs`); clicking a part, a cell or an item opens its text from `/api/context/text`, the last 10 requests' masked bodies in memory, else the request archive's copy masked the same way, with a 404 saying why there is none (`archive`: off, missing, cut, unread; `context_archive.go`), and its Reply the reply from `/api/context/reply` (`openCtxText`, in `ctxtext.js`, `context-text.test.cjs`), rendered 100 items and 20000 characters at a time; a session's details on the Sessions page and Usage's Sessions list draw a Context line of its requests from `/api/context/session`, which reads only the days from its first to its last (30 at most) and keeps that one session, so the tab's 80-session cap never leaves it out (`sessCtxLine` in `plugins/usage/page.js`, liang_yongxiang on Discord, `context_session_test.go`, `sessions-context-line.test.cjs`); its "Tuned for you" cards are fed by `/api/tune` in `tune.go`, see [agent wiring](agent-wiring.md)). Strings go through `t()` with translations in `i18n.js`, and a plugin's own in its `i18n.js` (zh, zh-TW, ja, de and ko; the English text is the key and the fallback). The page holds only its own language's words: `setLocale` to another keeps the old one until `wordsFor` has read `words.js`, then draws again (`one-language.test.cjs`). Code that must know a word in a language the page isn't in names it itself, as `NOTE_AREAS_ZH` does. zh-TW is Traditional Chinese with Taiwan's words; a system language of zh-TW, zh-HK, zh-MO or any zh-Hant picks it, and the tray menu and notifications follow (`trayLang`). Dropdowns use `openProtoMenu`. Every app menu (`openProtoMenu`, `openRowMenu`, `openSessCombo`) is placed by `placeMenu`: under its anchor, or over it when the window runs out below; one that fits neither way takes the larger room, its height held to it, and scrolls inside itself, and a scroll inside a menu doesn't close it (#1437, `removed-groups-menu-scroll.test.cjs`). In a browser on a touch screen (`typeFirst` in app.js) a menu's search doesn't take the focus as the menu opens, as the agent picker's filter doesn't: the focus brought the phone's keyboard up, and the keyboard's resize and the window's scroll to show the field closed the menu and the keyboard with it before anything could be picked (yanghonghang on X). On a touch screen a resize or the window's own scroll (`keyboardMoved`; the page scrolls in its `.view`s) places the menu again (`box.placed`, kept by `placeMenu`) instead of closing it, in `holdMenu` (which the day range's menu now uses too) and in an agent's model list (`menu-touch-keyboard.test.cjs`). An open menu or popover (the app menu, the model picker `#pop`, an agent's menu and its model list) takes the first Escape wherever it was pressed, its button focused again, and the next goes to what is under it, a dialog's own Escape (the Library's, a confirmation's) included, as on the Mac: one listener on the window in capture (`menuEscape` in [`app.js`](../../internal/gui/assets/app.js)), so it comes before every listener on the document whichever was added first. `closeModal` closes them all (`closeMenus`), so a dialog put away by its Cancel, a save, or leaving the page never leaves one on the screen (zhangwj9991 on X: the Library's New subagent dialog closed on Escape and left its Model, Effort or a hook's When it runs menu behind; `library-menu-escape.test.cjs`). The highest any popover goes is `popTop`: 8px under `header.top` on a Mac window, where the traffic lights are drawn over the page, and 8px from the top elsewhere; `placeMenu`, the field picker's `placePop` (which also holds `#pop`'s height to that room) and an agent's model list (`openAgentModels`) all use it (#1573, `popover-mac-chrome.test.cjs`). Scrolling is done only by `scrollOnPurpose(e)` with the reader's event. | [`assets/app.js`](../../internal/gui/assets/app.js), [`assets/i18n.js`](../../internal/gui/assets/i18n.js) |
| Window navigation | In the window from 1024 points wide (`SIDE_AT`, the same width as app.css's `side-nav` rules), `layoutNav` moves the brand, the pages (`#nav`) and Settings into the sidebar (`#side`): Agents first, under no heading and never folded, then the pages in four groups (My data, My models, Insights, Extend; `data-gl="work"` and `data-gl="models"` stay, so folds kept under those keys stay; a group none of whose pages shows, as in gateway mode, leaves out its name), the gateway's address at its foot (`sideGwRead`, read from `/api/providers` only while there is a sidebar, or drawn at once from boot.js's `sideGateway`, and read again when `/api/state`'s `gateway` (`gateway.URL()`) no longer names the line's address or the early providers list's, so a port moved outside the page, by `MAGPIE_ADDR` or settings.json, shows when the window comes back without a providers read on every return (`sideGwRead` and `sideGwMoved` in `plugins/gateway/settings.js`, the latter called by `load`, #8856); on a page other machines open, `magpie web`, it is `MAGPIE_PUBLIC_URL` while they are let in, as the Gateway page's address and About's Gateway URL are, noahhrreion on Discord; a port applied in Settings redraws it), and the header a breadcrumb (`renderCrumb`). A page whose head holds only its tools (Library, Plugins, Settings, and the Agents page's search) has them in the title bar after the breadcrumb, `tools` setting the room between it and the window's own buttons. It writes the room (`--tools-l`, `--tools-r`, `--crumb-max`) on the breadcrumb and on those heads (`TOOLS_UP`), never on `<html>`, where a value is every element's: each page's own title width moved it on every switch, and the whole open page was styled again on the next frame (jimlee0824v2 on X: switching inside My models stuttered; Routing's ~12ms a switch, `models-switch-restyle.test.cjs`). Only the bar's height, `--top-h`, which dialogs read too, is on the root. When they don't fit there the tools show their icons alone (`tools-tight`; each keeps its name as `aria-label` and in its tooltip), then the breadcrumb drops its leading parts, and last the page's name is cut at its end, so no tool lies over the title (#2625, `title-bar-tools.test.cjs`). The Routing groups page (`gActs` in `plugins/routing/client.js`, an `IntersectionObserver` on the toolbar's row; chen on Discord) shows its tools there only once the reader has scrolled them out of sight, and puts them back in their row when it shows again — the same nodes moved, `.afloat` while in the bar, which `tools` measures. The groups' filter goes up with them, first among them, keeping its words, caret and focus as it moves (`gQTo`); typed into there, the page is brought to the first match (`gQToList`), and the typing is the reader's own move (`scrollOnPurpose`), so a click's hold doesn't chase the filter back down into its row when the matches grow too few to scroll past. A narrow window, with no room in its bar, holds the toolbar at the top of the page instead. The Providers page instead keeps `+ Add provider` in `#pvHead` at the top right and swaps in place (`.pv-adding`) to `#addSheet`. Both heads, `#pvHead` (the search, Select, Hide accounts, Add provider) and the sheet's `.row-head` (with `#pvBack` and the catalog search), stay sticky at the top of the page on every width, so a long list never takes Add provider out of reach (chen on Discord); `addfloat.js`, loaded as `renderProviders` first draws, marks one `.stuck` once something scrolls under it, which fades in its frosted backdrop. `headRoom` writes `#pvHead`'s height to `--head-h`: the Select bar (`#pvSel`) holds under it, and the rows carry it as `scroll-margin-top`, so one brought into view or reached with Tab stops below the head. It is on the rows, not the view's `scroll-padding-top`: with that, a click in the held search had the browser scroll the page to bring the search out from under itself, which the click guard counts as a scroll no one asked for. The groups' buttons fade and rise 4px in (200ms) and out (150ms), reduced motion keeping the fade, and what one opens at the list's top (Import, Smart create, New group) brings the page up to it (`group-toolbar-dock.test.cjs`). The open page's own tabs (`NAV_SUBS`: Usage, Library, Plugins, Settings) are listed under it as `.nav-s` rows (`role="tab"`, `data-of` the page tab's id) and the page's strip is hidden; Settings' are listed above its button at the foot, which is laid from its end (`.side-foot`'s `column-reverse`, its rows kept whole and scrolled from the end when the window is too short), so the list grows up from the button and the button and the gateway's line stay where they were clicked (jen_celeus on X, `sidebar-settings-steady.test.cjs`); a row's click clicks that tab at once, the selection (`.nav-hl`) having set off as the row was pressed (`navSubGlide`; back if the press leaves the row), and is the list's only shape: a row hovered or pressed has no ground of its own, and a `MutationObserver` draws the list again when the strip changes. A page's tabs share its one scroll, so a row that picks another tab opens it at its top (`scrollOnPurpose` with the row's click); the tab already open, picked again, leaves the page where it is (`sidebar-tab-top.test.cjs`). The list opens and folds with an iOS-like spring (`navSubEnter`, `navSubLeave`; none under reduced motion), and a folding list is out of reach at once. The open page's row folds its list and unfolds it, as a Mac sidebar's disclosure (hkwok06 on X: Settings' list unrolled and only another page, the gateway, put it away): the row carries a muted chevron (`.nav-fold`, `aria-expanded`), turned down to the list while it shows (up for Settings', which opens above its button) and to the side while folded, and the row clicked again, or Enter on it, folds or unfolds the list and leaves the page and its tab as they were (`navFold` and `navFoldRows` in `navicons.js`, imported with the first list; `navSubs` asks `navList("Folded")`). A folded list stays folded, per page, in localStorage `magpie.navFolded`, until its row opens it again. See `nav-sub-fold.test.cjs`. Each sidebar icon (a page's, a list row's, Settings' gear) acts out what it is once as the pointer comes onto its row, in under 450ms: the Agents bot sends a signal and blinks, the Providers key goes in and turns, two pages turn over in the Library, and so on (`navmotion.js`, imported by `navlamp.js` with the lamp, and `navmotion.css`; the icons' parts carry classes in `index.html` and `NAV_SUB_IC`'s part lists in `navicons.js`). The Library's MCP and Skills part bars carry some of these marks on their options and play them the same way (`library-part-icons.test.cjs`). It plays again only after it finished and the pointer came back, never for a touch, and never with reduced motion, the system's or Settings' (`calm()`; navmotion.css also holds still under `data-motion=reduce`, since `holdStill` only turns the reduced-motion rules of sheets already loaded). See `nav-motion.test.cjs`. Each of the sidebar's groups folds under its heading, as a Mac sidebar's sections do: My data, My models, Insights and Extend (chen in #help, 12-06; `data-gl` on each heading and built-in row in `index.html`) and Plugin pages, the plugins' own pages after its heading (named apart from the Plugins page above it, LockUrLep on X, 12-30; `pluginpages.js`; a page in a built-in's place is not in it, and folds with the built-in's group; chen on Discord, 12-05). `pluginfold.js`, which `pluginpages.js` imports at start (and the Plugins heading once it is drawn), makes each heading's word a button (`aria-expanded`, `width: fit-content`, so a press on the empty width beside it folds nothing) with a chevron after the word only while the group is folded; the rows fade and rise away on the ease-out curve (150ms, 200ms back), reduced motion keeping the fade alone, and the root's `data-nav-shut` (the folded groups' names, set by `layout.js` from boot.js before the first paint) hides them in the sidebar only, so the top strip and the tray panel keep every page. The open page's row stays in its folded group, so the sidebar always shows where the reader is. In the reader's own order (`nav-own`) the headings are away and no group folds; `navArrange` gives the headings back, folded as they were, through `pluginFold`. The folds are magpie's, not the browser's: `POST /api/nav/fold` (`{group, folded}`) keeps `navFolded` in settings.json, and Plugin pages' as `pluginPagesFolded` (`POST /api/plugin-pages/fold` still sets it for a window from before), `/config` in Docker, so they hold over an image pulled again and in another browser, and boot.js lists them in `navFolded`. With every group folded the headings keep the gaps they have open. See `sidebar-groups-fold.test.cjs`, `plugin-pages-fold.test.cjs`, `TestNavFoldKept` and `TestPluginPagesFoldKept`. The open page's own row is marked the same way, by one shape (`.nav-top-hl`, the rows' own ground given up to it, hovered or pressed too) that `navTopGo` moves to the row picked on a damped spring, as iOS moves a selection (`NAV_SPRING`, SwiftUI's response 0.42s and damping 0.84). `navglide.js` (imported as the sidebar is made) works the spring out ahead in 60ths of a second and plays it as the shape's own animation, a transform the compositor moves, so a page coming in slowly leaves it smooth as the sub-rows' transition is, and no frame reads the sidebar's layout for it; `navTopStep` only waits for the spring and any fold above to end, then puts it on the row, or sends it the last of the way when the row came to rest off where the fold was to leave it (jimlee0824v2 on X: switching pages dropped frames, the Library's sub-rows didn't; `models-switch-restyle.test.cjs`): it sets off as the row is pressed and comes back if the press leaves the row or the page isn't left, turns with the speed it has when the press changes its mind (read from the plan), and follows its row while the list above it folds, landing where the row ends up (`navTopLands`). The open page's list above the row pressed counts as folding from the press on, since the list folds only once the click lands: aimed at where the row was, the shape had set off down past it and come back up as the list folded (moonnoon94237 on X). It is put in place, not sent, when the window opens on a page or the rows move under it at rest (a `ResizeObserver`), is away while Settings is open (it has its own selection at the foot), comes back fading in on its row, jumps under reduced motion, and isn't drawn in the header's tabs, which have their `.thumb`; that one, as in every segmented switch and the tray panel's tabs (`slides`), and the model picker's `.rail-thumb` jump under reduced motion too (`thumb-reduced-motion.test.cjs`). `#nav` is `position: relative` in the sidebar for it, so `.seg`'s centring `left` and `top` are reset. See `sidebar-glide.test.cjs`. Narrower, the page beside a sidebar would be narrower than Usage's requests table needs (768 points), so they go back into the header's row, as a Mac sidebar gives way in a narrow window. At every width the reader can pick the sidebar or the header's tabs from the title bar's button (`#sideToggle`, ⌃⌘S or Ctrl+Shift+S; `toggleSideNav`), kept in localStorage `magpie.navLayout` (`side` or `top`) and so laid out from the first frame; none picked, the sidebar comes from `SIDE_AT`. Picked in a narrow window the sidebar is narrower (184 points under 860), and magpie web on a phone keeps its own tab bar and has no button. That tab bar (`phoneWeb`, app.css `body.web .top #nav`) lies at the window's foot, as an iPhone app's, over the home indicator's inset (`--tabbar`), with each page's icon over its name. It holds five tabs: with more pages shown than that, the first four and More, whose app menu lists the rest with their icons and ticks the open one, and More is marked while one of them is open and carries a page's dot (`phonetabs.js`, imported by `layoutNav` the first time the page is a phone's; a `MutationObserver` fits it again when a page is shown, left out or opened). A provider refresh received while More is open redraws the list once when the menu closes. Replacing the rows during a tap can cost iOS the click, even when the menu stays in place. While a finger is on More, a scroll behind it cannot dismiss it and send the tap to a card below (`phone-more-all.test.cjs`). Before it the tabs were a strip that scrolled sideways with nothing saying it did, and Agents and the Library lay past its edge (geraldpppppp on X). Status messages sit above the bar. See `phone-tabs.test.cjs`. The two layouts trade places in a view transition (`navMorph`, app.css `.nav-morph`): the sidebar slides, each page's tab flies to its place in the other, and the page slides as one (its old image dropped, so no line prints twice); without view transitions, under reduced motion, or in the Linux app the change is at once: WebKitGTK with compositing off (`WEBKIT_DISABLE_COMPOSITING_MODE`, which `webkit_linux.go` sets without a GPU and under Wayland without the NVIDIA driver) crashes in a view transition. Elsewhere a transition still going after `MORPH_MAX` (1.5s) is skipped, so a webview that never ends one can't leave the window on the old layout's picture. See `side-toggle.test.cjs`. A window made wider or narrower drops what a click held (`heldWidth`): the page laid out again isn't the click's doing. The reader's own place is kept instead for a second while the page is laid out again (`relaid`, a `ResizeObserver` on the open page's parts calling `backToReader`): crossing `SIDE_AT` the browser clamps the scroll to each layout it passes through, and the page ended short of its foot (#1672, `text-size.test.cjs`). See `sidebar.test.cjs`. A sidebar longer than a short window keeps no scroll bar beside its pages: the native bars of `.side-scroll` and `.side-foot` are hidden, and `sidebars.js` (imported by app.js once the sidebar is set up) lays a thin bar over each box's edge that shows while it scrolls, fades about a second after it stops (kept while hovered or dragged), can be dragged or clicked to page, and is gone when the box fits, the same in WebKit, WebView2 and WebKitGTK. Where the engine pulls the box past an end (a Mac's WebKit, whose `scrollTop` then says by how much), the thumb is squeezed against that end by as much, to 8px at the least, and has its length again as the box springs back (chen on Discord). See `sidebar-overlay-scrollbar.test.cjs`. The edge of either box with more past it fades out (`more-above` and `more-below`, set by `sidebars.js`; the foot's own line kept whole), as the views' lists do, so a row cut at the foot's line shows the list going on and isn't read as lying under Settings' tabs (LeptonBit on X: Extend's name cut in half there). See `sidebar-edge-fade.test.cjs`. The window opens on the page the reader last left, as a Mac app comes back as it was (molvqingtai and lc on Discord): `show` keeps the page in localStorage `magpie.lastView` (which the app's webview keeps across restarts, as it keeps `magpie.navLayout`), and `keptView` opens it at start. A page asked for in the address (`?view=`, the tray's links, a reload) wins, Agents too; a kept name that is no page opens the first page, and one gateway mode leaves out opens Providers (`show`); in gateway mode the first page is Providers. A page's button or Find pressed while the header is drawn and app.js is still on its way (a slow link to `magpie web`) is kept by `layout.js` (`earlyPress`) and done by `start.js`, over the kept page and the address's, which names the pressed one from then on: only the last one, and not once anything else was pressed or typed or 5s went by, nor when a link opened the window on something that waits for the reader's answer (`?plugin=`, `?import=`, `?ask=`, `?uninstall=`), which the press would cover or close (`early-press.test.cjs`). Settings › General › Sidebar pages (`navpages.js`, loaded when Settings draws; youimark on X) leaves pages out of the sidebar for this browser alone: localStorage `magpie.navHidden`, read by `navMine` (through `navList`, which reads `magpie.navFolded` too), which `navHides` asks beside gateway mode and the built-in plugins. A hidden page's link, `?view=` or search hit still opens it (`offView` redirects only a page gateway mode or a switched-off plugin leaves out); only the window's kept place gives way, to the first page or Providers when Agents is hidden too (`keptView` in `start.js`), and Providers cannot be hidden (`nav-pages-hidden.test.cjs`). A plugin's page is in the same menu; its tab is made by `pluginpages.js`'s `load` after `start.js`'s `navHides`, so `load` runs `navHides` again each time it draws the tabs (#7335), `navorder.js`'s `navArrange` keeps a plugin's page in a built-in's place beside that built-in when the order is put on after the tab is there, and the kept place a plugin's page opens on gives way the same way (dolacmeo on X: a plugin's page left out came back after a reload). The same menu puts the built-in pages in the reader's order (chet030714 on X): a row dragged by its grip (with a mouse, a finger or a pen: `dragRows` through `dragListen`, which cancels only on the row's own `lostpointercapture`, since a finger's implicit capture on the grip is lost to the row and bubbles up; 40 points wide where the pointer is coarse), or moved with Alt+↑/↓, is kept in localStorage `magpie.navOrder`; `navArrange` in `navorder.js` (which `navHides` imports only once an order is kept, and `navpages.js` with the menu) moves the `#nav` buttons into it, so the sidebar, the header's tabs and a phone's tab bar (`phonetabs.js`: the first four, the rest under More) all follow, and while the order isn't the home one the groups' names are taken out of `#nav`. `navOrder` puts a page the kept order doesn't name (new in an update) after the page it follows at home; Default order removes the key. Plugin pages keep their own order in their group (`nav-pages-order.test.cjs`). Opening on it scrolls nothing. See `last-page.test.cjs`. | [`assets/app.js`](../../internal/gui/assets/app.js), [`assets/app.css`](../../internal/gui/assets/app.css) |
| Settings › Privacy & Security | The page opens on what masking kept from vendors (`drawMaskObs` in app.js, fed by `/api/masking/summary`): the values masked over 7 or 30 days with a chart of the days, the kinds, what only the local model found, agents to providers, and the values masked most, each shown only while pointed at (`maskTip`, `/api/masking/value`, which says it is gone after a restart). Its records (`drawMaskRecs`, `/api/masking/records` and `/api/masking/record`) take the page's place, filtered by kind, finder, agent or provider, a day at a time, each opening on the text the vendor saw with its placeholders marked. Without the request's text (`/api/masking/sent` no longer holds it, after a restart or past the newest kept) and with no value in memory, Original and Side by side can't be picked, and each says why as its title, in the words of the one line under them; a read that failed is said as such, never as a restart (`maskContent` in `plugins/redact/page.js`, #4045, `masking-records.test.cjs`), and nor is Show request content off (`hidden` on the record, `hidesMaskedText`; gateway mode, as in Docker, until the admin turns it on): the line says magpie keeps none of what requests said, with a way to the setting outside gateway mode, and a record this run holds (`held`, `maskrec.Held`) says what its answer put back, none included, rather than that it can't be known after a restart (rigentei on X). Values read off an image the request carried (`img`) are an item of their own, since no text has their placeholders: each value as written here and its placeholder as the vendor got it, with the request's images as they went (up to four, `maskPics`: a `data:image/` URL, or Anthropic's `source.data` and Gemini's `inlineData.data` with their media type) under the vendor's side, where the first image was; an image's base64 is never shown as text (`maskImageItem`). A search field over the requests (`maskQBox` in `plugins/redact/page.js`; r3inbowari on X: was this word masked?) sends `q` to `/api/masking/records`, which keeps, among every record kept and not only the page shown, those with a value that has the word in it whatever its case, as the masker remembers the value in this process, or whose placeholder is the word (`maskSearch` in `masking.go`, `maskrec.Filter.Value`); the word goes nowhere else. A row inks the kind of the value it was found for (`hits`), nothing found says so with the word, and a value the masker no longer knows (masked before magpie last started) is said to be unsearched (`unknown`), never a miss (`TestMaskingRecordsSearch`, `masking-search.test.cjs`). `maskedBadge`, on the Gateway page's recent calls and the Routing page's log, opens a request's own record (`openMaskRecord`), in amber with the count sent as written when every value found was on Warn. Below the card, *What to mask*, *How it's found* (the rules, always on while anything is masked, and the local model on top of them), *When a value is found* (Mask, Warn or Block per kind, the secret kinds first and the personal ones behind *Show all kinds*, and the *Never mask* list; `renderMaskActions`, with *Never mask* and *Masked words* drawn a value a row by `wordList` in `plugins/redact/settings.js`, saved as the same list of strings the one comma-separated box saved, `redact-words-list.test.cjs`; each list has *Import…*, which adds pasted words or a chosen file's to the list and never drops one, and *Export* in the app menu: *Copy*, or *Save as a file*, a word a line, which `POST /api/masking/words/export` writes from the saved list to Downloads beside any earlier one and magpie web downloads in the browser (JenrySun on X; `saveMaskWords` in `masking.go`, `TestMaskWordsSavedAsFile`, `redact-words-import.test.cjs`), Last under *When a value is found*, *All masking settings* (`maskSetRow` in `plugins/redact/settings.js`; eachg0 on X: magpies forwarding through one magpie mask once only when their settings match) has *Copy*, the whole set as JSON (`maskingSet` in `/api/settings`, `masking.ExportText`: every setting `masking.Fingerprint` covers, no keys, accounts, local model folder or *Instead of masking, send to*), and *Import…*, a box whose text `POST /api/masking/import` puts in place of this magpie's set under one settings lock (`settings.Edit`), all of it or nothing: text that isn't a whole set, or a set with a value magpie refuses, changes nothing and is said in the count line, with the box kept. The row shows `maskingPrint`'s first eight characters, the same on two magpies that mask alike (`TestSetImportAllOrNothing`, `redact-set-import.test.cjs`). *Try it* (`renderMaskTry` in `masktry.js`, imported when the row is drawn; the text as the vendor would get it from `/api/masking/preview`, kept in no storage) and *Sharing*. *Agents' session history* (`renderSessionReads`, read from `/api/sessions/reads` only while the Privacy part is shown) has *Agents found later* and a row per agent found, the choice the Sessions page asks first on a fresh install; see [gateway sessions](gateway-sessions.md#which-agents-sessions-magpie-reads). While anything is masked, *Instead of masking, send to* (`redactRouteRow` in `plugins/redact/settings.js`, the redact plugin's part of Settings, `renderRedact` and what it adds to it, so app.js carries none of it) picks, in the app menu, a model a request masking would change goes to as written: Off by default, and only the models `/api/settings` lists as `maskRouteModels` (every route of theirs unmasked, `gateway.MaskRoute`), saved with `POST /api/settings/redact-route` (`redact-route.test.cjs`). *Advanced* has, while anything is masked and routing groups are on, *New routing groups* (`newGroupsRow` in `plugins/redact/settings.js`; bxgz233 on X), *Follow providers* or *Always masked*, saved as `redactNewGroups` and read only as a group is made; it is no part of *All masking settings*, since it changes nothing of how a request is masked (`redact-new-groups.test.cjs`). See [gateway routing](gateway-routing.md) for what is recorded. | [`assets/app.js`](../../internal/gui/assets/app.js), [`masking.go`](../../internal/gui/masking.go) |
| Settings › Allowances › Alerts | Every notification magpie shows (`notifier.sendAs`) also goes to each channel set (`alertPush`, `channels` in `bark_daily.go`): Bark, a Telegram bot and chat, a Discord webhook (gandli on X) a Pushover app's token with the user's key (VersunPan on X), a DingTalk custom robot's webhook with its optional signing secret (加签: `timestamp`, `sign` = base64 HMAC-SHA256 of `timestamp\nsecret`), a ServerChan SendKey (Turbo `SCT…` to sctapi.ftqq.com, Server酱³ `sctp<uid>t…` to `<uid>.push.ft07.com`, `scx-<uid>-…` to `<uid>.max.ft07.com`; yingxianyu on X), and a topic on an ntfy server with an optional access token (KFCMacdonald_s on X), and the daily summary goes to all of them. As they leave this computer, an account the user gave no name, which its vendor names by a phone number, is titled with the number cut to `138…78` (`provider.AccountAlerted`, `TestAlertsCutAPhoneNumber`): allowances, balances, reminders, sign-ins and the summary alike. Each is saved through `POST /api/settings/alert-channels` (`settings/bark` for Bark), checked before it is (`settings.CheckTelegram`, `CheckDiscord`, `CheckPushover`, `CheckDingTalk`, `CheckServerChan`, `CheckNtfy`), and tried with `POST /api/alert-channels/test`; tokens, webhooks, the user key, the signing secret, the SendKey and the ntfy topic (whoever knows it can read it) are never sent back to the page (`stateSettings`). Under the list, Advanced holds the Bot API server Telegram's go to where api.telegram.org is blocked: a self-hosted `telegram-bot-api` or a proxy to Telegram's (`settings.TelegramAPI`, Hexguu on X). It is an http(s) address with no login, query or fragment (`CheckTelegramAPI`), kept with no slash at its end and as "" for Telegram's own (`NormalTelegramAPI`), and the token still goes in its path, `<server>/bot<token>/sendMessage`. It is no secret, as Bark's server isn't, and a saved one opens the fold. A DingTalk robot with keyword security needs a keyword every message holds: a text that doesn't name magpie is headed "magpie · ", so `magpie` works as one. DingTalk answers 200 with `errcode`, ServerChan with `code`; anything but 0 is the failure the page says. ntfy is sent its "Publish as JSON": a POST to the server's root, never the topic's address, where the JSON would be the message. An empty server is https://ntfy.sh; one's own is an http(s) address with no path (ntfy can't be served under one), under the same Advanced with its access token, and a topic pasted as its whole address is split into the two (`NormalNtfy`). Server, topic and token go and stay together in Remove, a keyless backup and sync, and a server named without its token, a pasted topic's too, drops the old one, so a token never reaches a server it wasn't given for. The title and message are cut to ntfy's 1024 and 4096 bytes, the JSON to 8192; no redirect is followed, and a 200 with no message id isn't ntfy's. `TestAlertChannelsSettingAndTest`, `TestPushoverAlertChannel`, `TestDingTalkServerChanAlertChannels`, `TestNtfyAlertChannel`, `TestNtfyFollowsNoRedirect`, `TestTelegramOwnAPIServerSetting`, `TestTelegramOwnAPIServer`, `alert-channels.test.cjs`, `alert-pushover.test.cjs`, `alert-dingtalk-serverchan.test.cjs`, `alert-ntfy.test.cjs`, `alert-telegram-api.test.cjs`. | [`bark.js`](../../internal/gui/assets/bark.js), [`bark_daily.go`](../../internal/gui/bark_daily.go), [`chatpush.go`](../../internal/chatpush/chatpush.go), [`chatpush.go`](../../internal/settings/chatpush.go) |
| Built-in plugins | Plugins › Built-in, the page's first tab (`drawBuiltin` in `plugins.js`, rows by `renderBuiltins` in `app.js`), lists magpie's built-in plugins, each with a name, a line on what it is and a switch: Routing groups, Library, Observability, Sessions, Warm-up and check-in, and the Gateway and Routing pages (Essential). An `Optional` one (Skydive) has no row there: `pluginown.js`, loaded with the Plugins page, gives it a card in Discover with Install, then Open, and a row in Installed with Open and Remove; a window without its page (a browser's tab, Windows, Linux) has neither. A plugin on with settings has their rows under its row, drawn from its schema by the kernel's `ui.form`, and a change posts `{id, config}`. The Gateway page is drawn by its plugin's own scripts through the window's kernel (`kernel.js`, `assets/plugins/gateway/`); see the [plugin runtime](plugin-runtime.md), "The window's kernel". They are `plugins/*` registered with the [plugin runtime](plugin-runtime.md); `GET /api/plugins/builtin` says each one (`builtinJSON`: on is active, the user's own choice, what of it is in use) and `POST {id, on}` (or `{id, config}`) writes plugins.yml. A page marks what goes with a plugin `data-feature="<id>"`. Off, `featureStyle` hides everything so marked (rows drawn later too), `navHides` leaves its page's tab out of the sidebar and the header, `show` opens Agents for an address kept for it, and `setSetTab`, `partShows` and `findSettings` leave its Settings tab and rows out, of the search too. Settings' search lists the built-ins themselves after its own rows, off or on, by name, line or a setting in their schema (Gateway's Recent calls at a time is on its own page), and Open lights the row in Plugins › Built-in (`setFeatsFind` in the lazy [`setfeats.js`](../../internal/gui/assets/setfeats.js), `settings-search.test.cjs`). Its provider links are drawn the first time a search wants them (`provlinks.js`). A part is found by its name, not its tab's id ("usage" no longer brings all of Allowances; Observability also answers to otel). A hit under a folded Advanced is unfolded while the search lasts and folded again when it ends (`setFolds`). The settings an agent's sheet or the Claude editor builds only when opened (Claude Code's prompt cache and commit signature, an agent's own fields, the run mode) have links there too, whose Open opens the sheet or editor and lights the row (`sheetLinks`, `lightWhen`; `settings-search-reach.test.cjs`). One in use stays on: its switch is disabled and the row says what uses it, and the POST refuses it off. A plugins.yml that doesn't parse is said above the list and no switch moves. `boot.js` says which are off (`featuresOff`) and their settings (`pluginConfig`) before the first paint, and `settings.builtins` carries the list on every state read. The TUI doesn't follow them. See `builtins.test.cjs`, `builtins_test.go`. | [`builtins.go`](../../internal/gui/builtins.go), [`assets/plugins.js`](../../internal/gui/assets/plugins.js), [`assets/app.js`](../../internal/gui/assets/app.js) |
| The app's log | `runGUI` and `runPanel` (so `magpie`, `app`, `tray`, `panel`, a window view and a `magpie:` link) call `startLog` before `gui.Run`: `applog.Start` sends the standard logger, which the gateway, the plugin host and Wails' error handler write to, to `app.log` in `appdir.Logs` as well as stderr (`quiet`, which never fails, first, since io.MultiWriter stops at a failed writer and an app opened from Explorer has no stderr), and points `debug.SetCrashOutput` at it, so a panic is in it. The runtime writes a fatal error's reason (`fatal error: concurrent map writes`, `runtime: out of memory`, a native crash's `Exception 0xc0000005`) to stderr before it counts itself as crashing, so the crash output gets only the trace after it; on Windows an app with no stderr of its own (none, or NUL) has stderr pointed at the log instead, through a duplicated handle, and the crash output left off (`crashTo` in [`crash_windows.go`](../../internal/applog/crash_windows.go)). Opened from the Finder, the Dock or the Start menu the app has no terminal, and wrote its log nowhere (rayem1w on X, 0.1.2330). The folder is `~/Library/Logs/magpie` on macOS (beside the launch agent's `serve.log`, which launchd writes for `magpie serve`: the two processes never share a file), `%LOCALAPPDATA%\magpie\logs` on Windows, `$XDG_STATE_HOME/magpie` (`~/.local/state/magpie`) elsewhere, and `logs` in a portable data folder. The file is 0600. At 5 MiB (`Limit`) it becomes `app.old.log`; when another magpie (an update's new process) rotated it already (`os.SameFile` of the open file and the path differs), it is only opened again, and when it can't be moved it is emptied. Each entry goes through `scrub` on its way to the file and to stderr alike: it drops control characters but newline and tab (`termsafe.Text`: a vendor's or a plugin's words quoted in the log would otherwise reach the terminal it is read in, `magpie serve`'s or a `tail`'s, as escape sequences that set its clipboard or title), indents every line of an entry after its first by a tab, so a line break in what it quotes (a refused request's path with `%0A` in it, written before any key is asked) begins no line that reads as magpie's own or as a crash's (`TestNoEntryWritesAnothersLine`), keeps at most 256 KiB of an entry (`maxEntry`), and masks bearer and basic credentials, a link's `user:password@` and its parameters whose names end in key, token, secret, signature, credential or code (a signed S3 link), private key blocks, JWTs, a long value under a key's or a token's name, and the key shapes masking knows (`TestScrubLinksAndFields`; `TestScrubKnowsWhatMaskingDoes` has one of each, plain and quoted after a `\n`, and a shape added to `redact`'s rules goes there and in `secrets` too; one added to its table of vendors' heads is `redact.ScrubKeys`' and needs nothing here), though nothing logged is meant to carry one. Each expression runs only on a line that holds one of its markers. A process that writes no file logs through the same (`applog.Stderr`, set first in `cli.Main`; `TestMainScrubsWhatItLogs`). Settings › About's Log row (`#logRow`, `settingsJSON.Log` from `applog.Current`, so `magpie web`, which writes no file, shows none) has its path and an Open (`POST /api/settings/log/reveal`) that shows its folder; `magpie log` prints where every log is, `-n` the last lines, `-f` follows across a rotation, both without the control characters an older log or a crash's trace can hold (`toTerminal`; `TestTheAppWritesItsLog`, `TestLogFollows`, `TestLogPrintsNoControlCharacter`). | [`internal/applog/applog.go`](../../internal/applog/applog.go), [`gui_on.go`](../../internal/cli/gui_on.go), [`log_cli.go`](../../internal/cli/log_cli.go) |
| A run that ended without quitting | Each run of the app keeps a marker beside the log while it runs (`app.<pid>.run`: version, how it was started, when, and when it began to quit), written by `applog.Start`. A quit logs `quitting` (`applog.Quitting`, first in `OnShutdown`) and `ended: <why>, after <time>` (`applog.Ended`: OnShutdown's end, `cli.exit`'s code, a signal in `die`, Wails' fatal error, `Stop`) and removes it. The next start reads every marker whose process is gone (`pidState`: a pid that can't be looked into counts as running, and one whose process started after the run did is the run gone) and logs one line, `magpie V (how, pid N, started …) ended without quitting:` with what is known: the first line of its crash in the log after its start line (`crashIn`; a trace with no reason is "a fatal error, whose reason went to stderr", and a stack the app logged itself is none) with the signal it came from and the first frame outside Go's runtime (`crashWhere`: Go's first line is "fatal error: fault" for a bad address and for a page of magpie.exe Windows couldn't read alike, and a log sent as its last 200 lines holds neither), that it began to quit and never finished, on Windows what the Application log recorded of it (`systemRecord`: Application Error's exception, module and offset, or Application Hang, through `wevtutil`), or that nothing of its own was recorded, so it was ended from outside or crashed in a system library. Yuanshennbon32 on X: magpie 0.1.5471 "quits by itself" on Windows and its log had nothing. The start doesn't wait for Windows' answer, a child process of 0.1 s and up to 5: a crash in the log is known when `applog.Start` returns (`applog.CrashedIn`), the line is written when the answer comes, and its marker goes with it, so a run that ends before leaves it to the next (`TestStartDoesNotWaitForTheSystemsRecord`). Of two magpies started together, the one that makes `app.<pid>.run.said` beside the marker (`O_EXCL`) removes it and says its line (`sayOnce`): two removes of one file at once both succeed on APFS and NTFS, and so do two renames on NTFS, so neither can tell them apart (#12148). A `.said` left by a start that ended holding it goes after a minute, for the start after that (`TestSaidLeftByAnEndedStart`). A marker is said once and removed (`TestUnendedRunSaidByNextStart`, real child processes for a panic, a stack overflow, concurrent map writes, a kill, a kill mid-quit and a quit; `TestRunningMarkerLeft`, `TestCrashIn`, `TestEventsOf`). | [`internal/applog/run.go`](../../internal/applog/run.go), [`pid_windows.go`](../../internal/applog/pid_windows.go), [`winevent.go`](../../internal/applog/winevent.go), [`app.go`](../../internal/gui/app.go) |
| No GUI build | `-tags nogui` builds magpie without the GUI: `hasGUI` is false and `runGUI` says to use `magpie tui`. The files of `internal/gui` that need Wails build under `!nogui`. | [`gui_off.go`](../../internal/cli/gui_off.go) |
| Open at login's program | The record (a Run value on Windows, a launch agent on the Mac, an XDG entry on Linux) starts its program with `tray`, which only the app can open. Whichever build turns it on, Settings' switch or `magpie autostart on` from the app or the terminal build, it names the app (`atLogin`): the app names itself, and a build with no GUI (magpie-cli) names the app it goes with (`appFor`): `magpie.exe` beside it, else the copy `update.InstalledApp` finds, on Windows; magpie.app in /Applications, else ~/Applications, on the Mac. On Linux, where the two share install.sh's path and a program elsewhere can't be told apart, it names none and says so (`ErrNoApp`), unless a package's own entry starts magpie. Which build a program is comes from its headers (`showsTray`: a GUI-subsystem PE, a Mach-O loading WebKit), never from running it. The app opening repairs a record a terminal build wrote before this (#5308): on Windows the Run value, keeping its arguments and Task Manager's switch; on the Mac the launch agent. A record naming another copy of the app, or a program that isn't there or can't be read, is left. See `TestAnyBuildNamesTheAppInTheRunKey` and `TestRefreshRepairsATerminalBuildsRunValue` (real registry, under a key of the test's own), `TestTerminalBuildNamesTheMacApp`, `TestRefreshRepairsATerminalBuildsLaunchAgent`, `TestTerminalBuildOnLinuxWritesNoTray`, `TestShowsTray`. | [`autostart.go`](../../internal/autostart/autostart.go), [`tray.go`](../../internal/autostart/tray.go), [`autostart_windows.go`](../../internal/autostart/autostart_windows.go), [`autostart_darwin.go`](../../internal/autostart/autostart_darwin.go) |
| The terminal quitting | `magpie tui` that served the gateway with an agent connected hands the gateway on as it quits, on Linux where nothing opens magpie at login (a WSL distro, a server over SSH; zaidu259434 on X): `keepGateway` starts magpie's service when it is installed, installs it (`daemon.Install`) when the user never removed it (`daemon.Removed`, a mark `magpie daemon uninstall` leaves), and otherwise starts `magpie serve` in its own session (`serveInBackground`, log in magpie's cache). Elsewhere, or with nothing connected, it only says the gateway stopped. Where magpie opens at login (`autostart.Enabled`, which on Linux counts a package's own autostart entry, also on a box no desktop logs into) it leaves the gateway to the app, and the note says `magpie autostart off` has the terminal hand it on where no desktop logs in (`atLoginNote`, #3756). | [`keep.go`](../../internal/tui/keep.go) |
| The terminal with no agents | `magpie tui` decides gateway mode as `magpie web` does (`gatewaymode.Decide`: Settings' On or Off, then `--gateway`, a container that runs magpie as its app, no agent found here), and in it leaves the Agents page out, the keys numbering the pages shown. In gateway mode, or with no agent to set, it opens on Providers; it used to quit with "no supported agents found", which left a server or a container with no terminal pages at all (sppp on Discord). The Agents page with no agent on it (gateway mode turned off) says in one line that other computers' agents connect through Remote magpie or `magpie agent config`, and a row's keys do nothing there; `magpie ls` with no agent names `magpie agent config <agent> --gateway`. See `TestNoAgentsOpensOnProviders`, `TestTUIGatewayModeFollowsSettings`, `TestTUIGatewayFlag` and `TestListNoAgentsSaysAgentConfig`. | [`tui.go`](../../internal/tui/tui.go), [`gatewaymode.go`](../../internal/gatewaymode/gatewaymode.go) |
| The app quitting | A Quit the user chooses (the tray's Quit, the panel's and window's Quit, Command-Q on the Mac) while agents are connected to the gateway this process serves asks first (see [A Quit asks while agents go through magpie](#a-quit-asks-while-agents-go-through-magpie)). Closing the window only hides it: magpie stays in the menu bar or the system tray and the gateway keeps serving, on Windows too. | [`quitask.go`](../../internal/gui/quitask.go), [`quitask_app.go`](../../internal/gui/quitask_app.go), [`quitask.js`](../../internal/gui/assets/quitask.js) |

## Agent installation

The Agents page reads `GET /api/agents/install` as an object with `agents`,
`catalog` and `packageManager` (#4122). `agent.Installs` chooses the first installed
manager in the order bun, Yarn Classic, pnpm, npm. Yarn 2 and later are
passed over because they have no global install command. Each package
command uses that manager and the install script permission already used
by its updater (`withScripts` in `internal/agent/cliupdate.go`). On
Windows a manager found as a `.cmd` (Node.js's `npm.cmd`, npm's `pnpm.cmd`
and `yarn.cmd`) is written with `.cmd`, and npm's command with no manager
found is `npm.cmd` (`pmWord`): PowerShell runs the `.ps1` beside it first,
which its default execution policy refuses. Vendor installers and Homebrew
commands are offered as before.

When no manager is found, `packageManager` is empty and the commands use
npm. One note asks the user to install Node.js from nodejs.org first.
The page only offers commands to copy into a terminal.
Every agent in `GET /api/state` and `GET /api/agents/install` (`agents` for
uninstalled CLIs with install commands, `catalog` for uninstalled desktop/IDE
agents without one) carries `website` (tagged with
`utm_source=magpie&utm_medium=app&utm_campaign=agents` via `agent.ReferralURL`),
`description` and optional plugin `descriptions`, resolved by `Agent.About`
(`internal/agent/about.go`, with `agentplug.Desc` and `plugin.PackageAbout`
fallbacks for third-party agent plugins). In the window, Details opens on
installed rows (connected or not) and uninstalled rows alike, showing About
and Website (`internal/gui/assets/agentabout.js`).
See `internal/agent/about.go`, `internal/agent/install.go`, `loadInstalls` in
`internal/gui/assets/app.js`, `internal/gui/assets/agentabout.js`,
`TestInstallPackageManagerSelection`, `TestEveryAgentHasAbout`,
`TestAgentsStateAndInstallIncludeAboutAndCatalog`, and
`internal/gui/tests/agent-about-website.test.cjs`.

For a reverse proxy serving `magpie web` under a path such as `/magpie/`,
set `MAGPIE_WEB_URL=https://example.com/magpie` and strip `/magpie` when
forwarding to magpie. `PageAt` also accepts `MAGPIE_PUBLIC_URL` when it names
the page's proxy. The page loads its API relative to the mount, and sign-in
and Artifact redirects restore the public prefix. Serve the page on an
origin where you trust all other pages, since paths share a browser origin.

## Runtime path

1. `magpie` with no arguments, `magpie app` or `magpie tray` calls `runGUI`, which starts the app's log (`startLog`, above) and calls `gui.Run`. A `nogui` build runs the TUI instead. A second launch hands over to the instance already running. `magpie` with no arguments (`runOpened`) is a plain open, as the Finder, the Dock, the Start menu, a desktop entry or another app's updater opens it, and sets `gui.PlainOpen`. Settings › General › Advanced › *Show window when magpie opens* Off (`settings.OpenInTray`, its own route `POST /api/settings/open-window`, this computer's own) makes such an open show the menu bar or tray icon alone, as a start at login does (`plainOpenInTray`, `TestPlainOpenInTray`; Alex on Discord, whose updater opened the window after every update). It is asked after the hand-over, so opening magpie again while it runs, the Dock icon or the tray icon still shows the window. A restart magpie makes itself is never plain: the Mac's `open -n` says `--args gui` with the window up and `--args tray` without (`openCommand`, `TestRelaunchOpen`), and elsewhere `RelaunchArgs` says the same. On Linux with no tray host, Off leaves only a second launch to show the window. On Windows, before any window is made, `webView2Check` asks Wails whether the WebView2 runtime is there (`Env.Info().PlatformInfo["WebView2"]`, "" when its lookup fails; a key Wails doesn't set counts as there). Without it Wails would exit on the first window with nothing on screen, so magpie logs it, shows a Windows message box in the reader's language naming the runtime, Microsoft's download page (`webView2Page`) and `magpie web` / `magpie tui`, opens the page on Yes, and `Run` ends (#1806, `webview2.go`, `TestWebView2MissingFromWails` on Windows). The box can't come from `ErrorHandler`, which runs on the thread Wails makes its windows on.
2. `startBackend` brings up the gateway, or finds another magpie serving it.
3. The panel and the window load `index.html` from `Handler`. `boot.js` passes the saved language, theme, colorblind mode, text size and desktop font choices before the first paint. It also puts in the look of the reader's own (`appearance.go`, CHENGJIAHEGOXIS on X): Settings › General's Accent color (`accent`, `#rrggbb`; `accentVars` darkens it on the light theme and lightens it on the dark one until it reads as text at 4.5:1; it also sets `--mark`, the ink of what is chosen: the open page's sidebar icon, a switch's or tab's chosen option, Library's switches and radios. `--mark` is `var(--fg)`, graphite, until the user picks an accent, so a picked colour shows on the page it is picked on. A picked colour also tints the theme's grounds, the window's and the tray panel's (`--bg`, `--card`, the pills, lines and the dark menus' `--pop-bg`; `tintVars`): each takes 5% (light) or 8% (dark) of the colour's hue, its own lightness kept, so a grey pick changes nothing and text keeps its contrast. The light theme's rule sits on `:root` in both themes, so the dark ones set again every token it sets: the strips' track, `--seg-track`, is translucent white in the dark theme and takes the tinted page's hue as it is, so the dark rules set it back to app.css's own (`darkKept`; CNYellowMaster on X: with an accent picked, Sessions' agent tabs and the Agents manager's switches sat on the light theme's pale grey track in the dark theme; `TestDarkRulesSetEveryLightToken`, `seg-track-dark-accent.test.cjs`). A dark pick, one whose OKLab lightness is under 0.4 (Graphite and every preset are lighter), takes the dark grounds as far toward black as it is dark (`ground`, `darkness`), losing app.css's cool grey cast and taking more of the pick's hue as they go: black draws a #000000 page with its cards, pills, lines and menus the same neutral steps above it, and a deep navy a near-black navy page (`TestDarkPickDarkensPage`). Black's ink starts most of the way to white (`lifted`, by `depth`), so it is not Graphite's grey; on the light theme black is black ink, and white the light theme's dark ink (`TestBlackIsBlack`); with no accent, or under Omarchy, they are app.css's own. `TestTintBasesAreAppCSS` holds the Go bases to app.css, and `TestLookFixture` the GUI tests' `fixtures/look-accents.json` to `lookCSS`) and Background image (a PNG, JPEG, GIF or WebP of 16 MB at most, saved as `wallpaper` in magpie's folder by `POST /api/appearance/wallpaper` as base64 JSON, `{remove: true}` to take it away; `settings.Wallpaper` is its stamp), drawn behind the window's pages under a veil of the theme's background, never in the tray panel or under Omarchy. The cards on a page let it through (`wallCSS`, mirror960896 on X: the opaque cards hid it whole): `.view`'s `--card` and `--card-2` keep `wallPane` (40%) of their colour, while what `wallOpaque` names (sticky heads, tips, a dragged row: whatever is drawn in `--card` over other things) stays whole, and `TestWallOverlaysStayOpaque` fails on a new such rule left out. The masking demo's boxes (`wallGlass`: `.xq-box`, its divider's label) are drawn in `--card` over the card it plays in and nothing scrolls under them, so they are frosted glass (`--wall-glass`, whole under Increase contrast; in the Linux app, which blurs nothing, the label on the dashed line is whole) rather than near-black blocks (chen on Discord); what the demo's browser says once signed in has no ground of its own there, and demo.js fades out the form under it. What a page paints over itself to hide what scrolls under it (the Plugins page's manual box, the ledger's scrollbar, a stuck head such as `#addSheet > .row-head.stuck`) paints `--ground` (or `--frost`, frosted, for a head), the theme's `--bg` without a picture and the veiled picture fixed to the window with one, so it reads as the page and not a band over it (Antony Starr on Discord); `TestWallGroundsFollowThePicture` fails on a positioned rule left on `--bg`. The Background image row's slider sets how much of the picture shows on the page (`wallpaperShow`, slider 10% to 100% — 90% to 0% veil, 138px wide — with legacy 8% still accepted and unset as magpie's own 16%; `{show: n}` on the same route, which a Settings save never changes; chen on Discord): up to `WallpaperShowSafe` (32%) text reads at 4.5:1 on the page and on a card, and secondary text on a card, over a white picture on the dark theme or a black one on the light (`wallpaper-see.test.cjs`), while higher shares let users brighten darker or lower-contrast wallpapers as far as 0% veil. The quiet text, `--fg-2`, `--ctl-fg`, `--muted`, `--faint` and a code comment's `--tk-c`, reads at 4.5:1 on its theme's page, cards, editors and menus, and over the picture it is inked again (`wallInkCSS` in [`wallink.go`](../../internal/gui/wallink.go), 258a14 on X: the line under Usage › Context's "Tuned for you" over a light picture): `wallToneOf` reads the picture's light and dark ends (the colours 2% of a 96×96 grid of its pixels are past), cached by its stamp and file, and each colour moves toward white on the dark theme or black on the light only as far as it takes to read at 4.5:1 on the page veiled over that end at the saved share. A picture on the theme's own side changes nothing, a file that isn't a picture inks nothing, and Increase contrast keeps its own colours. `TestWallInkFixture` holds `fixtures/look-wall-ink.json` to it (`wallink_test.go`, `dim-text-contrast.test.cjs`). Dragged, the page shows it through an inline `--wall-veil` on body, then `lookPaint` takes the saved stylesheet. Increase contrast, on or left to a system that asks for it, keeps the cards whole and the share at 16% at most, and the slider rests. The rules sit inside `@supports` for `color-mix`, so a webview without it draws the plain page. The accent's own colour is picked in an app menu (`colorPop`: hues in four tones, a row of greys and a hex field), not the system's colour panel; it takes no transparency, as the accent is text and fills that must read at 4.5:1. `TestWallFixture` holds `fixtures/look-wallpaper.json` to `wallCSS`. Increase contrast (`contrast`, usrname1833 on Discord: grey on white with hairline edges, projects and their sessions alike) is Settings › General's row beside the theme, as the system's Increase Contrast: `lookCSS` adds [`contrast.css`](../../internal/gui/contrast.css) after the accent's rules, as written when it is `more`, inside `@media (prefers-contrast: more)` when it is unset, and not at all when it is `normal`, so the reader's choice wins over the system's either way. Its colours are the theme's tokens, darker text (4.5:1 on every ground) and edges at 3:1, with plainer hover, selection and focus; in Sessions a project's row is heavier and shaded, and its sessions sit further in. Omarchy's theme is left alone. Its ratios are in the file's header, and `TestContrastRatios` holds them to app.css's grounds (`contrast_test.go`, `increase-contrast.test.cjs`). Custom CSS isn't offered: class names change with nearly every release, so a user's stylesheet would break silently. `bootPrefs.look` says which look was drawn; `applyPrefs` asks `/api/appearance/css` again only when the settings' look differs, and the rows are drawn by the lazy `appearance.js` (`appearance-look.test.cjs`, `appearance_test.go`). A time zone of this magpie's own, Settings › Usage › Advanced › Time zone (`timeZone`, an IANA name; JackyFill on X), is this magpie's, not the reader's: the server cuts its days in it (`usage.Zone`, which then ignores the browser's `tz`; `sessions.Local`; the keys' caps), and boot.js names it (`bootPrefs.timeZone`) and appends `tzshim.js`, which puts the page's `Date` (its local getters and setters, its constructor from parts or a zone-less string, its strings) and `Intl.DateTimeFormat`/`toLocale*` with no `timeZone` of their own in that zone, so a window onto a server in another zone shows its times as the server counts its days. The menu bar's "as of", the quota alerts' reset clocks (`provider.ResetClock`, `alertClockZh`/`Ja`/`De`) and the tray's Today total's day follow it too, so a computer kept in one zone shows magpie in another (Vectorpan on X: the system in Los Angeles, magpie in Shanghai). Unset, boot.js has neither and nothing changes. The row is the lazy `timezone.js` (`sessPick` over `Intl.supportedValuesOf`), imported by `currencyprefs.js`; when Settings draws it with a zone other than `bootPrefs.timeZone`, saved there or in another window, it reloads the page. A plugin's page in a frame and a worker keep the browser's zone (`timezone_test.go`, `time-zone.test.cjs`).
4. The page reads `GET /api/state` and writes through `POST` routes. Each write answers with the new state, built under `held`.
5. Closing the window hides it. On the Mac a full-screen window first leaves full screen (`closeStep`). Opening it while it is full screen takes the user to its Space; any other window comes onto theirs (`showHere`, `TestOpenGoesToTheFullScreenWindow`; zzstar101 on X). The system's close on the panel (a title bar's X, Alt+F4, a window manager's close key) hides it as Escape does, so the tray icon opens it again; a panel lightweight mode let go, no longer `h.panel`, closes (`makePanel`, `TestPanelCloseHidesIt`). On Windows, WebView2's `Embed` dispatches window messages while a window is being made, so a tray click or link arriving then re-entered `openMain`, `panelWin` or `OpenRemote` with no window held yet and made a second one; such a call is now folded into the one being made (`pendingMain`, `makingPanel`, `pendingRemote`: the newest link, and shown rather than quiet if either asked), and a main window no longer held as `h.main` closes for good instead of hiding the one that is (`mainClosingHides`, #7944). A hidden macOS window keeps its WKWebView's page marked visible, so `hideWebview` tells the page it is out of sight before `orderOut`; that makes `document.hidden` and `visibilityState` true, stops the page's polling and frame loops, and pauses CSS animations, all but a view's entrance: held, a view shown out of sight stayed transparent at its first frame, a blank pane under the header and sidebar if the window came up without being told (WaiooT on X); a page told it is back finishes any view entrance still running (`playViews`). `showWebview` tells it it is visible again (#4293). Lightweight mode lets go only of a window closed this way: one covered by another app's window, minimised, or open as magpie was hidden is still open (`windowUp`, not Wails' `IsVisible`, which is the occlusion state), and so is it for the Dock while the window is open and for a restart (#1381, `TestCoveredWindowStaysUp`). On the Mac the tray icon and a usage cell close an open panel by the same test (`windowOpen` in `togglePanelNow` and `trayCellClick`, not Wails' `ToggleWindow`), so under a window over the whole screen, such as a remote-desktop server's privacy curtain, the icon still closes the panel instead of showing it again (#1661, `TestTrayCellClickReleasedPanel`). On Windows a hidden window's WebView2 is put on its low memory target (`lowWhileHidden`, [`memtarget_windows.go`](../../internal/gui/memtarget_windows.go): `ICoreWebView2_19::put_MemoryUsageTargetLevel`, on each hide, on a page that comes while hidden, and back to normal on each show), so the panel and the window kept loaded in the tray stop holding what they last drew; the page stays loaded and running, unlike lightweight mode. In the tray the WebView2 processes' private working set went from ~170 MB to 20 to 40 MB, while their commit charge stayed where it was (molamaker11 on X). WKWebView and WebKitGTK have nothing magpie can set for it.
6. The window opens as it was last left. Its settled size and whether it was maximised are kept in `settings.Window` and `settings.WindowMaximised` (`settle`; per machine, see `KeepOwn`). A maximised window keeps the size it restores to. `makeMain` opens it at that size (`openSize`). On its first show, `placeMain` maximises it again on the Mac and Windows (on Windows once the page has come). On Linux, `makeMain` makes it maximised with `StartState`. On Windows a size larger than the screen's work area is fitted and centred (`fitRoom`), and the larger size stays kept. Where it was left is kept too, in `settings.WindowAt` (its top left corner across every screen, in the system's coordinates), so after a restart or an update it opens there rather than in the middle (jorbenzhu on Discord). `keepAt` saves it once a move or resize has rested for half a second, unless the window is full screen, minimised or hidden; `settings.Save` writes through temp and rename, and a settings file that can't be read is left alone. On its first show `placeMain` puts it back (`putBack`): `openAt` takes the screen holding most of the window, moves the window fully onto that screen's work area, and leaves it centred when no screen holds any of it, such as a monitor that is gone, or when the screens or the file can't be read (`TestOpenAt`). On the Mac `mainAreas` reads the screens from AppKit at that moment, in the points of the window's `Position` (`flipped`): Wails' Screen manager has none until the app has finished launching, which is after the start places the window, so every start centred it (pluo, #2785; `TestStartPutsTheWindowBack`). A place the system gave the window isn't one the user did, and `systemPlace` keeps it out of `settings.WindowAt`: the middle it opens in when the kept place is on no screen there, and wherever it is put when its display goes away while it is open. The kept place stays until the user moves the window, so it opens on that display again once it is back (`TestSystemPlace`). A maximised window has no place of its own; maximised on another screen than its kept place's, that place moves to the same spot on that screen, and the window opens maximised there (`TestMaximisedKeepsItsScreen`). Under Wayland a window can't place itself, so nothing is kept or put back there unless GDK_BACKEND is x11 (`keepsPlace`, `TestKeepsPlace`). The pin in the window's title bar, between Refresh and Settings (`#pin`, `renderOnTop`; NovaStudiosss on X, to watch Usage and Routing while working in another app), keeps the window above other apps' windows: `POST /api/window/ontop?on=1` (or `0`) saves `settings.OnTop` (`SetOnTop`, this computer's own, kept through a Settings save) and calls `SetAlwaysOnTop`, and `makeMain` opens the window pinned when it is set. boot.js says whether there is a pin (`pin`, `pinnable` in `ontop.go`) and whether it is pressed (`onTop`) before the first paint. There is none in the panel, in a browser page or `magpie web`, or under Wayland (the same `keepsPlace`: GTK's keep-above does nothing there), and the route refuses there with 400 and saves nothing (`TestPinKeepsWindowOnTop`, `TestPinRefusedWithoutAWindowToPin`, `window-pin.test.cjs`). The tray's panel isn't kept: on the Mac and Windows it opens under the tray icon, and on Linux where the click was.
7. The page's header is the window's title bar. `plainTitlebar` sets it up once the app has started, and again on a window lightweight mode made again (`madeAgain`). On Linux it hides GTK's title bar and keeps the shadow and the resize edges; GTK 3 leaves the corners square. On the Mac the traffic lights are inset into the header (`MacTitleBarHiddenInset`). The lights are centred 26pt below the top, level with the logo and wordmark in either navigation layout at every text size (app.css's 50pt header with 2pt over it). In the earlier design (see below: macOS 15 and before, or a build linked against an earlier SDK) the toolbar's automatic style centres them at 19pt, so `insetLights` makes the toolbar unified before the window first appears and on a window lightweight mode made again, which puts them at 26pt and 7pt further right (#10714, u-00a0); in the design of macOS 26 the automatic style puts them at 26pt already. In the design of macOS 26 a window with a toolbar has larger corners than one with a plain title bar, so `insetLights` ([`titlebar_darwin.go`](../../internal/gui/titlebar_darwin.go)) takes the toolbar off, and `MagpieLights` keeps the lights and the title bar's height where the toolbar had them: after a resize, a new title, light or dark, more contrast or less transparency, and leaving full screen. A sheet, such as the folder chooser, still begins below the title bar. A first press while another app is in front still moves the window from anywhere in that title bar (`firstPress`), as AppKit moved it with the toolbar; AppKit itself now does so only in a plain title bar's top 32pt. AppKit gives a program that design from macOS 26 when the program is linked against the macOS 26 SDK or a later one and its Info.plist doesn't ask for the earlier design (`UIDesignRequiresCompatibility`); `designOf26` reads each at run time, as the SDK depends on the toolchain that built magpie. The toolbar stays where it doesn't change the corners: in the earlier design, and on macOS 27, which gives a window with a toolbar a plain title bar's 16pt corners (`toolbarRounder` holds the window's radius against a window of its style with no toolbar, never shown); with the lights on the right (a right-to-left language), or when the title bar isn't laid out as expected; this is decided once, when the window is set up. A toolbar that stays has no menu: a right-click on the title bar offered *Icon and Text*, *Icon Only* and *Text Only* for it (AlanWang1027713 on X), so `quietToolbar` turns off `allowsDisplayModeCustomization` on macOS 15 and later and AppKit's own `_setWantsToolbarContextMenu:` before that, each looked up at run time; `TestMainWindowCorners` and `TestMainWindowRightToLeft` check the menu a right-click by the lights gets from the window frame. The Mac's titled windows, the main window and a Remote magpie's, are opaque (`solidFrame`, called by `plainTitlebar` and `OpenRemote`), their background the page's `--bg` in light and dark: Wails makes every window see-through, and the window server frames a see-through window and its shadow by its rectangle, so picked from Stage Manager's strip the window showed a square frame behind its rounded corners (aetroxxx on Discord, macOS 27). The tray panel stays see-through for its frosted backdrop; its own layer rounds it (`TestMainWindowCorners` checks the main window is opaque). In full screen the title bar is AppKit's own. On Windows the main window is frameless (`mainFrameless` in [`mainwindow.go`](../../internal/gui/mainwindow.go)), so a wallpaper or the page's colour runs to its top instead of stopping under a separate strip (258a14 on X). Wails keeps the frame's styles, so it still has its shadow and Windows 11's rounded corners, and snaps with Win+arrows and by dragging to a screen's edge. Wails' frameless window has no frame left to resize from, only a band 4px wide inside the page, and the page's scrollbar covers it on the right (Puremilk_chun on X), so the main window keeps Windows' own resize border on its left, right and bottom, outside the page as on a framed window (`mainFrameCalc` in [`mainframe_windows.go`](../../internal/gui/mainframe_windows.go), asked first by `appWndProc`; `keepResizeFrame` names the window once Wails' runtime is ready; `TestMainWindowKeepsResizeBorder`). Its top is still the page's, resized by Wails' band; maximised or in full screen Wails sizes it as before. The page draws the caption buttons at the header's right (`#wincap`, shown by app.css under `html.win` from `layout.js` in the window and not on the web, run by `wincap.js`, which app.js imports in that window alone, Segoe Fluent Icons' glyphs, Close red on hover); they minimise, maximise or restore, and close (hide; the tray stays), and stay over a dialog's scrim (`wincap.js` undoes the `inert` that `modalBackground` sets on them). The header's own tools sit left of them. A double click on anything that drags the window maximises or restores it. The app tells the page whether the window is maximised (`captionJS`, on Wails' runtime ready and on a resize that changes it), which swaps maximise for restore and keeps Wails' resize edges inside the page off while maximised, so the top-right pixel is Close's (`TestCaptionKeepsEdgesOffWhileMaximised`, `win-caption.test.cjs`). Windows 11's snap layouts flyout over maximise isn't shown: it needs Wails' composition hosting (`--wails-non-client-region`), which forwards input by `SendMouseInput` only. The panel keeps its own window as before.
8. On the Mac, Settings › Show in Dock puts magpie in the Dock never (`DockNever`), while the window is open (the default; `DockWindow` records it chosen, for an older magpie that took none for never) or always (`Dock`, which wins). The default was never until ShouguangCao on X found the open window out of Command-Tab, so going back to it to paste a key copied elsewhere took the menu bar; a new install (no settings.json) reads With window, and Hide is a choice of its own (`inDock`, `dockChoice` in app.js, `TestDockFollowsWindowByDefault`, `dock-choice.test.cjs`). A file written before that has no `dockSettled`, and stored Hide as nothing, so a user who chose Hide can't be told from one who never chose: such a file with no Dock choice reads as Hide, and the first save writes it so with `dockSettled` (`settleDock`, `TestOlderSettingsKeepHide`, `TestNewInstallFollowsWindow`). A file nobody can read reads the same way. The page never sends `dockSettled`; the save keeps the file's (`TestSettingsSaveKeepsDockReading`). It is this computer's own, as the Dock choice is (`KeepOwn`). A full-screen window joins it whatever the setting (`inDock`, `dockOnFullscreen`). `openMain` joins before it shows the window (`setDock` runs on the main thread at once). An app activated out of the Dock (the quick panel's focus) that then joins it stays last in Command-Tab's order though it is in front, so joining to the front activates magpie by way of the Dock (`dockStep`, `activateAgain`; #1381, `TestDockStep`, `TestDockJoinLeadsCommandTab`). It does so without asking NSApp whether magpie is active: the Mac makes it the front app at once, and NSApp says so only once the main thread has taken that in, after the join on a busy Mac (#1651).
9. Settings › General › Quick panel shortcut binds a key combination that opens the tray's panel from any app (ben hanks on Discord); none is set by default. The page records the keys and posts them to `POST /api/settings/panel-shortcut`, which checks them (`panelShortcut`: a letter, digit, Space or F1–F20 with Ctrl, Alt/Option or Cmd/Super, or an F key alone, written as Wails' accelerator), has the running app bind them (`onPanelShortcut`, `bindPanelKey` through Wails' `GlobalShortcut`: Carbon's hot keys on the Mac, `RegisterHotKey` on Windows, `XGrabKey` on X11) and saves them only once bound. One the system refuses (on Windows and X11, another app holding it) is not saved and the old one stays bound; one saved but refused as magpie starts is retried after a handed-over magpie exits and else said in the row (`panelKeysJSON.Taken`). A pressed shortcut toggles the panel as a tray click does (`togglePanel`). The Mac's Carbon hot keys don't refuse a combination another app registered too, so there both are taken and magpie can't tell the user. The shortcut is per computer (`KeepOwn`), and the Mac's old process lets go of it as it hands over (`leaveMenuBar`). On Wayland no app may grab keys itself, so the field is off and the row says the command to bind in the desktop's own keyboard settings (`magpie panel`); Wails' GlobalShortcuts portal is not used, since the compositor decides its keys and Hyprland binds none unless configured. From there a not-connected Claude Code's or Codex's opened row switches its account (shuizhuyu on X, [Switch accounts only](providers-accounts.md)).
10. A click on the tray icon opens the quick panel, or the main window when Settings › General › Click the tray icon to says so. On the Mac the item takes its left clicks itself (`trayOwnClicks`, `mpOwnClicks`: a local monitor that sends the action and drops the mouse-down) from the moment the tray is made, not when the panel is: the panel is made the first time it is opened (`panelOnFirstOpen`), and that first click after each start, going through the button's own mouse-down tracking, showed the panel and hid it again (Refeccd on Discord, `TestTrayOwnsClicksBeforeThePanel`). Once the panel has been opened on that computer (`usedPanel` writes `panel-opened` beside the settings), it is made, hidden, 3 s after magpie is ready instead, while the icon opens the panel and lightweight mode is off (`panelAhead`, `makePanelAhead`): made by the click, it came up blank while its 8 MB of scripts and first state loaded, on the first click after every start and so every update (FakeshadowzZ on X, `TestPanelMadeAhead`). A panel lightweight mode let go still loads its page when it is opened again. A right click opens the tray menu, as Wails does by default, but on the Mac magpie decides it itself (`OnRightClick`, `traySecondary` in [`traysecondary_darwin.go`](../../internal/gui/traysecondary_darwin.go)): on macOS 27 a left click reaches the item's action with no event of its own, and Wails took it for a right one, opening the menu, while the app's last event was a right mouse-down, however old. A click counts as right only when the right button is held or the right mouse-down is under a second old; otherwise it is the left click's panel. Each is logged (`tray: right click, the menu (…)` or `tray: a click Wails took for a right one is a left one, the panel (…)`) with the event's type, its age and the buttons held (yingxianyu on X: every click showed the menu; `TestTrayStaleRightClickIsLeft`). The panel opens the main window from one control, on its edge nearest the tray (isaac_bai on Discord): hung below its icon (the Mac's menu bar, a taskbar or bar at the top) it is the header's icon (`#open`, named "Open the main window"); standing above it (Windows' taskbar at the bottom, a bottom panel on Linux) it is the foot's "Open the main window" left of Quit (`#openMain`), and the header has no icon. The two are never shown together (yogurt36 on Discord). Once `togglePanelNow` has placed and shown the panel, `tellPanelSide` reads the panel's bounds and its screen's and sends `magpiePanelOpenAt("foot")` when the panel is nearer the screen's bottom, `"head"` otherwise (`panelOpenAt`; the Mac is always `head`). Under Wayland a window can't read where the compositor put it, and until the app says, layout.js sets `body[data-open-at]` by the system: `foot` on Windows, `head` elsewhere ([`panelside.go`](../../internal/gui/panelside.go), `TestPanelOpensTheWindowFromTheEdgeNearestTheTray`, `panel-open-once.test.cjs`). On Windows a double-click on the icon opens the main window too (isaac_bai on Discord): Wails passes the icon's `WM_LBUTTONDBLCLK` on as `OnDoubleClick`, the panel its first click opened is hidden by `openMain`, and the `WM_LBUTTONUP` that ends the double-click is swallowed once (`trayDouble`, within `trayDoubleRelease`) so it does not open the panel over the window. The Mac's status item calls its action on each mouse-down with no click count, and Linux's StatusNotifierItem has only `Activate`, so there a double-click is two clicks and is left as such (`trayDoubleClicks`, `TestTrayDoubleClickOpensTheWindowOnWindowsOnly`, `TestTrayDoubleClickReleaseSwallowedOnce`; [`traydouble.go`](../../internal/gui/traydouble.go)). An input method draws its candidates over the panel, which is above a floating window, because `sayInputLevel` has the page say its window's level when macOS asks (`WKWebView` has no answer of its own, #11305; `TestPanelJoinsFullScreenSpaces`).

## Constraints and failure behavior

### Appearance reads

`lookPaint` in [`appearance.js`](../../internal/gui/assets/appearance.js)
versions its stylesheet reads. Only the latest call may replace `lookCSS`,
update the app's marks or tint the panel; an older response arriving later
is discarded (#8673, `appearance-look.test.cjs`).

### Download source field keeps its row in place

`renderUpdateMirror` in [`updatesource.js`](../../internal/gui/assets/updatesource.js)
marks its value `data-unrolls`, so the click hold keeps the Download
source row in place when Use a mirror, Change or Cancel draws its value
again. The value is centred in the row and moves inside it as the field
opens, so holding the value itself scrolled a Settings page that was
already scrolled (#6739; `update-mirror.test.cjs`).

### Busy models last keeps its strip in place

`renderBusyLoad` in [`gateway/settings.js`](../../internal/gui/assets/plugins/gateway/settings.js)
marks Off `data-unrolls`: the strip's thumb stands next to it, outlives the
redraw and can go up a line to it, and the page went along with it. Its
field takes the keys only after it is laid out (`focusBusyField`): WebKit
brings a field not laid out yet that stands over the view's edge to the
middle, in spite of `preventScroll`.

### Styles kept of pages shown before

Every page stays in the document and is shown by its `hidden` attribute.
WebKit works out each element's style again when a page is shown, keeps the
result (about one a shown element), and lets none of it go until a style
sheet changes: 1 to 2 MB a switch, for as long as the window lives.
`letStylesGo` (app.js) puts a rule nothing matches in a sheet of its own and
takes it out, about 13 ms of work, when the page has rested for two seconds
after eight or more switches (`show` counts them). Animations and transitions
go on through it. Adding a rule or an empty sheet alone lets nothing go. A
window going out of sight needs none of this: the `magpie-out-of-sight` class
on the root lets most of it go already.

### Windows' browser process ending

On Windows every window of magpie's (main, panel, remote, artifact) is
served by WebView2's one browser process. When that ends, each window's
webview is closed for good, and Wails takes an error from a call to one as
fatal: it ends magpie. `browserEnded`
([`webviewremake_app.go`](../../internal/gui/webviewremake_app.go)) lets all
the windows go together on the first word of it, waits for the old process
to leave the profile folder, and makes again the ones that were open. No
window is made meanwhile (`host.browserDown`); one that is asked for is kept
and opened after. A second end within `mendGap` (30s) waits out the gap, or
until a window is asked for. A page whose own renderer went is loaded again
in place, and one held back by the gap is loaded when it is over
(`reloadPlan`), up to `mendTries` in a row (#10776;
`TestBrowserEndedLetsEveryWindowGoOnce`, `TestReloadPlan`, and
`TestWebViewComesBackFromEachProcessEnd` with real windows).

### What the tray panel's page leaves for later

The panel is a page of its own (`/?mode=panel`), in a web process of its
own, and `index.html` names the scripts and stylesheets of every page.
`panelPage` ([`panel_page.go`](../../internal/gui/panel_page.go)) serves the
panel the same document with the parts only the window's pages need
(`windowScripts`, `windowStyles`) named but not read: a script as
`type="late"`, a stylesheet as `rel="late"`. A disabled stylesheet wouldn't
do, for Chromium reads it ahead all the same. The window's page leaves out
parts of its own (below), and the two have an ETag each.
[`panelparts.js`](../../internal/gui/assets/panelparts.js), which only the
panel's page has, right after `app.js`, reads them when they are wanted,
each once and in its place, with what
[`lateparts.js`](../../internal/gui/assets/lateparts.js) gives both pages:

- the Routing page's script and styles as the pointer comes over the
  Routing tab, or as the tab opens, by a key or because it was the one left
  open;
- what Routing shares with other pages (`routing/shared.css`) alone for the
  strip of what the groups saved (`panelStyle`, asked by `saved.js`);
- all of them, in the page's order, before a page of the window's opens in
  the panel (`show`), as the Library does for an agent's Add environment
  variable.

The tab is empty until the script has drawn it, so the panel holds its
height (`fit`) till the tab shows its answers, 300 ms after the script at
most, and then glides once, as it did.

One that fails to come says so and is asked for again the next time. So a
script that the panel's tabs, menus or dialogs call at the start stays out
of the two lists. What such code used of a listed file was moved to one that
is kept: `agentEnvActs` and `libWay` to `library/panelart.js`, `codexHeld` to
`usage/page.js`, a masked name's `.pii` to `app.css`. A script listed must
run after `start.js` as well as before it; `slots.add` mounts a page that
comes after the start. `panel_page_test.go` holds the lists to the document
and fails when a script that is kept calls a function of one that isn't,
and `panel-page-parts.test.cjs` compares the panel with one that had
everything from the start, in both engines.

### The page's scripts, words and styles in ASCII

WebKit keeps the source of each script and stylesheet for as long as a page is
open: the bytes as they came, and beside them a second copy at two bytes a
character when a single character is above U+00FF. So a release's scripts and
the page's own stylesheets are packed in ASCII and without comments
(`internal/jsascii`, `internal/jsslim`, `internal/cssslim`, run by
`build/assetpack`), and `wordsOf` in [`onelang.go`](../../internal/gui/onelang.go)
gives the words of the page's one language in ASCII as it serves them. A
Chinese character is six bytes then, and still less than its three bytes and
two more beside them, with every quote, name and space of the file doubled too.
A build that isn't a release (`make build`, the tests) serves the scripts and
stylesheets as they are in the tree.

### What the window's page leaves for later

The Library's and Routing's scripts are the two largest a page of the window
has (2 MB between them), and a window that shows neither ran both. A third
of the page's styles (390 KB) are those of single pages, too: the Library's,
Routing's, Sessions', Masking's and Skydive's. `mainPage` serves the window
the document with `pageScripts` named as `type="late"` and `pageStyles` as
`rel="late"`, and
[`windowparts.js`](../../internal/gui/assets/windowparts.js), where the last
of the scripts was, stands in for their pages:

- `magpie.later(plugin, part)` ([plugin runtime](plugin-runtime.md)) puts an
  empty page where each goes, in the sidebar's order, with its title and the
  tabs it has (`libTabs`, from what the Library kept of them last time). The
  button that hides the accounts is one of three `app.js` keeps alike from
  its start on, so Routing's is there from the start too and is put into the
  page once that is drawn;
- `show` reads a page's stylesheet and script before it opens it, and the
  page before stays up till both are here, so no page is drawn without its
  styles. The pointer coming down on a page's name in the sidebar has them on
  their way. The last page asked for is the one shown, and a part that didn't
  come is said in the status line and asked for again the next time;
- a window that opens on one of these pages (`view`, `magpie.lastView`, a
  shared group's or library's link) has the script written into the page in
  its place, before `app.js`, as if it had never been late, and its
  stylesheet asked for at once;
- what other pages ask of Routing's script (`openRoute`, `newGroupWith`,
  `routingOpenGroup`, `routingGroupsFor`, `routingAddMember`) and the
  settings search's groups (`routingRead`) read it first.

So nothing reads `/api/gateway/groups`, the last requests' traces or the
Library's twenty-second poll before something that shows them was opened. What
a kept script calls of Routing's stays in `routing/names.js` (`kindName`,
`purposeOf`, `routedWhy`, `routeOf`).

A stylesheet in `pageStyles` has only what its own page wears. A rule for
something that another page, a sheet or a setting draws as well goes into the
plugin's other sheet, which the window has from the start: `routing/shared.css`
(the saved groups, a condition's row, the model patterns), `library/shared.css`
(what the skill check found, a skill's tag) and `redact/settings.css`
(Settings' part of masking). A late sheet is put where its link stands, so the
order of the rules is the document's whenever it comes. Until it is here it is
for no medium (`media="not all"`): while a stylesheet that applies is on its
way, WebKit answers `getComputedStyle` with the styles from before it was asked
for, and a script that measures the page (the phone's tab bar) lays it out
wrong. `panel_page_test.go` holds these lists too, and
`window-page-parts.test.cjs` compares each page with a window's that had
everything from the start.

While a page's files are read, `view` in app.js still names the page before it
and `window.comingView` the one on its way. What goes off a page that is gone
(gateway mode, a built-in switched off) calls `leaveGone()`, which judges the
one on its way: judged by `view` alone, a reload of Sessions in gateway mode
landed on Providers.

### The window asked for a page while it is up

The panel's Settings and Manage accounts, Add a provider, a tray card and
a link open the main window at a page (`ShowMain`, `openMain` in
[`lightweight.go`](../../internal/gui/lightweight.go)). A window whose page
has come is never loaded again at that address: `openMain` runs `goJS` in
it, which calls the page's `magpieGo` in
[`app.js`](../../internal/gui/assets/app.js). A window still loading, or
one made now, takes the address as before (`SetURL`). The reload lost a
sheet half filled in while the user signed in in the browser, the page
back at its start (gpt666666 on X, v0.1.6299: the window had gone behind
the browser and came back through the panel).

`magpieGo` leaves the page as it is when the page asked for is the one
shown (`view`, no other parameter but the theme): an open sheet or editor,
what was typed in it and a sign-in under way stay. Another page, or one
with parameters, is loaded at the address, after `confirmDiscard` when
typed input would go (`leaveDirty`, the beforeunload guard's own test, or
`modalFormDirty` for a sheet other than a provider's editor, which is
drawn again as its reads come and answers to `providerDirty`) or a sign-in is under way (`signing` in any
state but failed or imported); Cancel keeps all of it. Nothing of it is
written anywhere: a quit, a crash or lightweight mode letting a closed
window go still loses it. Guarded by `TestMainGoesThroughPage` and
`main-go-keeps.test.cjs` (every language, Chromium and WebKit).

The panel's own name fields keep what is typed while it is away. The
panel hides on a click elsewhere (`HideOnFocusLost`), which blurs the
field in focus, and shown again it reads the state afresh (`loadBack`),
which draws the profiles anew (`renderProfiles` in
[`app.js`](../../internal/gui/assets/app.js)). "＋ Save current"'s name
field (`profSave` in
[`profilesave.js`](../../internal/gui/assets/profilesave.js)) and a
profile's Rename (`profRename` in
[`profilerename.js`](../../internal/gui/assets/profilerename.js)) close
on a blur only while the page still has focus (`document.hasFocus`), so a
click in the page closes them and a click in another app doesn't. A
fresh read leaves the save field, and draws the rename field again with
what was typed (`profRenameKeep`); a save closes the save field
(`profileAction`). The
window's do the same when it loses focus. Guarded by
`profile-name-kept.test.cjs` (gpt666666 on X).

### First opening of an agent's Details

In the main window, `expandLink` in
[`app.js`](../../internal/gui/assets/app.js) reads an agent's own settings
and loads every script that draws a row of it (`agentrows.js`, which imports
them all: a script that came after the measure put its row, the Context
window's say, under a slide already sized without it) before drawing and
measuring its opened row. Codex's background compaction is a row of Settings
that Details borrows, so its first draw (`drawCodexAsync`, kept by name in
`modWait`) is waited for too. An agent's settings sheet waits for the same.
While these are loading, Details shows Loading and is disabled.
A failed read keeps the row closed, reports the error and allows retry.
A later agent click or leaving Agents supersedes the pending opening.
Once prepared, the row slides to its full height; reduced motion opens it
at once. Later openings reuse the settings and controls already loaded.
A script that adds a row to Details goes in `agentrows.js`.
`agent-details-ready.test.cjs` holds each response and each script and checks
the final animation frame against the natural height in both engines and five
languages.

### Room for the agent's model list

`openAgentModels` in [`app.js`](../../internal/gui/assets/app.js) measures
the list with its current switches and provider rail. When neither side of
Pick fits the controls and about five rows, the list can span the button
within the window, below its title bar. `agent-models-only-picked.test.cjs`
checks both widths with the extra switch visible (#10185).

### Why an agent's model list is missing a provider

`GET /api/agent-models/{id}` also lists providers switched off or used only
for Usage in `left`, with `reason` set to `off` or `usage`. `agentLeftOut`
reads those flags without fetching their models. The list links to each
provider's editor. At the top of All, `disabledRules` counts the rules in
Settings › Models, since a wildcard can cover several models. A row excluded
by `magpie visible` carries *Outside scope* until a pick widens that scope
(`#10181`, `TestAgentModelsExplainMissingProviders`, `agent-models-left.test.cjs`,
`desktop-model-kept.test.cjs`).

### Allowance card refreshes

A card refresh applies only the requested account from the API's full
card list. A whole-page read begun before that refresh completed keeps
the newer card when its older response arrives; other cards still update,
and a later whole-page read can replace or remove the card. This also
keeps two different card refreshes from undoing each other's results.
If a refresh first supplies the account's name, its provider's cards are
replaced while newer card refreshes and other providers stay. The replaced
keys are protected too: an older whole-page response cannot restore an
unnamed card or erase its newly named replacement. Only a completed
whole-page read retires the ordering markers it no longer needs.
A remote magpie's summary can likewise become its namespaced child cards;
refreshing it preserves local providers and other remote magpies.
`keepRefreshedQuotas` and `quotaRefresh` in
[`app.js`](../../internal/gui/assets/app.js) own this publication order;
`quota-refresh-order.test.cjs` covers held responses and failures, and
`usage-card-refresh.test.cjs` checks the real button in both browser
engines and all five languages. A cached `readDeferred` card says no
refresh was requested this time; a failed read retains its failure notice.
The tray panel's Allowances cards use the same `quotaRefresh`, at the
start of the line under the account (the reset deadline, the error, or a
balance's name), opened as the card is hovered or the button is focused.
That line names the deadline ("Resets 14:26"), so no bare `↻` stands for
it; `renderPanelQuota` puts the focus back on the button after the redraw.
`panel-quota-refresh.test.cjs` covers it in both engines, all five
languages, at 440 and 360px.
The Codex account's reset and credit controls share compact switches:
28×16px tracks, 12×12px thumbs and a 2px inset in either state
(`app.css`'s `.lib-switch` rules for `auto-reset`, `use-credits`,
`credits-first` and `credits-last`). This holds on Usage, in the account's
Providers menu and in the tray panel; `codex-credits-first.test.cjs`
measures each rendered switch before and after settings writes (#5144).
`panelQuotaCard` keeps up to five allowance rings beside the account name;
with a sixth, the rings go under the lines and wrap inside the card
(`.pq-card:has(> .pq-rings > .pq-ring:nth-child(6))` in `app.css`, #6674;
an engine without `:has()` keeps them beside the name).
`panel-rings-wrap.test.cjs` covers 5, 6 and 13 rings in both engines, all
five languages, at 440 and 360px.
The tab's foot has a Minimal pill, off by default and kept in
`magpie.panelCompact` on this computer. Like the rings' Used/Left, the
pill names the way the cards are drawn now (Detailed or Minimal) and its
tip says what a click does; it has no `aria-pressed` and no pressed look. On, each account is a card
with its name, the same `quotaRefresh` right after it, and one line per
window: the window's name and span ("Opus · 7d", a pool's "Gemini · 5h",
each model of a family on its own line; the span is read from the name
as reported, before it is translated, so "gpt-5.6-sol · Daily", "· 1d"
and "· 1 day" are each "gpt-5.6-sol · 1d"; every view names a window
through `winName`, whose `winWord` (beside `t` in i18n.js) takes a word
with a window's sense of its own from the "window: " keys, "Daily" being 每日 there and not
the update channel's 每日版, and says "{model} tokens (est.)" for any model's id, as the
tray's `trayWindowName` does), while a window with
no share says its text through `quotaWord` beside it ("¥268.36 used" as
"{n} used"), a meter with the elapsed-time
tick (`elapsedMark`) and a plugin window's `marker` line
(`markerMark`, #9314), the share as Used or Left, and the reset
(`resetClock` · `untilText`). A window at 0 used tells its reset too, as
the full card's rings, Usage and the menu bar do, unless it isn't started
(`idle`: its reset within ten minutes of a whole `period` after the
card's `readAt`, as ChatGPT reports a window before its first request,
the reset moving on with every read; `idle` in `codex_warmup.go`). The meters of a card share one grid column.
Rings, the cycle spark, pace, Codex's reset and credit controls and the
card's actions stay in the full card only. The cards are
[`panelcompact.js`](../../internal/gui/assets/panelcompact.js)'s
`panelCard`, which `renderPanelQuota` loads before it draws the tab and
which falls back to `panelQuotaCard` if the file fails to load. Usage ›
Allowances in the window has its own cards and table and doesn't follow
it. `panel-quota-compact.test.cjs` covers it in both engines, all five
languages, at 440 and 360px (Axel Burks on Discord).
Redrawing the cards preserves their refresh controls and any running turn.
A read of every card (`loadQuotas`) draws the cards again in one go, as
their reset countdowns need, but keeps each card's logo node
(`keepIcons` in `renderQuotas`): a logo made afresh blinks out while its
picture loads. While such a read is on its way for longer than 200 ms,
`#subscriptionUsage` is `.reading` and each card's refresh turns
(`quotaReading` in `plugins/usage/page.js`), after a refresh the user
pressed till the last account is in (`quotasIn`). The Overview's skeleton
(`renderUsageLoading`) is put up only for a first read or another period
or zone (`usageFor`); its tab pressed again while it shows that read reads
quietly (`refreshUsage`), so no card leaves and the scroll stays put, and
the refresh beside the period turns while it reads. Its lists keep their
logos too. See `usage-quiet-refresh.test.cjs` (jiabubu on Discord).

The allowances last read are kept in the page's storage
(`magpie.panelQuotas`, `quotasKeep` in app.js) and drawn at once when the
page is made anew, each card's refresh turning until the read lands
(`quotasKept`). The tray panel did this first (#3160); the window does too,
because Lightweight mode lets its page go when it closes, and opened again
it stood on skeletons until every vendor had answered (煮酒 on Discord). The
window draws the kept cards only once a state, the last one included, says
which are hidden. A browser's tab (`magpie web`) keeps none: the cards name
accounts, and its storage isn't magpie's. See `panel-quota-kept.test.cjs`
and `window-quota-kept.test.cjs`.
The reply updates the reading immediately; the icon then finishes its
current full turn before stopping (no rotation under reduced motion).
A manual refresh whose HTTP reply succeeds but whose requested card has
an error reports that error through the status line too (#4817), including
when the card already showed it. Errors on other cards in the reply do
not become the requested account's error. An unnamed provider or remote
summary that gains named cards reports only failures accepted from that
reply; an older error replaced by a newer reading is not reported again.
Claude Code's first-run screens are gone through by the helper itself
(claude-subscription-bridge.md); one it can't get past ends the read, and
that is said on the editor row, Usage card, tray card and refresh notice:
finish Claude Code's first-run setup, then refresh; `magpie claude-code`
names the executable, including a build magpie downloaded. The original
error stays in the card's tooltip, and the read never falls back to `-p`.
`claude-quota-onboarding.test.cjs` presses the active account's button in
both engines and all five languages, with an account error in a successful
HTTP reply, then a successful read after setup and an unrelated card error.

### A Remote magpie's allowances

A Remote magpie's cards (`from` set, `<remote>/<card>` ids) are kept
apart from this computer's (huige545 on X). On Usage, `remoteGroups` in
[`plugins/usage/page.js`](../../internal/gui/assets/plugins/usage/page.js)
puts a remote's cards of several providers on one card named for that
computer, each provider a box there as a bound one is (`drawBound`),
named without the computer (`fromName`: "Codex", not "Codex · Office").
Its heading spans the card, and its boxes stand side by side, as many
columns as fit at 260px and no more than it has providers, one column on
a narrow card (`.subscription-remote` in app.css; Emin on Discord: on a
wide window one card stood its four providers in one tall column).
Each box's logo moves it among that remote's providers only, by drag or
Alt+arrows, as a card's does (`remoteUsageHandle`, `dragCards` with
`remoteUsageLayout`, a grid row as tall as its tallest box), its grip
4px inside the box's border. `moveRemoteUsage` saves the cards on the
page, then the remote's providers, then what the order named that isn't
shown, so the remote's card keeps its place; a failed save puts the
order back. `byUsageOrder` puts a remote's card at the earlier of its
own place and its computer's card's, and on that card in the
providers' own order: either order holds when the other is changed, a
card left alone (one provider) or arranged in the tray moves as it
did, and the tray's Usage tab follows the providers' order.
The card has no figures, spend row or "Show on its own" of its own, and
sits where its first card was; dragged, it is saved by the remote's id.
A remote with one provider's cards keeps that card ("Codex · Office"),
and a remote that couldn't be read keeps its own card saying why. A card the user merged
into another, or merged others into, stays as they put it. In the tray
panel's Allowances tab, `panelPageCut` orders this computer's cards
first, then unread remotes' own cards, then each read remote's, and
`panelFrom` puts a remote's groups and balances in a `.pq-remote`
section under the computer's name and a hairline; a balance run never
joins two computers. The arranging lists the rows in the same order.
`usage-remote-group.test.cjs` covers both, in both engines and all five
languages, at 1600/1000/420px and 440/360px, with the gaps to the cards beside.
A remote's card alone is resized between 1600, 1000, 420 and 360px,
open and folded, for its columns, heading, gaps and grips; its
providers are dragged across columns and rows through a quota read,
moved by keyboard, cancelled with Escape, saved through a reload, put
back on a failed save, and arranged beside the card's own move.
A remote whose routing group the user ticked, on a magpie there too old
to tell the group's providers, has a `<remote>/~groups` card in its
group: `fromName` names it *Routing groups*, and its reason is
translated with the other remote errors in app.js
(`usage-remote-groups-untold.test.cjs`, both engines, every language,
1000/420px).

### A low cache hit rate

On Usage, a row of the Models or Accounts list whose cache read back
under half of its prompt (`cache_read` over `cachePrompt`), over five
calls or more, draws its "hit rate" red (`lowHit` in
[`plugins/usage/page.js`](../../internal/gui/assets/plugins/usage/page.js),
`.us-hit-low`; KaCli on Discord). A cache that works reads most of an
agent's prompt back; fewer calls are a conversation's first turns, which
only write it. A decision model's row (`decidesModel`, a decide-only
provider's), System One's short asks, is left out, and so are Agents,
Projects and the rest, whose rows mix providers. A row with no cache
read shows no rate, as before. `usage-cache-low.test.cjs` (both engines,
every language, 360px and 1100px).

### Streamed output speed

Usage rows and aggregates use `Record.Decode` and `DecodeOf` in
[`internal/usage/usage.go`](../../internal/usage/usage.go). Routing uses
`decodeOf` in [`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js); Usage
rows use `ledDecode` in [`plugins/usage/page.js`](../../internal/gui/assets/plugins/usage/page.js).

A reply's speed counts all its output tokens as the vendor's usage counts
them, reasoning and tool-call arguments included (Archivemylife on X), from
its first output of any kind to its end: the earlier of its first content
(`TTFT`) and its first sign of reasoning (`FirstReasoning`). That sign is
`firstToken.reasoningMs` in [`ttft.go`](../../internal/gateway/ttft.go), in
every protocol: a Responses reasoning item's start, whose `encrypted_content`
seals it only when nothing of its reasoning follows the start (`started`; a
translated reply trusts none of it, as below); an
Anthropic thinking or redacted-thinking block's start; sealed thinking that
came whole; or reasoning deltas spread over 100 ms or more (deltas that came
at once are a buffered burst and tell none). A summary is no sign
(`summaryPart`: a Responses reasoning summary's words, a Gemini thought, or
one translated from another protocol, `summarized`), as it is written after
some of the reasoning it sums up
(#1463). When the stream didn't show the reasoning being written, the
gateway records `FirstReasoning` as the time the request went to the
vendor (netTrace's last write, `firstToken.reasonedFrom`), the earliest the
reasoning could have begun, so all its output counts over the whole wait
(Anotiaww on X: counted from the first visible event, a hidden-reasoning
model read many times its pace, and its replies with no sign and no text,
over half of them, told none). That is `unseenReasoning`: reasoning the
vendor counted with no sign of when (none streamed, a summary, deltas that
came at once), sealed thinking that came whole (or an item's start that then
showed nothing of its reasoning), or deltas with no thinking
block or reasoning item begun before them that showed under one byte per
counted reasoning token (a summary passed on as plain reasoning, as the
agy-cli plugin's Gemini thoughts are; raw reasoning is about 3). In a
translated reply (`streamTranslated`) the client's thinking block or
reasoning item is the translator's, so only what the upstream sent tells:
its marks aren't trusted, and sealed thinking counts as first when the
upstream sent it first. The fix is gateway-only, so the usage row cache
keeps its key: records made before it have no such `FirstReasoning`, and
`DecodeOf` still counts them by the old rule, only their answer, its output
less the reasoning, from their first text, and none with no text.
The burst and held-content checks judge the answer's part: from its first
text when it reasoned, else from its first token.
These are receive-side timing checks, not access to the vendor's generation
clock: a relay that releases a buffered reply evenly can still look paced.

`Record.FirstReasoning` (`first_reasoning_ms`) and the corresponding
`Call`, `Route` and `Try` field (`firstReasoning`) record this evidence with
the same origin as their duration. Historical records have no evidence and
keep their previous speed. Request-page caches and compressed snapshots
preserve the optional field; the packed row keeps `ReasoningHidden` in
its own `Flags` bit (`rowReasoningHidden`), apart from pricing's
`swapKnown`, which every priced row carries. `ReasoningHidden` (`reasoning_hidden` in the
ledger, `reasoningHidden` in traces) suppresses a no-text speed even when
redacted/encrypted thinking has no reported reasoning-token count. A
Responses summary is marked this way on its own-login path too, and after
an endpoint fallback, where the try's protocol still names the first
endpoint, by the upstream that answered (`summaryUpstream` in
[`continuation.go`](../../internal/gateway/continuation.go)). Optional
OTel attributes carry the evidence without response text. The existing burst and held-content limits in
`DecodeOf` still apply, and hidden reasoning does not enter average speed.

A group's speed (`Totals.Speed`) and floor (`Totals.Floor`) are the median
of its replies' own, each as its row tells it, not their summed tokens over
their summed time: a few replies held for minutes before their first token,
by a rate limit or a sleeping computer, filled the summed time, and a
ranking row read ≥31 tok/s where its rows read ≥80-105 (FallMonkey on X).
`Totals.Rates` ([`speed_rank.go`](../../internal/usage/speed_rank.go))
counts them in the speed ranking's 2% bins, `rates.s` and `rates.f` in
JSON; a group of one reply tells that reply's own figure. Rates are shared
between copies of a sum and never changed in place: adding makes new ones.
A chart's parts don't send them; `settle` puts each part's median in
`Part.TPS` (`tps`). The page's `ledSpeed` and `ledFloor` in `app.js` take
the same median (`ledHistMedian`), and the Usage tab's folded Other row adds
the histograms up (`ledRatesPlus`). The Requests ranking has no Other row:
every provider, model or agent is a row of its own, and those past the
chart's 7 colours (`LED_SHOWN`) keep the chart's grey Other as their swatch
(`drawLedRank`, connor_yang on Discord; `usage-rank-flat.test.cjs`). Hovered,
such a row draws its own share over the grey, in the columns and the lines
alike, and the rest of Other fades with the others (`emphasize` in
`drawLedColumns`, `ledLines`; shangyuan0818 on Discord). The
sums (`DecodeOut` over `DecodeMs`) stay for a
magpie before rates. `TestGroupSpeedIsTheMedianOfItsReplies` has the
reporter's shape. The Routing page's session "Avg. speed" stays summed
tokens over summed time, as its tooltip says, beside the same over each
request's whole time, for comparing with tools that time a request whole;
its window already leaves out the wait for the first token.

The Requests tab's trend has a First token metric beside Speed (GoForceX
on X; `ttft` in `LED_TREND`, [`plugins/usage/page.js`](../../internal/gui/assets/plugins/usage/page.js)).
A wait, like a speed, is a mean and doesn't add up (`ledMean` in `app.js`):
each point's own wait (`ledTTFT`, its `ttft_ms` over its `timed`) is the
track, each model or provider told apart a mark on it or a line of its own,
and the ranking gives no share. The axis, tooltip and ranking say it as
`ledTook` does (`usage-ttft-chart.test.cjs`).

A streamed request's duration (`Millis`, which ends every speed window)
ends when its last try's reply ended, not when `serve` returns: what the
gateway writes down after an answer (`answered`'s sticks, the provider's
last answer in `NoteServed`) goes to disk, and on a busy disk took
seconds, which made a paced reply read as held back and tell no speed
(#1939, `TestSpeedEndsWithTheReply`). A decision group's row is timed the
same way.

`TestVisibleReasoningSpeed`, `TestReasoningSpeedEvidence`,
`TestReasoningSpeedThroughGateway`, `TestMixedRedactedReasoning`,
`TestHiddenReasoningThroughTranslation`, `TestSlowReleasedReasoningIsUntimed`,
`TestPricedRowKeepsReasoningEvidence`, `TestSummaryAfterEndpointFallbackStaysHidden` and
[`reasoning-speed.test.cjs`](../../internal/gui/tests/reasoning-speed.test.cjs)
cover the calculation, cache round trip, translated streams and both pages.

### Routing purpose filter

The request heading's purpose menu in [`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js)
uses `openProtoMenu`'s live checkbox selection: each tick immediately shows
requests matching any selected purpose, with the menu kept open. An empty
selection, All purposes or Clear filter restores every purpose without
changing the day or request/session view. A live menu stays open when its
redraw clamps the list's scroll; the reader scrolling outside still dismisses it.
Choosing All purposes closes the menu and returns keyboard focus to the
purpose button without scrolling; unticking the last checkbox keeps the
menu open and focused on that checkbox.
A Claude Code subagent's turn has the Subagent tag (`tagKind`,
`Route.SubagentID`) and no kind, so it stays under Unmarked, as on the
Usage page. Counts, the current story and replay
follow the same filtered list. Selected purposes remain available when a day
has no matching requests. Opening a request from another page clears the
filter only when that request is excluded. Usage's purpose picker remains a
single choice sent to the ledger API. See `purpose-filter.test.cjs` and
`routing-purpose-state.test.cjs`.

### The request ledger's page list

Usage › Requests shows 100 requests a page. Between Newer and Older, the
range shown is a button (`ledPages` in [`plugins/usage/page.js`](../../internal/gui/assets/plugins/usage/page.js))
that opens every page in the shared menu, the current one ticked and in
sight; past eight pages it has a field to type the number into (cxzlw on
Discord). The three buttons are made once and filled in again on each
redraw, so a ledger that reads itself again leaves the open list alone.
See `usage-ledger-pages.test.cjs`.

### Routing group lookup caches

The routing script's `groupIndexOf` in
[`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js)
lazily indexes the current `/api/groups` response by model, group and account
ID and caches parsed member IDs. Exact model IDs take precedence over
reasoning suffixes; duplicate IDs retain the first match, as array lookup did.
A new response replaces the indexes on the next lookup. The maps reference
response objects, not copies. They serve both Routing and Routing groups,
and are released after both pages have been out of sight for five minutes
(including a hidden browser tab); returning cancels expiry. A later lookup
rebuilds them from current data. This changes no saved configuration or
routing behavior. `group-index.test.cjs` checks lookup work, member semantics,
data replacement and expiry with a controlled clock.

`hayMatches` caches each group's lower-case search text in that same cache.
Queries retain AND and substring matching over group names, IDs, refs,
patterns and member labels (including accounts, reasoning and fast/free).
Changing the language discards the text cache; a new groups response also
invalidates it, including model/provider/account renames and membership
changes. Default routing settings and quota readings do not affect search
text. `group-search-cache.test.cjs` verifies reuse and invalidation.

The group's input event and Escape use `drawGroups`' filter-only path:
matching cards are retained, unmatched cards detached and reused if the
query changes back. The toolbar, settings and provider pools are left in
place, and an open editor and import text keep their live DOM and draft.
Bulk selection still drops groups outside the query and rebuilds its
selection controls for the shown list. A data, language, settings or quota
redraw discards the row cache; filtering also falls back to a full redraw
when the data or language changed since the last one. A filter-only draw
does not mark new quota readings as painted: after the input loses focus,
the usual quota tick refreshes the cards. Detached cards are
released with the lookup cache after five minutes away. This is display
only; saving, ordering and routing semantics are unchanged.
The Hide plans button follows the filtered cards: it appears only when a
shown card has a quota line, and its folded choice survives filtering.
`group-filter-render.test.cjs` exercises node reuse, drafts and expiry with
4,000 models in both browser engines and all five languages; existing
`filter-ime`, `group-pick-filter`, `group-bulk-remove`, `group-arrange`,
`group-import-replace` and `group-morph` tests cover their neighboring flows.

### Routing mode chip

The stage's chip and the Accounts and keys heading in
[`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js) name how a route
routes only where that can be changed: a group, or a provider in
`/api/groups`' `pools` (two or more accounts or keys on). There they are
`.rt-go` controls (`goTo`, `goRouting`) that bring the group's card or the
provider's row under Several accounts or keys into view through
`scrollOnPurpose`, mark it (`rt-found`) and focus its routing. A provider
with one on names no routing, and the mode paragraph says how to get one
(`LONE`). The header is drawn again when the groups come in (`headOf`).
See `routing-mode-goes.test.cjs`.

The names themselves open their settings (KaCli Core H on Discord):
the header's group or provider, each provider heading under Accounts
and keys, and a provider's own row's model are `.rt-open` (`opens`,
`openNamed`, `data-to` of `kind\0id`). A group opens its editor
(`routingOpenGroup`), a provider its editor on Providers (`openProvider`,
Codex's own sign-in under `codex` as `signInAgain` has it), and a model
its provider's editor with its chip lit (`find-lit`), the model filter
set to it when the chip isn't drawn. The page moves to it only when
`scrollOnPurpose` says the click asked; otherwise it is lit where it is.
A name is a way only while its provider is in `/api/providers`. Beside a
heading's name, a Switch off shown on hover opens the same how-long menu
as the Providers page's switch (`providerOffFor`, `offfor.js`). See
`routing-open-names.test.cjs`. On Routing groups a member's provider is
such a name too, on its group's card (`memberLine`) and in the group
editor's model rows (`providerNote`); a click on one opens the
provider, not the group, and with the editor's changes unsaved it asks
first, as leaving the page does. See `group-provider-names.test.cjs`
and `group-editor-provider-names.test.cjs`.

Settings › General › Advanced › Names open their settings (chen on
Discord, 12-15) turns every one of these names back into plain words:
Off saves `noNameLinks` in settings.json through
`POST /api/settings/name-links` `{"on":false}` (a save of the Settings
page keeps it, `settingsapi.Merge`), and boot.js and each settings read
mark the root `data-name-links="off"` (`plugins/routing/saved.js`).
`opens` keeps where a name leads in `data-to` and `data-to-title`, and
`dress` gives it `.rt-open`, its tabindex, role and title only while the
root isn't marked; `routingNameLinks` dresses every name again when the
mark changes, the provider headings kept off the page (`provHeads`)
too. With no `.rt-open`, no underline, pointer or hover is drawn and the
click handlers above don't match it, so a click on the name does what a
click beside it does (a heading folds, a group's card opens the group).
The mode chips (`.rt-go`) stay. See `routing-name-links-off.test.cjs`
and `TestSettingsNoNameLinks`.

### Routing group editor's member logos

A group's editor (`.rt-gedit` in
[`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js))
draws each member's logo in a slot of its own (`.rt-mrow > .lg`). When a
member is itself a group of several providers, its logo is a stack
(`groupIcons` longer than one), and then the list is `.rt-mstacks`: every
member's slot is the widest stack's 68px, so the names start in one column,
as on the groups' cards (#4549). A list of single logos keeps them at their
own width. See `group-member-stack-width.test.cjs`. The groups' cards
do the same (`logoCell`): their logo cell is as wide as the widest stack
of every group listed, so a list whose groups each have one logo leaves
no blank before the names (the owner, 12-04; `routing-saved.test.cjs`,
`routing-group-row-align.test.cjs`). It counts from the data
(`groupIcons`), the groups a fold (Found by magpie, Switched off) or the
filter leave out included, not from the rows drawn: sized by the rows drawn, every
name moved sideways as the fold opened and closed (chen, 12-16;
`routing-found-fold-shift.test.cjs`). At a phone's width a card is a grid
whose first column also holds a user's group's switch (32px) beside its
tags, so that column is `max(--rt-glogos, 32px)` on every row, not
`auto`, or a group with a switch starts its names further right than a
found one (#8998, `routing-group-planbars.test.cjs` at 420px).

### Routing group editor's heading and ring

An open group's editor (`.rt-gedit`) is drawn as the selected row: a tint
and an inset accent ring with the list's 11px corners wherever it is in
the list, the middle too (chen, 12-19). Its heading (`.ehead`) is sticky:
scrolled down a long editor it stays at the top of the window, under the
groups toolbar where that is held (`--rt-ghead`, no sidebar), and goes up
with the editor's end; Save and Cancel's bar (`.bar`, sticky at the foot)
paints over it there. The heading's own box is unchanged
(`group-fold.test.cjs`). `gStuck` marks it `.stuck` while held, and
only then it has a ground: a `::before` reaching up to the ring by
`--ged-pt`/`--ged-px`, the editor's padding, square and taking clicks.
A sticky `top` counts from the view's content edge, under its
`--ring-room` padding, so beside the sidebar the heading's `top` takes
`--ring-room` off and its ground starts at the view's own top edge, the
top bar's foot; under the held toolbar it starts at the foot of the
toolbar's frost (`::before`, 6px past the row), with no strip of rows
between (chen, 12-19, `group-head-flush.test.cjs`).
Over a wallpaper that ground is frosted glass (`--wall-bar` and
`--wall-bar-blur` in `wallCSS`), as the editor's Save bar and the bars
over picked rows (`wallBars`) are: the card's whole colour was a black
block over the picture (chen, 12-23, `wallpaper-frosted-bars.test.cjs`).
The Save bar's ground is a `::before` too, from ring to ring as the
heading's is and down to the ring at the group's end; drawn on the bar's
own box it left the group's glass bare at both sides (chen, 12-27).
The Gateway page's picked model is glass too, a pointed row's
(`--wall-hover`) with its ring, where it was a block of the accent; under
Increase contrast it stays `--sel`. A row is lit only for a model the user
picked: with none picked, or the pick no longer served, the snippets name
the first model and no row is lit (`renderConnect` in
`plugins/gateway/client.js`). System One keeps a pick of its own, so
changing the API draws the list again (chen, 12-23,
`gateway-model-picked.test.cjs`).
The menus (`.pop`, a row's right-click menu among them), a field's hint,
the scroll capsule and the Library's save bar are glass as well: `wallCSS`
gives them a clearer `--pop-bg` (`--wall-pop`) and light ink for the
`--pill` drawn inside, where they were near black over the picture (chen,
12-24, `wallpaper-glass-menus.test.cjs`). What stays at a menu's edge while
its list scrolls by (`.sc-top`, `.pm-go`) and a dragged row are solid: a
blur inside a blurred menu blurs nothing in either engine, so the rows
would read through. A new sticky part of a menu goes in that rule. What a
page draws while it loads takes its colours from `--skel` and `--skel-hi`,
which only a wallpaper sets, so a skeleton of a page's own names them with
its plain colours as the fallback.
The Linux app blurs nothing, so there the card is laid over the picture
itself (`--ground`) and a menu keeps its solid ground, and under Increase
contrast all of them stay whole.
Each is still in `wallOpaque`, whose `--card` they mix from
(`TestWallOverlaysStayOpaque`). Clicked while held, it folds the group as it does in place, unless something is
unsaved, and `gFoldTo` makes the fold's scroll (`foldInSight`, or
`foldTo` without motion) bring the row's top to where the heading was.
See `group-head-sticky.test.cjs`.

### Background image folder

Settings › General › Background image › Choose folder (Manage images once
one is set) opens the folder's dialog, `window.wallpaperFolderSheet` in
[`wallfolder.js`](../../internal/gui/assets/wallfolder.js), loaded on the
first click. It shows the folder's pictures as thumbnails with their names,
read again each time it opens. A click uses a picture; the tick, or a click
with Shift, Command or Control, picks several. Rename and Delete are in the
right-click menu, on F2 and Delete, and in the bar, since a phone has no
right click. Import images copies pictures into the folder one after
another, and Next image says whether the folder turns at random or by name
(`WallpaperOrder`). The folder's path and these tools (`.wf-top`) stay put;
only the pictures scroll.

The routes are in
[`wallpaperdir.go`](../../internal/gui/wallpaperdir.go), under
`/api/appearance/folder`:

- Every name the page sends is looked up among the folder's own pictures
  (`wallpaperDirFile`), so no request reaches another file, a folder in it
  or a path outside it. A rename keeps the extension and never lands on
  another file; an import is a picture by its bytes and takes a free name.
- Delete uses the system's trash. Where there is none (`proc.HasTrash`, a
  Docker container for one), or the trash refuses a picture, the dialog
  asks again before it deletes for good.
- Order by name is a person's (2 before 10), the same in the dialog and
  when the picture turns.
- The dialog's `.ebody` is a flex column. In the grid the other dialogs
  use, WebKit gave the thumbnails' row more height than they have.

See `wall-folder.test.cjs` and `wallpaperdir_test.go` (chen, 12-24).

### Routing key labels

The request list, decision line and request story identify an API key by
its provider followed by the key's name or mask (`who`, `where` in
[`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js)),
so two providers serving the same model remain distinguishable when their
keys have no names. A key the user named as its provider is named once.
A missing provider name falls back to its id. Pending
and answered rows, skipped keys, failed tries and the last turn's key use
the same identity. Subscription accounts keep their own displayed names.

The stage and Accounts and keys already name the provider separately, so
their key labels use `whoOnly` instead: the provider is not repeated on
each key under its heading or fold. `routing-key-labels.test.cjs` covers the
list, decisions and stories in all five languages, Chromium and WebKit,
at wide and narrow widths, beside the stage/fold checks in
`routing-key-provider.test.cjs`.

### Routing key and account folds

When concurrent requests occupy different accounts in the same plan, each
row's progress and quiet state belong to the request occupying that seat,
not the request whose weight order built the row. Only the account serving
the selected request shows its bytes and token estimate; another occupied
account says it is answering another request (#8670,
`routing-active-seat.test.cjs`).

Three or more API keys, or three or more accounts, of one provider standing
next to each other for one model (same fixed effort, fallback and
group-in-group heading) fold into one stage row, `li.rt-fold` in
[`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js) (`FOLD_AT`,
`rebuild`). It shows the count and their state together: the one that is
lit and what it is doing, how many are available and how many rest
(`together`). Requests that land on a folded seat fly to the fold
(`shownRow`). Clicking it (or Enter / Space) shows each in place, wired
from the fold. Accounts and keys folds a provider's keys, and its accounts,
into one `.rt-keys` row each with their summed tally. A tally wraps rather
than being cut, so every reason requests failed can be read
(`routing-tally-whole.test.cjs`).

A folded fold of accounts, live, also says what they have left together,
first in its line, with a bar under it like an account row's (`foldQuota`,
chen2652 on Discord), as tall as theirs and as long: from where its name
starts to the row's end, lit by routing or not. It stopped short of the
chevron's column, and in a list 460 to 560px wide `.max560` held it to
the name's column, 202px short of the end beside the fold's long figure
in a 960px window, which read as a thinner bar beside the longer words a
lit fold has, naming the account that answered (chen on Discord, v0.1.5332;
`routing-fold-bar-size.test.cjs`). That was not all of it: at a screen
scale or text size that isn't whole a 3px bar is a fraction of device
pixels tall (4.5 at 150%), which Chromium paints 4 or 5 rows tall by where
it falls, and the lit fold's longer words moved it so that it painted 4
rows to the others' 5. Every thin bar in the GUI is now a whole number of
device pixels tall (app.css's `--px2` to `--px6`, `round()` to layout.js's
`--dpx`, one device pixel at this scale and zoom; an engine without
`round()` keeps the CSS pixels), so it paints as many rows wherever it is
(`thin-bar-device-rows.test.cjs`). It is the Usage page's readings of its
accounts (`cardOf`)
put together by quotaall.js's `mergeQuotas`, the same as the Usage page's
"All N accounts" strip. The figure and the bar are the plan's window
(`planWindow`): of the windows that say a share and stop the accounts, as
routing goes by them (`stopping`), the longest (credits, a month, a week;
of two alike, the fuller), not a 5 hours one of them used up. Three
Command Code accounts, one resting on its 5 hours, showed their 5 hours
added up while 16.07 of 30 credits were left (chen on Discord, 12-02;
`routing-plan-bar-total.test.cjs`). Those windows are each account's
windows less those its plugin sets `aside` (a pool's window, Antigravity's, stands for its models'), put
together again. WorkBuddy's plan credits and extra credits are set aside
beside its Total credits, and the bar was the plan's, used up, empty over
accounts with 72.1% of their credits left (chen on Discord;
`routing-fold-binding-window.test.cjs`). With none of those saying a
share, every window is weighed. After the figure the fold says its plan's
other windows in one short run, shortest first, the word said once
("5h 73.3% · Weekly 9.1% left", `winsSay`), and one of them used up is
named with when it is back ("5h used up · back in 3 h", `spentSay`), as
the groups page's line says them (chen on Discord, v0.1.5564;
`routing-plan-bar-alike.test.cjs`). Then comes when that window first starts again, the soonest of the
accounts' ("renews in 2h", as an account's row says it; Sdsi134a on X),
every window and when the first of them resets on hover. With that figure
used up, each other window that says a share and has some left follows it
in the line: Kiro's accounts whose month is spent go on on their trial
credits, which the line said only on hover ("Credits 300 / 300 · 100% used
· Trial credits 300 / 600"; `routing-fold-trial-credits.test.cjs`). An account whose
reading failed is left out and said on hover as couldn't be read, and one
read with no window of the model (a Command Code account on no plan, its
$0.00 balance all it has) is left out and said as having none of these
windows, so long as two are read: one such account took the bar of the
other two away (chen on Discord, v0.1.5636). Accounts on different plans
have only their counted windows (credits) put together. When every account
in the fold is free for the routed model (either `w.free`, or no stopping
window applies and `seatFreeModel` is true with no sign-out or read error)
and fewer than two carry a model-scoped window, the collapsed fold says
"free · costs nothing" with no bar; otherwise, with nothing that adds up,
and while the fold is open or a kept day is
shown, it says nothing of it and each account's row has its own. A row
with nothing left, its wallet at 0 or its card's balance alone and that
at 0 (`quotaAtZero`), has an empty bar, not none, and says that balance
where it said "what's left not known yet"
(`routing-noplan-fold.test.cjs`). The groups page's Hide
plans (`plansHidden`, `magpie.routingGroupPlans`) is that page's own and
leaves the fold alone (#6861: once clicked, it took every fold's bar away
here for good). See `routing-fold-accounts-together.test.cjs`.

A group in the group's heading (`li.rt-sub`, `subNode`) folds the same way
(`toggleSub`): folded, it says how many it routes to and what they do
together, a request to any seat under it flies to the heading
(`row.shut`), and its wire is the last one drawn (`wiresTo`).
The stage keeps models with the same ancestor path together (`rebuild`),
so a rule choosing a shared model's later group leaves that model under
the chosen heading instead of a sibling's. The original member order is
kept within each path; execution order is unchanged. A member pinned to an
account keeps that stable account id in the trace's member (`#id`), and each
weighed seat carries the same `accountId`; `pinOf` matches both, so two
same-model members on different accounts keep their own places (`seated`),
are weighed apart (`oneMember`) and told apart in why one went after the
other (`memberSplit`), and the stage's first step names each by its
account's name, not its id (`treeText`, #9671). See
`routing-shared-groups.test.cjs` and `routing-group-account-order.test.cjs`.

Keys start folded. Accounts and group-in-group headings start open when
they hold fewer than `LONG` (6), folded otherwise (Aiirobyte on Discord: a
group of many accounts took the page). What the reader opens is kept in
localStorage `magpie.routingKeysOpen` and what they fold in
`magpie.routingFolded` (`keepOpen`, `isOpen`), keyed `provider/model` for
keys and `provider/model@` for accounts on the stage, `provider/*` and
`provider/@` in the list, and `group/<id>` for a heading. Display only: the
gateway's order and choice of seat don't change. Two stay two rows. See
`routing-keys-fold.test.cjs` and `routing-group-fold.test.cjs`.

With more than one route on the stage, each has a heading (`li.rt-sub
rt-route`, `ways`), open whatever its length. A route alone on the stage
has none, unless its rows, open, are `TALL` (9) or more and run past the
window's foot (skingstyle48487 on X: a group of 13 providers, and of 20,
took more than a screen with its wires). Then it gets its heading,
folded: how many it routes to, who answered, a request flying to it.
That is measured once per route while the page is open (`tallOf`,
`measureTall`, after `render` fills the rows in and before the frame is
painted, with the width marks set and every row drawn for the reading),
so a request, a new account or a resize never folds or opens it under
the reader. A route with a fold or group in the group the reader opened
(`keysOpen`) is not folded over it: a fold of 53 keys opened and the page
reloaded show the 53 keys (`routing-keys-fold.test.cjs`). A heading a reader opens or folds is kept as any other
(`route/group/<id>`, `route/<provider>`); Expand's Models and Accounts
open it. No setting: a group that fits keeps its rows as before. See
`routing-big-group-fold.test.cjs`.

How far the stage opens is the reader's to pick (ipsikent on X: often only
which model a route uses matters). Expand, at the end of the stage's top
line (`#rtDepth`, `DEPTHS`, `openTo`), offers Automatic (as above), Models
(two or more accounts or keys of a provider fold, `foldAt`, and start
folded) and Accounts (every fold starts open). Both open every group in
the group. It is kept in localStorage `magpie.routingDepth`, and picking
one forgets what was opened or folded on the stage (the keys without a
trailing `/@` or `/*`), so every row follows it at once; a row clicked
after it is kept as before. Accounts and keys isn't changed by it. See
`routing-depth.test.cjs`. Under the three, apart from them, the same menu
has "Bars show the shortest window" (`barShort`, a menuitemcheckbox kept
in localStorage `magpie.routingBarWindow` as `short`): ticked, a seat's,
a fold's and the groups page's bars are the plan's shortest window that
says a share (`barWindow`; its 5 hours, of two alike the fuller) in place
of its longest. The longest stays the default, so every bar in a group is
one kind (chen); a week hardly moves while the 5 hours still has all of
it left, and ferock (X, after v0.1.5620) asked to choose
(`routing-bar-shortest.test.cjs`). Its last item, "Fold accounts from"
(`acctsAt`, localStorage `magpie.routingFoldAt`, enocxzlw on X), picks from
how many of a provider's accounts start folded, on the stage and in
Accounts and keys: 2 to 6 or Never, 6 (`LONG`) until picked; picking one
sets Automatic and forgets the reader's folds of accounts. Keys
start folded from 3 (`FOLD_AT`), or from 2 when 2 is picked (`foldLong`):
a key is often an account of its own (cxzlw on Discord: Baidu Qianfan's
two keys, each a Baidu account, stayed two rows with 2 picked). A pick
never opens keys that started folded. See `routing-fold-from.test.cjs`
and `routing-fold-keys-from.test.cjs`.

### Routing account windows

A subscription account's row in Accounts and keys shows the one figure
routing went by, and each of its windows, with when each resets
("5 hours 40% used · resets in 2h"), on hover over that figure (the
`.st`'s title), as the Usage page reads them (#1833). A row with no figure
of its own (a remote's, or an account not read yet) shows its windows as
its one line instead (`.wins`, cut to one line, all of it on hover).
`cardOf` in [`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js) matches
the route's account to app.js's `quotas`: a card of this computer (no
`from`) whose `kind` is `subscription` or none (`/api/usage/quotas` sends
this computer's cards with no kind; only a remote's are told one, so asking
for `subscription` alone matched none in the app) whose provider is the account's `agent` (a plugin's
provider id) or its provider, and whose user is the account's, ignoring
case. A seat named for what it is rather than whose (Codex's own sign-in,
provider `openai`, `who` "Codex's own sign-in") carries `user`, the
account the sign-in is (`Weighed.User`, set by `codexUpstreamOn` from
`codexRelayedAccount` and kept in `DayTallies`), and is matched by that;
a token of another ChatGPT account names none (see
`routing-codex-own-quota.test.cjs`). `winsOf` names them with `familyWindows`, `quotaText` and
`resetInText`. Nothing new is read: opening Routing asks
`/api/usage/quotas` in the ordinary way (`show`, when the readings are
missing or over a minute old), never `?asked=1`. A kept day's list shows
none, since those requests were weighed by readings long gone. See
`routing-account-windows.test.cjs`.

A live key or provider row with a local plan card shows each allowance
window and reset time in the same grid as a subscription account, including
when the key is resting (#1016). It uses the existing `cardFor` match by
provider and key fingerprint or name. Kept days omit those live readings
(`routing-plan-windows.test.cjs`).

A live key or provider row shows the balance already read for its Usage
card (#7466, WangHunter). The row takes the card of its provider whose
key name is the same, exactly and once, or the provider's only balance
card when that one names no key. Duplicate names, another key's card,
remote cards and plan cards are never taken as a key's balance. The
line's tooltip has the balance's parts, when it was read and any error
reading it, and the heading's refresh reads these balances with the
subscription windows, in the same allowance read. See `routing-
balances.test.cjs`.

A Claude (or Codex) joined over the network, a Remote magpie provider's
row, shows the windows of the accounts signed in on that computer the same
way (`remoteWinsOf` in `client.js`): the Usage page's cards with `from`
whose provider id is the remote's, a slash and the card's. The computer
that holds the account tells its usage; this one reads nothing new. A
model is told the cards of the provider serving it there, by its id's path
as routing weighs it (`remoteFamily`, as `provider.RemoteSeat`): a
`codex/gpt-…` model Codex's, a `kimi/…` one Kimi's plan, a nested
`relay/strata/m` relay/strata's if that card is there, else relay's; any
card kind with windows. A model with no path goes by its name (Claude's
or Codex's) or else is told every subscription card. With more than one
card the account's user leads each window. On the stage, a remote member
routing didn't weigh (not `known`: no card of it read yet, held, or not
one `RemoteSeat` can weigh) says its first window or why its card can't be
read, every window in the row's
tooltip, where it said "one key" before (Yi_timeL on X: the ChatGPT
members of a group said "one key" under Claude members with their week;
`routing-remote-stage.test.cjs`). A
remote whose read failed, or whose card of the row's family failed there
(the remote read, its Claude's read didn't), shows "Allowance unavailable"
with the reason on hover, never a figure and never nothing; a remote that
holds this computer's key tells why the same way (`errRemoteHeld`). See `routing-remote-windows.test.cjs`.

Every row on the page names a window by its short name in its line, the
whole name only on hover: `winShort` in `client.js` (5h, 7d, "7d · Opus"
for a model's own week through app.js's `shortWindow`, a pool's "Gemini ·
5h", a quota group's name as the user wrote it). A weighed row's figure
("7d 45% used"), the windows line under its bar, a fold's figure, an
account routing didn't weigh, a remote's member (`remoteWinsOf`) and the
Accounts list's carded line and windows line (`winLine`'s `line`) all use
it; `winsOf`'s whole names (`text`) are for tooltips (Yi_timeL on X: in
one group, a remote's Claude members said "7d" and its ChatGPT ones "7
天"; `routing-window-names.test.cjs`). A window entry in the Accounts list
carries its whole name as `tip`; `title` is kept for why a remote's read
failed, which keeps the row in sight (`remoteBad`).

The refresh beside the Accounts and keys heading (`#rtReadAllowances`,
#1834) reads them again by hand: `loadQuotas("all")`, the asked read the
Usage page's Refresh now makes. It turns while the read is on its way,
and a click then asks nothing more. It shows only live, with a
subscription account or a matched key or provider balance listed. See
`routing-read-allowances.test.cjs`.

By itself the page makes only unasked reads (`quotasInSight` in app.js):
while Routing, its groups or Providers is in sight, the allowances are
read again a minute after the last read went out, and at once when the
page or the window comes back after that. Out of sight, and on any other
page, nothing waits or reads (#3185). An unasked read asks a vendor only
as the backend's one-minute caches let it (a Claude account waits
longer), and none at all with allowances read only when asked (#1518),
so the timer never does what #1834 kept to the button. Before, Routing
showed what it read on the way in until a card was refreshed by hand on
Providers (JNDliuliuM on X; `routing-quotas-in-sight.test.cjs`). The
TUI's Usage page does the same while it is open (`quotasDue` in
internal/tui/pages.go).

On the stage, an account's seat tells the same windows in its tooltip,
under its id (`render`, #1835). The row's status keeps one line: the
fullest window while idle, what it is doing while it answers. Its bar,
and the figure the status gives, is its plan's window as the fold's
(`planSeat`, `planWindow`, or the shortest when Expand's "Bars show
the shortest window" is ticked, `barWindow`), from its Usage card: an account whose 5 hours
is used up says so in red and keeps the bar of its credits, which aren't
(chen). A key bought as a plan (an OpenCode Go or Coding Plan key) is
read the same way: `cardFor` finds its provider's key card by the key's
name, or the one card with no name (as `keyBalanceCard` does a balance),
so its bar is its month, not the 5 hours routing went by, and its
windows are listed under it (chen on Discord, v0.1.5564: an Opencode
key's bar was its 5 hours used up while the accounts' beside it said
their credits). A window of its card used up while the bar is a longer
one is named in the status with when it is back ("5h used up · back in
3 h 30 min", `spentSay`) and not listed again
(`routing-plan-bar-alike.test.cjs`).
The figures a row gives are those the request was weighed by, until its
card is read after the request: from then on they are the card's
(`readSince`, `planSeat`'s `since`), and what the row says of its place
goes by them (`heldSeat`), so a usage refresh shows here at once and not
with the next request (噜噜噜~ on Discord: "7d 95% used" beside a card at
0%). An account the request found with room is never marked held back
afterwards (`routing-refreshed-usage.test.cjs`).
A seat routing didn't weigh (`known` false) says its card's windows
itself, and the one beside its name is the bar's too (`leadPart`), the
rest under the bar: chet030714 on X read "Gemini · 5h 98.3% left" over
the week's bar at 23.7% (`routing-seat-bar-window.test.cjs`).
Where the words are why routing held it back ("all but used up",
"kept for last", "on credits"), they keep the window routing went by.
A seat held at the usage cap set on it (`capped`, from `barredOf`) keeps
its bar too, of what its plan has left, faded with its row, and its
words say it is held (chen on Discord: at a 90% cap the bar went with
8.4% of the credits left; `routing-capped-bar.test.cjs`).
Under it the
seat tells every window it has, as `winParts` words them (short name, used or
left as the Usage page's setting says, when it starts again; YujunT46308 on
X), wrapping on a narrow stage. The one the status already says is not told
twice, a wallet's balance is its status, and an account with no card of its
own, or one not read, tells no windows rather than a guess. See
`routing-seat-windows.test.cjs`, `routing-seat-wins.test.cjs`.

A seat, and a fold of seats (`foldQuota`), tells only the windows that
count the model it was weighed for (`w.model`) and the account's own
(`seatCard`; chen on Discord: a WorkBuddy AI seat routed minimax-m4 said
the deepseek-v4.1-flash day's tokens, which only that model draws on).
The page can't tell a window's binding from its name, so
`provider.WithModelScope` (in
[`quota_model_scope.go`](../../internal/provider/quota_model_scope.go))
says it on the `GET /api/usage/quotas` and refresh replies: a card with
a model-scoped window gets `models`, the models its account is listed
with (the provider's listing, its picks and the account's own, each by
the id it is listed by and the vendor's), `freeModels` for those of
`models` that cost nothing on the provider (`Provider.FreeModels`), and
each such window that counts some of them gets `forModels`, those it
counts (`countsAs`, as routing reads it). A window with no `forModels`, a
model not in `models`, and another magpie's card show every window, as not
known. When no stopping window in the allowance counts the model
(`Allowance.Applies` is false, e.g. WorkBuddy AI's credits excluding
`deepseek-v4.1-flash` at `x0.00`), `weighRouted` leaves `Weighed.Known`
false rather than fabricating `0% used` (`100% left`); a seat whose
`seatCard` has a model-scoped window (such as the daily token estimate)
shows that window and its bar (`planSeat`, `cardBar`), while one with no
matching window says "free · costs nothing" (`seatFreeModel`) with no bar
instead of a full bar or "what's left not known yet". The Accounts and
keys list (an account across models), the groups page, Usage and the
provider editor show every window. See `TestWithModelScope`,
`routing-model-windows.test.cjs`, `routing-free-excluded-model.test.cjs`.

### Routing account cards

Each row under Accounts and keys is one cell like the others: a dot, its
name, plan and Try now on one line, and under it what is left (or its
rest) in full (ferock4669 and iyou00 on Discord: many keys ran the list
on and on). The dot is green for the one in use (of a provider's rows not
resting, the one that answered last), amber resting, red for what the
reader has to do (`.act`: sign in again, a restriction or verification, a
key failing with no answer), grey otherwise. Red is only on `.act` rows:
a quota rest or old failures are muted (danzi002 on Discord, "显示的好
乱"). How it fares (tried, answered, failed, last answered) is a line of
its own only on a row with nothing else to say or one to act on; on the
others (`.said`) it is in the tooltip with the models it answered, under
its id. A folded row of keys or accounts names no models. Columns are
`min(240px, 40vw)` wide, so a name and its Try now share a line
(`routing-acts-calm.test.cjs`). Under 600px, where they are narrower than
240px, one provider alone takes the whole line, and what an `.act` row has
to say wraps onto a second line, never cut
(`routing-account-lone.test.cjs`). They aren't CSS columns: `packActs`
places each provider's box (`.rt-pgrp`) with `--px`/`--py` under
`.rt-acts.packed`, in order down a column and on into the next, the
columns' ends as level as they go, and a `.long` box's rows run on into
the next column, its heading never last in one. CSS columns balanced
every row again on each layout, ~24ms a layout in WebKit with a hundred
rows, and dragging the window's edge stuttered (lexrus on X). It places
on the window's resize, before the frame is drawn, on a render, and a
frame after a box changes its height. Beside the requests (`min1150`,
not `solo`) the list is one scrolled column and nothing is placed.
The request list (`fitReqs`) is at least 216px tall. Beside the
accounts it goes on to 28px over the window's foot, the stage in sight
above once the page's title is scrolled away, and the accounts end level
with it; under them (one column) it keeps to 420px so the accounts come
into sight below (KaCli on Discord: with a provider failing, its account
was hard to find in the two low lists; `routing-panels-tall.test.cjs`). An
account's windows line up with the rows of its own provider (`--wk`,
`--wv`, `--wr` per provider), and no part runs past its row: a width the
whole list's widest window asked for ran the resets over the column
beside. See `routing-account-windows-fit.test.cjs`.
`renderActs` in
[`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js)
shows the first `ACTS_SHOWN` (8) rows of a longer list and puts the rest
behind "Show N more" at its foot (`.rt-acts-foot`), kept across a reload
in localStorage `magpie.routingActsAll`. The button clicked stays where it
is on the screen while rows come in or go above it (`actMore.onclick`
scrolls the page by what it moved). Never behind it: a row that needs
the reader (to sign in again, resting, a model resting, failures with no
answer, a remote whose allowance can't be read), the rows under a fold
the reader opened themselves, and the heading of a provider with a row
shown. A row to sign in again is drawn under its fold even while the fold
is shut. Two more alone aren't folded. "View usage" beside it opens the
Usage page's Overview (`window.openUsageOverview` in
`plugins/usage/page.js`), where each account's card says it all, without
keeping that tab as the reader's own. See `routing-acts-compact.test.cjs`.

### What a routing group saved

A routing group's row has one more line, under its members and plans:
what its calls of the last 7 days cost, and how much less that is than
the same calls on its priciest member alone ("$1.95 in 7 days, $6.30
less than on B · dear alone"; Ramp's router.com shows its users the
same sum). `GET /api/groups/savings` (`groupSavings` in
`internal/gui/group_savings.go`) answers it by group id, kept a minute:

- the priciest member is the one of the highest output price now, then
  input (`pricier`), among the members with a known, non-zero price; a
  group with fewer than two such members has no answer. Of two at one
  list price, it is the one with peak hours;
- a member billed double in its peak hours (`catalog.Peak`: DeepSeek's
  own API, OpenCode Go's DeepSeek models) can cost more in them than the
  priciest does. A call is weighed against the member priciest at the
  hour it was made (`dear.at`);
- a call whose own model has the dearer list price at that hour and
  prompt size is weighed at its own price (`dear.weigh`), so it saved
  nothing: a call on a dear model since taken out of the group, or one
  past a price step the priciest has none of. Weighed against the cheaper
  member each was a loss, and all time said less was saved than the last
  30 days (iTialx on X, 12-24);
- a call can still cost more than on the priciest member, for its input
  alone: a model of a lower output price may read its cache at a higher
  one (kimi-k3 at $0.30 beside claude-opus-5-6 at $0.20). That is a loss
  in the sums, so a period can save less than a shorter one in it, and
  what those calls lost is counted apart (`dearerCalls`: `moreCalls`,
  `more`, `moreInput` when their uncached input cost more too), for the
  evidence, the tooltips and a day's hover to say why;
- each call of the week (`usage.Visit`, through the ledger index) whose
  `Requested` names the group (`savingGroupOf`: `group/<id>`, with an
  agent's `:high` and Claude Code's `[1m]` taken off) is priced as the
  Usage page prices it (`usage.Pricer`), list prices for a plan's calls
  too, and again at the priciest member's price for the same tokens;
- a try handed on, or one never sent, is not a call; a call of no known
  price is in neither sum, only counted, and the line's tooltip says so.

The page asks for it as it draws the groups, at most once a minute
(`askSavings`), and draws them again when the answer changed. While a
field or button of the section has focus (the filter in use, or a
button Chrome keeps focused after a click), the list isn't drawn again:
`placeLines` puts each card's saving line and Tokens row in place
instead, and moves the view by as much as the focused element moved, so
it stays where it was on screen. The whole draw is owed (`gOwed` in
`drawGroupsFree`) and made once focus leaves the section; quotas, the
groups, the tokens and a currency change wait the same way. Focus that a
press takes away waits for the press to end: in Safari's engine, which
gives a button no focus, Cancel under Import was drawn anew between the
press and its click, and did nothing. Under an
open editor nothing is placed, and the cards are drawn when it closes.
Before, an answer that came in under focus was never drawn, and the
next, the same, drew nothing either, so no card had a line (chen on
Discord, 12-19, on the Docker web GUI, where the first read is slow;
`routing-group-lines-focus.test.cjs`). A read that fails is asked again
10s later, the Tokens row's too. The tray panel draws no
cards and never asks. Once the answer is read, `savingLine` draws a line
on every group of two or more members (none while the answer is unknown:
not read yet, or the read failed): a group that saved less than a cent
says $0 less, and one with no priced call, or left out of the answer,
says $0 saved and, on hover, why (chen, 12-16: the switch said On and no
card had a line, since a line was drawn only for a saving). Settings ›
General's Routing savings Off (`noSavings`) hides every group's line too
(routing.css, at once), and `askSavings` doesn't ask while it or the
lines' own mark is set (`savingsAway`), asking again as soon as the
root's mark is cleared (chen, 12-06: "没必要"); while it is Off,
Savings on group cards leaves Settings › General › Advanced, so that row
never says On over lines Off hides. The page's panel's Hide
(`noSavingsPanel`) took the lines too from 12-06 until 12-16; since
they have their own switch, it no longer does.
The lines also go on their own, the panel and the small cards kept
(chen, 12-07): a right-click on a line opens the app's menu
(`openRowMenu`, not the card's) with Hide this line alone, which saves
`noGroupSavings` through `/api/settings/savings` `{"groups":false}`, puts
`data-group-savings` on the root (from boot.js too, so a reload never
draws them) and says Settings › General › Advanced brings them back.
That fold has its row, Savings on group cards, and opens by itself
while the lines are away. Routing savings On clears `noGroupSavings`
with the panel's and the cards' marks, since On shows everything Off
hid (OnurBennm on X); a save of the Settings page that doesn't turn
Routing savings On never changes it (`settingsapi.Merge`). Like every
other hide of a routing card's line (`noGroupTokens`, `noNameLinks`,
Routing savings' own), it is this computer's own (`Settings.KeepOwn`): a
sync or a Restore never brings another computer's in, where it hid lines
again, or showed them again, from that computer's copy (chen on Discord,
`TestCardLinesStayOnEachComputer`). See
`routing-group-save-hide.test.cjs` and `TestSettingsNoGroupSavings`. It reads nothing but the usage ledger, so it adds
nothing to a request. See `group_savings_test.go` and
`routing-group-savings.test.cjs`.

### A routing group's tokens

Over its saving line, a group's row has a Tokens line (`tokenLine` in
`plugins/routing/client.js`; the owner asked for each group's tokens
left, used, and their trend at a glance):

- what the group's plans hold and have left, added up (`planTokens`):
  for each account the group can send through, a provider once as the
  plan bars count them, over the members the gateway sends to
  (`routedMembers`, as `provider.Group.routes`): a manual group's pick
  alone, else every member the group hasn't switched off (`off`), with
  no fallback to all of them when every one is, and none whose provider
  is off. `/api/usage/groups` prices the same set (`groupModels` walks
  `FindGroup`'s members). A member switched off is in no count; the
  tooltip names them apart. Before, a group of the user's counted them
  (`shownMembers`, which only drops a found group's providers that are
  off, is the card's list, not this): chen on Discord, v0.1.5987, was
  told 4/14 accounts where 6 were the group's own, and ≈4.0M / 17M left
  for a group none of whose own 9 accounts could be reckoned. Each
  account's its windows in tokens (`windowTokens`), and of
  those a day or longer (`binds`, as `budgetSpan`) the one with the
  fewest tokens left, a tie to its bar (`tokenWindows`), since routing
  stops an account when any of its windows runs out
  (`Allowance.Full`; chen on Discord, v0.1.5805: Command Code was told
  by its Credits, 2.7M left, while every card's Weekly was used up,
  and OpenCode by its Month while its 7 days had less). One of those
  used up and telling no figure leaves the account out, its reason
  that window used up and when it is back (`spentSay`), then why its
  whole isn't told (`notCounted`): Meoo's four accounts each said only
  "积分用量 used up", which read as the reason (chen on Discord,
  v0.1.5847). Where its whole is told, it counts at none left. A window of a
  few hours counts only where an account has no longer one that tells
  a figure: it is back within hours, and its bar says when it is used
  up. The tooltip says how the window was chosen. A window is told one
  of three ways:
  - its own limit when the vendor counts in tokens;
  - in a window counted in credits (a unit of credits, 积分 or points),
    its credits over what a token of the group's models costs there
    (`rates`, below). Two groups on the same WorkBuddy accounts, one of
    MiniMax M4 and one of DeepSeek Flash, are told different figures
    (chen on Discord: they were told the same). Since it reads the
    vendor's own count of credits, use outside magpie counts too. A
    whole made of windows set aside (`creditParts`: WorkBuddy's Total
    credits over its Credits, which renew, and Extra credits, which
    don't) is the limit of what renews and only what is left of the
    rest (`wholeCredits`), as an extra pool's limit is every package it
    was ever given; the tooltip says so (chen in #help). When the
    window says some of what is left ends before its reset
    (`runsOutAt` before `resetsAt`, `runsOut`), the provider's line
    says at least that many tokens run out first, and when (`lapsing`;
    only each account's soonest batch is known, so it is a floor);
  - else its whole as the Usage page reckons it (`holds.tokens`,
    `usage.WithWindowHolds`) times the share left. That counts only
    what magpie routed, so use outside magpie makes it low, and the
    tooltip says so, with the calls it counts and since when. A window of money has no per-call price from the
    vendor and is reckoned this way;
  - else, where the vendor tells only a share used (OpenCode's and
    Command Code's plans; chen on Discord: they said "not reckoned
    yet" for good), its whole in money from magpie's own spend through
    the account at API prices against how far the share fell
    (`spend`, `usage.WithWindowHolds` → `window_spend.go`), over what a
    million of the group's tokens cost there at those prices (`costs`,
    below), else what the account's own calls cost a million. The
    readings are the window's kept history (`provider.QuotaHistories`,
    45 days) since it last started. A window with no reset that tells
    its whole (`limit`) is topped up by grants, not started again:
    Raccoon's Daily pool, given 300 of its 4,200 credits a day, and a
    Meoo account's daily login, read as starting again each day, so a
    day's readings were too few (chen on Discord, v0.1.5847). History
    keeps such a window's whole with each reading (`QuotaPoint.Limit`),
    a rise between two that tell one carries on (`topUp`), each
    reading is what it left of the last whole (`inAmounts`), and a
    grant's stretch and its calls are left out of the fit. Readings
    kept before 2026-12-07 tell no whole and still start it again. A stretch where the share fell with
    no call of magpie's is use outside magpie, left out; a call while
    the share stood still goes with the next fall. The whole is the
    spend over the fall used, checked against a fit through the origin:
    it is told only with 5 readings, 3 stretches with spend, 10 points
    moved, no more than 20% of the fall outside magpie, and a fit of
    R² ≥ 0.85 within 30% of it. When the whole cycle fails that, the fit
    starts again at the last break that passes: a stretch over a day
    with no fall (idle), or a stretch whose price per token is over 3×
    off what came before it since the last break (another model; chen
    in #help: OpenCode's month, nine idle days and then models ~6×
    dearer per point, was "unsteady" whole and $14.82 a window from the
    break on). A window of 5 hours or less rolls and
    is never reckoned. A card that names no account is the provider's
    one key, and is reckoned only when it is the provider's only card.
    `sure` is `measured` when magpie ran it to its end alone, `high`
    at R² ≥ 0.95, else `medium`, and the tooltip words it so, with the
    readings, the earliest `since` and the lowest R² it stands on.
    Where the window also has the vendor's own count (`limit`, Command
    Code's 10 credits), the tooltip puts what is left of it beside the
    dollars, and says those are magpie's calls at API prices, not a
    price of the credits. Where none of the group's models was priced
    on the provider (`costs`' `average`), the price is said as every
    call there together, not as the group's models' (chen). A window
    whose holds are told, and a `limit` in tokens, keep their own
    way. A window with a reset time but no length (Command Code's
    Credits) has no known start, so its holds aren't told (`holdsWhy`
    `span`, said as the vendor not telling how long it runs, not as no
    reset time), and it is reckoned from spend as one with no clock.
    WorkBuddy's credits are still told by their credits where calls
    price themselves in them. A gateway key's `/v1/magpie/quotas` blanks it with
    the holds.

  An account that can't be told (unread, no share, not read since its
  window started again, or any `holdsWhy`: under 5% used, no clock, a
  clock but no length,
  before magpie's log, nothing routed, maybe paid from credits, a
  balance beside its plan, said as which of the two paid magpie's calls
  not being known; for a
  share-used plan its `spendWhy`: a short window, too few readings, too
  little moved, too much outside magpie, a loose fit, a call with no
  price; else what the page sees itself: another magpie's account, a
  model family's window, a pool whose models aren't known, a window
  whose using up doesn't stop the account, a key naming no account
  beside another of its provider) is left
  out of the sum, never silently: the row says `n/N accounts` when one
  is left out, and the tooltip names each with its reason
  (`notCounted`). A row
  with plan accounts none of which can be told says "total unknown"
  and `0/N accounts`, with an empty bar, and its tooltip says the total
  isn't known, which is not none left. "not reckoned yet" is only for a card magpie hasn't
  reckoned at all. A card's balance (`balance`) keeps its windows from
  being reckoned only when it is a purse of its own beside them
  (`paidApart` in `internal/usage/window_holds.go`: Codex's credits, a
  ClinePass key's balance), said as `holdsWhy` `balance`. One that is a
  window's own left told again, in that window's unit (Meoo's "0 积分"
  beside its 积分用量, chen on Discord, v0.1.5874), is not, and the
  window is reckoned or says why as any other. Pay-as-you-go members hold no figure. The bar is what
  is left of the sum.

  Windows of different lengths (a plan's credits beside a weekly
  window, by `period`, else `windowHours`, else the name) are still
  added up: the sum is what each has left now, before it starts again,
  and the tooltip says so. Each provider's line names its windows and
  their soonest reset. When another group sends through the same
  accounts (by its own `routedMembers`), the tooltip says that what is
  left is shared with it.
- the group's own tokens (input and output, cache aside) over the last
  7 days, up or down on the 7 before, and the 14 days as small bars,
  from `GET /api/usage/groups` (`groupTokenUse` in
  `internal/gui/group_tokens.go`): each group's tokens a day over the
  computer's last 14 days, read from the ledger with the same rules as
  the savings (`savingGroupOf`; a try handed on, one never sent and a
  call of no tokens left out), kept a minute. This counts every
  member, plans or not, and isn't drawn from what is left. The
  tooltip says so, in a part of its own below what is left.

The same answer has `rates`: by group, then provider, what a token of
the group's models costs in the provider's credits (`groupRates`). Each
model's price is its calls' credits over their input and output tokens
on that provider (`usage.Record.Credits`, WorkBuddy's `usage.credit`)
since the account that answered it began its credit window this cycle
(`creditStarts`, from the cards as last read, `provider.CachedCards`
with `WithWindowStarts`: the window that stops the account, its
`startsAt`; an account with no card goes by its provider's earliest),
read back at most `priceDays` (35); in those 14 days when no start is
known or fewer than `priceCalls` calls since it said a price (chen in
#help: this cycle's price is what the vendor charges now). Any call
counts, whichever group asked for it, but only answered calls that said
a cost, and at least `priceCalls` (3) of them. A model that cost
nothing has no price. With `fitCalls` (8) or more, the price is fitted
by least squares through the origin to what a million of each kind of
token costs (`spent.fit`: input with cache writes, output, cache reads,
as chen fitted WorkBuddy's MiniMax M4 at 172.85, 691.39 and 10.37
credits), and told at the group's own mix of them in the 14 days
(`fit`): cache reads cost a few percent of an input token each, so a
group whose input and output come with many of them pays more a token
of those. The ratio stands when the kinds always come in one
proportion, a price comes out below nothing or the fit's centred R² is
under `fitR2` (0.95). For a group of several
models, the price is a mix of its members' measured models, weighed by
the group's own tokens on each in those days. A group that sent none
yet weighs them alike. A model with no price is left out of the mix.
A group with none of its models priced on a provider some of whose
calls said a price is told at the provider's average, every priced
call's credits over their tokens together (`average`); with fewer than
`priceCalls` such calls the rate's `perM` is 0 and the account is left
out with why. A provider that prices its calls in credits is never told
from holds, which would leave use outside magpie out (chen in #help);
one whose calls never say a price keeps the holds fallback. The
tooltip names the price, the models and how they were weighed.
Beside it, `costs` is the same mix in US dollars at API prices (each
answered call priced as the Usage page prices it, `usage.APICoster`),
which turns a share-used plan's whole in money into tokens. It reads
the 14 days only, and is fitted to the group's mix the same way.

The page asks for it as it asks for the savings (`askTokens`), with the
same rule for drawing again. A group with neither line has none; Hide
plans folds it with the bars. See `group_tokens_test.go` and
`routing-group-tokens.test.cjs`.

The rows also go on their own, the bars and the saving lines kept (chen
on Discord, 12-09), as the saving lines do: a right-click on a Tokens
row opens the app's menu (`openRowMenu`, `tokenLineMenu`) with Hide
this line alone, which hides every group's row, saves `noGroupTokens`
through `POST /api/settings/group-tokens` `{"on":false}`, puts
`data-group-tokens` on the root (from boot.js too, so a reload never
draws them) and says, for at least 5 seconds, that Settings › General
› Advanced brings them back. That fold has its row, Tokens on group
cards, Off while they are away (the fold opening by itself then), and
On sends `{"on":true}`. Only that route sets it: a save of the
Settings page keeps it (`settingsapi.Merge`), and Routing savings On
leaves it. The row is still drawn and only hidden (routing.css), so
`askTokens` asks as before. See `routing-group-tokens-hide.test.cjs`
and `TestSettingsNoGroupTokens`.

The same sum over every group is said in large type where magpie opens
(`plugins/routing/saved.js`): a card at the top of the window sidebar's
foot, over Settings, that opens the Routing groups page; a line at the
top of the tray panel, over every tab (its period in the tooltip, the
panel being too narrow to say it whole), that opens them in the window; and
over the Routing groups page, the figure with its days drawn (what each
day cost beside what it would have on the priciest members), each
group's row with what it saved and its own days in a small line (picking
a row draws the chart of that group's days alone, until it is picked
again), the last 7 days, 30 days or all time (30 days unless the
reader picked another, kept in `magpie.savedPeriod`), and Share, which
copies a picture of it (`plugins/routing/sharecard.js`: a 1200×630 card
drawn on a canvas at twice the pixels in the window's own colours, with
the sum, the % less, the period, the chart, the top three groups and
usemagpie.ai, every word in the reader's language) and shows it in a
sheet with Save image and Copy image. The window hands the PNG to
`POST /api/image` (`pageimage.go`, the same checks and clipboard as a
plugin page's picture, twice a second at most); `magpie web` uses
`pageshare.js` instead (`TestWindowSharesAPicture`,
`routing-saved-sharecard.test.cjs`). `GET
/api/groups/saved?period=` (`routingSavings`) answers it: the same
calls priced the same way (`savedLocked`, `group_savings_read.go`; the
week's reading is `groupSavings`' too),
summed, by group most saved first, and by day in this computer's zone,
every day of the period there, each group's own days beside them
(`daily`, [cost, alone] a day), kept a minute a period. When only the
log has grown since a period's last reading, that one is gone on from:
the calls of the log's full blocks stay added up, and those after them
are weighed (`usage.VisitFrom`; `TestSavingsContinuedAreWhole` holds it
to a reading of every call, to the last digit). A price, account, group
or day changed, or ten minutes gone by (`savedRebuild`), weighs every
call again. The chart, and
the one in Share's picture, is scaled by both lines, as a day can cost
more than its `alone`; a pointer over such a day says how much more and
that its cached input is why (its input, when the day's `input` is set). Nothing is shown
anywhere until a period has a call of a known price. One whose calls
saved nothing keeps the cards, saying so: $0.00 in the sidebar's and the
tray panel's, "Nothing saved in this period" on the page's, with what was
spent and against what in the tooltip, so a card that Settings says is on
isn't gone without a word (chen on Discord, 12-23). The page asks at most
once a minute, on focus, and only while routing groups are on. With motion
on, each figure rolls from what that place last said to the new one
(`roll`, under 0.9s, a strong ease-out), a new period's or group's
chart sweeps in from the left, and the group rows come in once, 28ms
apart; with motion reduced (the system's or Settings') each only fades.
The sum is always said with its word, in the same type and colour
(`Saved {sum}`, one string, the amount alone rolling in its `.sv-n`),
under the card's name, Routing: with the bare amount in large type
and "Saved by routing" in small grey letters over it, a glance read it as
money spent (_yuchanns_ on X, 12-24). So do both folded rows, the tray
panel's line and Share's picture. A sum too long for its card is made
smaller, its word with it (`fitSum`; `routing-saved-big.test.cjs`). In
one row (`fitRow`) the card's name is cut first, then "80% less" says
"80%", then the sum goes down to 12px, then the percent goes, and only
then does the sum shrink further.
The page's card and the sidebar's each fold to one row (the owner,
12-04), each kept on its own (`magpie.savedFolded`,
`magpie.savedSideFolded`). The page's card folds from a chevron at the
end of its top row, to the label, the sum and the percent. The
sidebar's folds to the sum and the percent on a press anywhere on it
(chen on Discord, 12-05): the card is one full-size button (`.sv-go`,
`aria-expanded`, Enter and Space) under its words, and its chevron only
shows which way. Its × hides the small cards alone, the sidebar's and
the tray panel's line, and keeps the Routing groups page's panel (chen,
12-05; `noSavingsCard`, through `/api/settings/savings` `{"card":false}`).
The page's card has a Hide of its own, a text button before its chevron
while the card is open (folded, the row is the sum and the chevron; Hide
fades in and out with the periods and Share, chen, 12-06): it hides that
card alone, the small cards and each group's saving line kept, and the status line says where it
comes back (chen, 12-06; `noSavingsPanel`,
through `{"panel":false}`, on the root from boot.js as
`data-savings-panel`, so it is gone from the first paint).
The ×, Hide, and a group line's or Tokens row's Hide this line say where
it comes back at the press, the write still out: the server answers it
with the whole settings state, which took seconds with many routing
groups (chen on Discord, 12-18, "已隐藏这个面板…" 3s and more after the
press). Each also marks its setting in `state.settings` at once, which
`load` keeps while a write overlaps, so a state read or saved.js's
`sync()` landing while the write is out doesn't draw what went again from
the old settings. A write that fails puts the setting back, brings back
what went and says why (`holdWrite` in `tests/held-write.cjs` holds the write in
`routing-saved-hide.test.cjs`, `routing-group-save-hide.test.cjs` and
`routing-group-tokens-hide.test.cjs`).
Settings opened from that status line while the write is still out is
drawn once it is in. Its read overlapped the write, so its answer may be
older than the write's, and these writes draw no Settings of their own,
so `loadSettings` in `app.js` reads again 300ms later, until a read that
no write overlapped draws the page.
A page or a sheet that needs only what the settings say (Gateway's own
section, Masking, a group's drafter, the proxy picker) reads them with
`loadPrefs`, which draws nothing: the rows, about 1,600 elements, are drawn
when Settings is opened, at the click from what was read, or when a sheet
borrows them (`rowsStale`). One that shows Settings' own rows calls
`loadSettings`. Until those rows are first drawn, two choices saved
from another page are both compared with the last read. Once drawn,
the rows share their pending choices, so a switch can be turned back
before its save returns. Held by `settings-drawn-when-shown.test.cjs`
and `settings-set-back.test.cjs`.
Settings › General's Routing savings (`noSavings`) hides all three, and
the groups' saving lines, when Off, and On brings all three and the
lines back, clearing `noSavingsCard`, `noSavingsPanel` and
`noGroupSavings` (in `settingsapi.Merge` and the savings route's
`{"on":true}`; OnurBennm on X). It reads On only while all of it shows:
with `noSavingsCard` or `noSavingsPanel` set it reads Off, as the ×'s
and Hide's status lines say to pick On there (chen on Discord, 12-19: it
read On over a hidden panel, and On, picked already, looked like
nothing to do; `appearance.js`). A `noSavings` the × saved before 12-05
keeps all three away until then. Another window (the tray panel, a
second browser) follows a change as it reads the state again on focus:
`load` calls `routingSavedShown` once that read lands, since the focus's
own tick looks before it has.
The × sits on the card's top right corner, half outside it, over neither row
and never on the chevron, which the row's overflow had pushed under it
in a narrow sidebar; with a mouse it shows while the pointer is over
the card or focus is in it, on a touch screen always
(`routing-saved-side-toggle.test.cjs`, `routing-saved-hide.test.cjs`).
`glide` folds and opens either card: its height
and padding go from where they are seen, mid-glide too, the sum and the
percent travel from where they were said to their new place (shrinking
into the row, growing out of it), and what goes fades as the card
closes over it, 200ms folding and 260ms opening on the strong ease-out;
with motion reduced it changes at once and what opens only fades. See
`routing-saved-fold.test.cjs`.
See `TestRoutingSaved` and `routing-saved.test.cjs`.

A picked group's row also unfolds how its figure was worked out, under
the row (the owner, 12-05: so the figure isn't taken on trust;
`plugins/routing/proof.js`, loaded after saved.js, which asks it for
the open group's box as it draws the rows and for the glide when a
click opens or closes one). `GET /api/groups/saved/proof?group=&period=`
(`savedProofOf`, `group_savings_proof.go`) answers from the same cached
pass as the row (`savedReading` keeps each group's `savedProof` beside
the sums), so its total is the row's figure to the cent: the priciest
member, named with its input, output and cache prices per 1M tokens;
each member that answered, by provider and model, with its calls,
tokens, its own list price, what the calls cost and what the same
tokens would have cost on the priciest member, and the difference;
the members whose calls had no known price, counted apart; and the 20
latest calls (time, agent, model, tokens, cost beside the priciest's),
behind Latest calls. Under the table too, each only when there are any:
the calls weighed at their own price (`own`) and why they saved nothing,
and those that cost more than on the priciest member, by how much and
why (`more`, a cent or more; `savedLost` in saved.js, which the figure's
tooltip says too, as a group that saved nothing has no row to unfold).
Calls made in a member's peak hours are counted
under the table with the members they were on (`peakCalls`,
`peakMembers`), as the prices listed are the ones off peak. A group with
no call in the period is a 404. The
Usage page's Requests has no group filter, so the calls are listed
there. The box opens with a height glide (240ms, the strong ease-out),
closes faster (180ms) and is then removed; with motion reduced it only
fades. A box is read once a period and group, again only when the row's
figure changes. See `TestRoutingSavedProof`,
`TestSavingsOfADearMemberThatLeft`, `TestSavingsPastAPriceStep`,
`TestSavingsLostToCachedInput` and
`routing-saved-proof.test.cjs`.

On the Routing stage, a request a group made cheaper says so as its
answer lands: a coin turns and rises from its agent with "Saved $…"
(`coin` in `plugins/routing/client.js`), gone in under two seconds,
only faded with motion reduced. The trace gives each route priced
whole the cost its calls would have had on its group's priciest member
(`alone`, `routeAlone` in `group_savings.go`, the same price
`dearMembers` gives the groups page, kept a minute, or its own by
`dear.weigh`); a route of no
group, not priced whole, or that saved nothing has no coin. See
`TestRouteAloneOnItsGroupsPriciest` and `routing-saved-coin.test.cjs`.

### How long a group's classifier keeps turns waiting

Under the saving, a group with a classifier says what routing costs in
time: "Classifier wait 1.4 s, p95 4.2 s", the median and 95th percentile
of the turns its classifier was asked for in the last 7 days, their
count in the tooltip (`decidingLine` in `plugins/routing/client.js`,
from `groupJSON.deciding`, which `gateway.GroupDeciding` answers; see
[Gateway routing](gateway-routing.md)). A routed request's "Where the
time went" has the classifiers' wait as magpie's part before its first
try, after Masking (`deciding(r)`: its group's and every nested group's
`classified.ms`, an answer given before, `cached`, left out). The Usage
page's request details split it out of "In magpie" for a group's call
(`group/…` or `auto/…`, with a route id and 50 ms or more of magpie's
own): `window.routeDeciding` reads the call's route once, from the
Routing page's routes or `GET /api/gateway/route`, and a route no
longer kept leaves "In magpie" whole. See `routing-deciding.test.cjs`.
The same read (`window.routeOf`, one per route) gives the details a
"Quota model" line after Served when the route's `counted` names another
model than the one that answered, case aside; another computer's row asks
for none. See `usage-quota-model.test.cjs`.
A ruled group's card says how often each member's answers were corrected in
the week, beside what routing saved: each member that answered a turn by its
model's name, with how many of its turns the next message said went wrong,
the most answered first, and the members' whole labels in the hover
(`correctionLine` in `plugins/routing/client.js`, from
`groupJSON.corrections`, which `gateway.GroupCorrections` answers; see
`gateway-routing.md`). A group with no turns counted, and one that decides
for an agent, has no line. See `routing-corrections.test.cjs`.

### A provider's accounts together

A Usage card of several accounts (not a card of keys, which has its sum)
has "All N accounts" under its head, and the tray panel's group of
several the same strip above its cards (`quotaAll`, CryptoSarom on
X). A routing group's row has a line for each provider among the
members the Tokens row counts: what is left of that provider's
accounts together (`groupQuota` in `plugins/routing/client.js`, drawn
again when `quotas` is new). Those members are `barMember`'s: one the
group sends to (`routedMembers`: a manual group's pick, else every
member not switched off), whose provider is known and on. A member
switched off in the group has no bar and is on the members line beside
them, said "(off)" (`planRest`). Before, the bars were over
`shownMembers`, so chen's group (Discord, v0.1.6001) had bars for four
providers switched off in it, whose hover said what the group can use,
over a Tokens row of 0/9 (`routing-group-bars-routed.test.cjs`, with
chen's data in `fixtures/chen-group-bars.json`). The line is the provider's name, a bar and its
words (`planFigure`). The bar is the plan's window, as on the Routing
page (its credits, else its longest window, or its shortest as Expand's
"Bars show the shortest window" says; of two alike, the fuller),
as long as what is left. The words are every window in one short run,
shortest first, the word said once ("5h 18% · 7d 62% · Month 68% left",
"1,145 / 1,500 credits left", `winsSay`), and a window used up other
than the bar's is named after them with when it is back ("7d 55% ·
Month 64% left · 5h used up · back in 3 h 30 min"). What is left, the
number the bar shows, comes first: a credit plan's line read "5h used
up · Weekly used up · back in 3 d" ahead of "3.94 / 20 credits left"
(chen in #help, v0.1.5692; `routing-group-credits-first.test.cjs`).
Before, the line picked one
window of its own, the tightest a day long or more or a shorter one used
up, so one group's lines said "5h 0% left", "Weekly 9.1% left" and
credits side by side, and Command Code's said its week where the Routing
page said its credits (chen on Discord, v0.1.5564;
`routing-plan-bar-alike.test.cjs`). The windows are those that stop the
accounts (`stopping`, as for a fold): a plugin's `aside` windows are left out, and an account
with only its plan's credits (a WorkBuddy AI account with no extra ones)
isn't added to the others' Total credits. `aside` reaches the page in
each window's json (`QuotaWindow.Aside`); before, it didn't, and the
line said WorkBuddy's plan credits, used up. Each part has
a column of one width on every row, so the bars line up down the page.
Every window and the account count are in the line's tooltip. A
provider with one account read shows that account's own windows.
A member another computer's magpie serves (a Remote magpie provider)
has the line of the remote's provider that serves it there, from the
cards this computer already reads from the remote (`RemoteCards`, kept
30s, refreshed with the local ones): `/api/groups` names them in
`memberInfo.cards` (`provider.RemoteCardOf`: "office/codex" for
office's "codex/gpt-6"), `memberCards` takes that id or its nearest
parent with a card read, and the line is named as on Usage ("ChatGPT ·
Office"). A member with no remote card read (an unread account, a
model with no provider before its name there, a routing group of the
remote's) has no line and stays on the members line. Neither the line
nor its hover names an account, local or remote, though the remote's
cards carry `user` (baranwang on X,
`TestGroupMemberOnARemoteNamesItsCards`,
`routing-group-remote-plans.test.cjs`).
Hide plans hides these lines and nothing else
(`routing-group-planbars.test.cjs`). `quotaAll` and `mergeQuotas` are in `quotaall.js`, which app.js imports
once a provider has two accounts (`quotaAllJS`) and the Routing page
once a group's member has readings, so they weigh nothing on the core;
each place is drawn again once it is in. All three come from
`mergeQuotas`, which puts together only what reads alike:

- a counted window (`limit`) of one name and unit adds its amounts and
  limits, its share the share of the sum; a wallet (`balance`) adds its
  balances in one unit;
- a window said only as a share is the mean of the accounts on one
  plan, the same allowance each; two plans are never averaged, and a
  window more than one plan has is named with its plan. Once two
  accounts of one plan have a window, every other plan's of it is a row
  too, one account's included, beside it ("5 hours · max", "5 hours ·
  pro"); before, a lone Max account's windows were left out, and the
  strip over a Max and two Pros used up read "5 hours · pro 100% used"
  as if all three were (HuanCheng Bai on Discord,
  `usage-all-plans.test.cjs`). The panel's cut to three rows keeps each
  plan's first row before any plan's second. A routing group's line,
  one figure, says only the windows of mixed plans that add up whatever
  the plan (a count), as a fold does (`foldQuota`);
- a share is never added to a count; `text` windows are left out;
  unlimited only where every account read says so;
- an account whose reading failed is unknown, not 0, and is counted
  ("1 couldn't be read"); a window an `asOf` reading stands in for,
  whose reset has passed, is left out and counted in its tooltip;
- a window the account can't spend counts as used up: its `heldBy`
  (`provider.WithHeldWindows`, set on `/api/usage/quotas`) names another
  window that stops the account for every model, is used up and starts
  again after it, as 7 days at 0% left holds 5 hours at 100% (#4791).
  A pool's own window holds its pool's windows only: Antigravity's
  Claude & GPT week used up holds that pool's 5 hours, not Gemini's.
  Not the other way: a week with room behind five hours used up keeps
  it. Nor a window that tells neither a reset nor a length (`outlasts`):
  credits kept until their batches expire, as MiniMax Code's beside an
  M Plan, are still there once the plan's 5 hours or week starts again.
  Before, a paid account's 20,429.4 credits left were held by its 5
  hours used up and counted as none, so two accounts read 5,658.57 of
  61,200 left, not 26,087.97 (CryptoSarom on X,
  `TestHeldWindowsLeaveCreditsThatDontStartAgain`). The tooltip counts
  how many were held; each account's own card still shows the vendor's
  figure;
- only what two or more accounts have goes together (and every plan's
  of it, above); family and pool
  stay, so `familyWindows` folds the result as an account's;
- a window that counts some models only (`forModels`, from
  `provider.WithModelScope`) and that other accounts of its plans don't
  report, though they serve one of those models, is the figure of the
  accounts that report it, and its tooltip counts the others as having
  no data for it, left out (`without`): never counted as none left nor
  as full. Such a window can be there only while it holds its account or
  something was spent of it: WorkBuddy AI's deepseek-v4.1-flash day,
  Google AI Studio's model while it cools down, a Claude model's week
  before it starts. An account whose card for it has no figure ("?",
  `text`) has no data for it either. One window a vendor's card names
  two ways is one (`sameWindow`): windows of the same models
  (`forModels`), as long (`period`), family and pool, with no account
  having two of them, take the counted one's name, and where a share
  (WorkBuddy's refusal card, 100% used, no count) meets a count (the
  ledger's estimate, "(est.)"), each is its share and the row their
  mean. 88c5c9f317 had the strip say "Unknown" there, after it read "0%
  left" over "All 8 accounts" while one of them had 99,952,114 of
  100,000,000 left; the reporter asked for the figure, as each account
  has one (ywxzm03 on X, #10123, `usage-merge.test.cjs`,
  `usage-no-data-left-out.test.cjs`). The table's provider row says the
  column's mean of those that have it, its hover the others (`unread`).
  On the Routing page such a row is none of a fold's or a group line's
  stops, nor their bar (with what is set aside gone it is the refused
  accounts' alone, which would say the day used up for all of them); it
  is said on hover with its no-data count
  (`routing-fold-no-data.test.cjs`);
- the accounts' own balances (a card's `balance`, "1,200 credits",
  "$12.50"), what each has left besides its windows, are added up as a
  last item, Balance, when two or more have one in one unit: a word
  after the amount is its unit, a sign before it money, written as the
  balances are (`shown`, `balanceAmount`). A balance a window of its
  card tells (`withoutRepeat`'s `repeats`) counts too, so the sum is
  every account's; when every one is told by a window, there is none.
  Before, the strip added only windows: two MiniMax Code accounts, one
  with a credits window and one with its balance alone, had no strip,
  the panel showed one account under it, and the routing line said the
  one account's credits (CryptoSarom on X). The panel's strip, cut to
  three items, keeps it. A routing group's line counts an account with
  a balance and no window among its provider's others (`memberCards`);
  a provider of keys with balances alone still has no line.
  ChatGPT seats of one workspace each tell the workspace's credits, not
  a share of their own: `creditsPool` (`setCreditsPools`, matched on the
  sign-ins' workspace id, which no card says) counts them once, as last
  read, and the tooltip says so. Two seats' 16,723.7 read 33,447.4
  (`TestCodexSeatsShareTheWorkspacesCredits`, `usage-merge.test.cjs`).
  The keys of one account are one here as on the Usage page
  (`sharedBalances` in `plugins/usage/page.js`, by `sharedBalance`), and
  keys that may be of one (`maybeShared`, #4413) have no sum at all: each
  says its amount, and nothing says $29.48 of an account's $14.74.

No account is named in it, and each account stays below it as it was.
There is no switch: it is additive, and the figure follows used or left
with the rest. See `usage-merge.test.cjs` (the merge) and
`usage-all-accounts.test.cjs` (the three places), and
`usage-all-balances.test.cjs` (the balances, in the three places).

In the tray panel each account's card says its own counted allowance
under its rings (`.pq-own`, `quotaText` as the strip uses it): a window
with a `limit` (WorkBuddy's credits) gets a line, used or left as the
rest, named by its window when the card has several; a window with a
share only keeps its ring alone. The line wraps in a narrow panel
(#7946, SkyeBeFreeman; `usage-all-accounts.test.cjs`).

Below the strip each account of a card with several is a card of its own
inside the provider's (`.subscription-acct`, a box on `--card-2` with a
hairline all round; normalcoder_ on X: a hairline between accounts didn't
tell them apart). A card of keys keeps its keys as lines, as does a card
of one account. The account's menu (`quotaCardMenu`) is found from the
box's first row, its name.
See `usage-account-subcards.test.cjs`.

On the Usage card and in the panel, a click on the strip or its chevron
(`.quota-all-fold`, the accounts' own ⌄ with `aria-expanded`) folds that
provider's accounts away under it, open by default (justfreefall on X).
It is remembered by provider for the window and the panel alike
(`magpie.usageAllFolded`, `quotaAllFolded` in `quotaall.js`). Folded, the
card's "Show … accounts" button keeps its room but is hidden and inert, so
the strip stays where it was. A menu bar cell asking for one of the
accounts unfolds them (`focusQuotaCard`). See `usage-all-fold.test.cjs`.

`#usageFoldAll` in the allowances' head folds every card, or opens every
one when all are folded (`drawFoldAll`; lyj1115 on X), as Routing's sessions
have (`.rt-fold-all`). It keeps nothing of its own: it turns the folds the
cards have, `usageAllFolded` for a card with All N accounts and each
account's own for the rest, so a card opened by hand afterwards opens alone
and a reload keeps it. Opened, a card's accounts are as they come, the last
to answer in full. It is there with two cards that fold and not over the
table. With none open the cards stand in rows of one height (`usageShut`),
one with nothing to fold too; in one column each is as tall as what it
holds. See
`usage-fold-all.test.cjs`.

The Usage page's allowances are cards, or a table when the reader picks
Table in the Allowances head (`#quotaView`; zysicyj on X: a dozen-plus
accounts were hard to scan as cards). The pick is kept in localStorage
`magpie.quotaView` on this computer and nothing is written until it is
made, so the default stays cards. The table (`quotaTable` in
`quotatable.js`, which app.js imports once it is picked) has a row per
account in the cards' order, so what the cards hide or merge is hidden or
merged here too, with the subscription, the account, the four windows most
accounts have (each as its used or left share, a bar and when it resets,
from the same `quotaFill` and `quotaText` as the cards, so Used/Left turns
both) and the rest of an account's windows in a last column; a failed read
and a balance say so across the windows. A head sorts by it (most used first
for a window, A first for a name), again the other way, a third time back
to the cards' order; accounts with nothing in that column stay last.
A column is how long its windows run, not what they are called
(`columnOf`; normalcoder_ on X, then LotusDecoder: Volcengine's "Weekly",
Zhipu's "MCP · Month" and Antigravity's pools' 5 hours and 7 days went in
Other). The length is `period` on `/api/usage/quotas`, in seconds
(`provider.WithWindowPeriods`, `QuotaWindow.Length`: the vendor's span,
else what the name says, else 5 hours for an Antigravity model's own
window), else what the window's name or one " · " part of it says
(`hoursOf`, `spanOf`). A month of 28 to 31 days is one Month column, so
Mistral's "API · Month" has no column of its own. Windows of one length on
one account share its cell, each named by what isn't its length
(`labelOf`: the pool, "Gemini" and "Claude & GPT"; "MCP"), and one named
for its length alone ("Weekly" under 7 days) goes unnamed. A column is
headed by the name most of its windows use when it says the length alone,
else by the length (`spanHead`), a number on a tie; the lengths' columns
take the four places before any column of a name. A window of no known
length goes by its name, a pooled one by its pool (`poolWord`): Cursor's
billing-cycle pools, which the plugin sends no span for, are in Other. A provider with several accounts
(grouped as its card groups them) is one row (jay68xu on X, #6740): its
name, how many accounts, and each column's share averaged over the accounts
that have one (Unknown where the strip's row would be, `unread`); its accounts are rows under it, without the provider's name
again, folded until the row is clicked. What is open is kept by provider in
localStorage `magpie.quotaTableOpen`. Sorting orders providers by that mean
(a name or account by its first account) and accounts within each. A column
no row fills is left out (Account when no account is named; the window
columns and Other only exist when some row has one). It
scrolls in its own box at a narrow width, the subscription held at the left.
An account with a daily check-in has its card's check-in line under its
plan (`checkinRow` from app.js), and the vendor's first row drawn has Auto
check-in and Check in now, as its first card does; a folded provider's row
has those two alone (Haoxiang581607 on X: picking the table took the switch
away).
See `usage-quota-table.test.cjs`, `usage-table-groups.test.cjs`,
`usage-table-lengths.test.cjs`, `usage-table-checkin.test.cjs` and
`TestWithWindowPeriods`.

A check-in line has its week after its words (`checkinDays` in
`checkindays.js`, imported when the account's record has a day before
today): a dot a day for the six days before today and today, the oldest
left (checked in, failed as an x, an answer that is neither, a hollow dot
for a day not tried), each day in its tooltip. A click folds out the days
before today under the line, newest first, each with its reason, kept open
through redraws. The days come from the record's `past`: when the check-in
loop writes a new day's answer, the record it replaces and the days it kept
become `past`, at most seven days back (`pastBefore` in
`internal/provider/workbuddy_checkin.go`), so a late check-in time still
shows how yesterday went (Jiabubu on Discord). The table's vendor row,
which has only the switch, has no week. See `checkin-days.test.cjs` and
`TestCheckinKeepsTheDaysBefore`.

### The Sessions page's folders

The Sessions page lists an agent's project folders as one list, newest
session first ([`client.js`](../../internal/gui/assets/plugins/sessions/client.js)).
A row says the folder's name, the folder it is in (home as `~`, from the
manage reply's `home`), its newest session's title, when, and how many.
Temporary folders, the disk's root and apps' hidden folders under home
(`scratch`) wait folded under Other folders at the end; a search, or a
session opened from elsewhere, unfolds them. A ZCode session started
without a project runs in a folder ZCode made for that one session
(`~/.zcode/workspace/draft-<id>` or `<ms>-<uuid>`, ZCode 3.17.2's host):
one folder each was 40 folders of one session each, folded under Other
folders. They stand as one Draft sessions group after the projects, and a row's
tooltip gives the folder it ran in (flandern1211_58540 on Discord, #5754;
`sessions-zcode-drafts.test.cjs`).
Checkboxes and the
Delete bar come only with Select, and Done lets the pick go. Relocate
project and Delete all sessions are in a folder's ⋯ menu, shown on hover
(always on a touch screen) and on a right-click. See
`sessions-folder-list.test.cjs`.

Folders that share a path are one tree (`folderTree`; shangyuan0818 on
Discord: `X/Y/1`, `X/Y/2` and `X/Z/3` were rows Y and Z at the top). A
folder that holds sessions, or more than one folder that does, is a row;
opened, its subfolders come first, set in a step under it and named from
it, then its own sessions. A chain of folders with nothing of their own
between is one row named by the chain (`lib/core`), so no click opens a
folder of one folder. The disk's root, a drive, the home folder and the
folders over it (and any `/home/<name>` or `/Users/<name>`, on a drive,
in WSL's `/mnt` or behind `\\wsl$\<distro>`) are never a row over others:
their folders stand at the top, as before. A row counts and selects every
session under it. Paths compare as Windows does a drive's (either slash,
any case). Open and shut are kept by key (`opened`) while the agent is
shown; a folder opened for a session (the first draw, a session opened
from elsewhere, a relocation, through `openTo`) opens every folder over
it. A fold toggled from the keyboard keeps the focus. See
`sessions-folder-tree.test.cjs`.

The reader can have the folders as a flat list instead (`folderFlat`;
nuzar_0 on X): As a tree or As a list, under Folder in the menu beside the search
(`.sm-find-opts`), kept in `localStorage` (`magpie.sessionsFolders`,
`flat`; the tree is the default and keeps nothing). Each folder that holds
sessions is then a row at the top, newest first, with its own sessions
alone, so its box, its Delete and their counts leave out the folders under
it. Of several folders of one name each is named by as much of its path's
end as tells it from the others (`web/api`, `app/api`), the home folder as
`~`: the name itself, as a phone's width shows no path beside it. A session
opened to its details stays in sight when the choice changes. See
`sessions-folder-flat.test.cjs`.

The list reads in three levels without a card for each (zty012x on X: the
levels were hard to tell apart). A project's header is a section header:
a ground a shade toward the text, its name 14px and semibold over a
session's 13px medium title (a folder in a folder, or under Other folders,
keeps 13px). The line between two projects is the list's own (`--line`),
across it; the line between two sessions of one is a `::before` that
starts at their titles; an open project's last row has 6px under it. A
session's subagents sit in a box on `--card-2`, their titles 12.5px,
regular, in `--fg-2`, with 4px under the box before the next session.
Increase contrast (`contrast.css`) goes further on the same lines and moves
the session line's start with its wider indent. See
`sessions-hierarchy.test.cjs` and `increase-contrast.test.cjs`.

### Routing day tallies

Live, an account's row under Accounts and keys counts its tried, answered
and failed over the day's whole history, not over the last few requests
the gateway keeps (#3351): the two said different things by orders of
magnitude, and the day tabs above the section count the day. The counts
come with the history read the page already polls (`/api/gateway/history`
with no day, its `tallies`), counted by `DayTallies` in
[`internal/gateway/history.go`](../../internal/gateway/history.go) from
the same files the Usage page reads, keyed as the page groups accounts
(provider and user, a key or provider by its id). Each look folds in only
the whole lines added to today's files since the last one: a busy day's
file is hundreds of MB (#3383), and the page asks every 15 seconds. A
request done since the last look is counted at the next one. The note
under the heading says the counts are today's. What the history cannot
say — the readings the latest request was weighed by, the rests, one
model resting alone, the accounts in the kept requests — the page still
takes from the trace over these tallies; a day picked, or a purpose
picked, counts its own list as before, and the note then points at that
list. An older answer without tallies counts the kept requests as it
did. See `routing-day-tallies.test.cjs`.

The same answer's `serves` (`servesNow` in
[`internal/gui/trace.go`](../../internal/gui/trace.go)) is every provider
there is now, with its name, the ids it had before a rename and the ids of
its accounts and keys. Live, `asNow` in the page's script leaves out what a
request weighed that is gone since — a deleted provider, an account or key
removed from one — and puts a renamed provider's counts under one entry, its
name of today (#5895). What no list of providers has (a search API's key,
Codex's own sign-in) carries no `accountId` and stays, and so does every row
while the list can't be read whole (`provider.ListUnread`: the answer then has
no `serves`). A day picked keeps who it had. See
`routing-acts-removed.test.cjs`.

### Stored agent sessions in WSL

The Sessions page uses `sessions.ListAgent`; Usage → Sessions uses
`sessions.List` and `StatsFor` through the handlers in
[`sessions.go`](../../internal/gui/sessions.go) and
[`sessions_manage.go`](../../internal/gui/sessions_manage.go).
`ListAgent` also lists a session nothing was said in, so it can be cleared
away; `List` leaves such a session out. The routes a row opens
(conversation, Markdown, Terminal) look the session up with
`sessions.Find`. `Find` finds every session `ListAgent` lists, empty ones
included, so such a row doesn't answer "no such session" (#2273,
`TestFindEmptySession`, `TestEmptySessionOpens`).
On Windows, [`internal/sessions/wsl.go`](../../internal/sessions/wsl.go)
reads running distros through their WSL shared paths. A stopped distro keeps
its cached listing and is not opened; running distros are relisted at most
every 30 seconds.

For omp, [`ompRootsIn`](../../internal/sessions/omp.go) includes both
`~/.omp/agent/sessions` and
`~/.omp/profiles/<name>/agent/sessions`. Subagents and advisor files count
in their parent session. A profile session's Resume command selects its
own profile with `omp --profile <name> --resume <id>`, including when
resumed through `wsl.exe`. Delete and Restore preserve its original
profile path and artifacts. Windows does not discover arbitrary stores
selected by a distro's `PI_CODING_AGENT_DIR`, XDG variables or
`--session-dir`.

### Desktop fonts

Settings → General offers independent interface and code fonts, each with
the installed family's actual styles. `GET /api/fonts` calls
[`fonts.List`](../../internal/fonts/fonts.go): DirectWrite on Windows,
CoreText on macOS and Fontconfig on Linux. Discovery is lazy, cached in the
handler, and refreshed by the menu. It returns names and CSS traits, never
font files or paths. A failed refresh answers 503 and preserves the previous
collection; an empty successful collection is distinct from failure.
A `nogui` build can't read the catalogue and answers the app 404.

A browser tab (`magpie web`, or the app's page opened in a browser) always
has the same rows (Norcleeh on Discord). Its choice is the
browser's own, kept in `localStorage` under `magpie.fonts` and applied by
`fonts.js` before the first paint: the tab can be on another computer, so
it neither changes nor takes the app's `settings.UIFont`/`CodeFont`. A
tab's `/api/fonts` is the server's families (none in a nogui build such as
Docker or `magpie-cli`, and none when reading them fails, never an error)
plus `commonFamilies` in `internal/gui/fonts.go`, in regular and bold.
The tab keeps those it draws (`webFonts.drawn` in `webfonts.js`: text in
the family measures apart from a generic family's on a canvas), so another
computer's fonts, and Safari's user-installed ones, aren't offered. When
none is kept, the rows still offer System default.

Those are the server's names, so fonts installed only on the browser's
computer were missing (Norcleeh again, magpie in Docker). `webfonts.js`,
which only a tab loads (app.js `loadFonts` imports it; the app's windows never
need it, and it is outside the core script budget), adds them: where the
Local Font Access API is (Chromium on https or localhost),
`queryLocalFonts()` is called in the press that opens a family menu, once
a page, and at load when the `local-fonts` permission is already given;
its style names ("SemiBold Condensed Italic") become weight, slope and
width. Elsewhere (Safari, Firefox, a plain-http LAN address, a refused
permission) the menu's search also takes a typed family: "Use “name”" is
offered when the canvas probe says this browser draws it, and greyed out
when not. A chosen family the server doesn't list stays in the tab's list
on later loads while the browser draws it, so `desktopFonts.available`
keeps applying it. Until 10-28 the rows were
gated on a boot `fonts` flag, so a nogui server had none, and what
"flashed and vanished" on a refresh was Text size: the rows a tab never
shows (the tray click, Open at login, the menu bar's allowances) are
`.app-only`, which `body.web` hides before the first paint.

A tab has Text size too (WeltAn_X on X), and like its fonts it is the
browser's own: kept in `localStorage` as `magpie.textSize`, never posted to
`/api/settings/text-size`, and the app's saved size (which boot.js still
carries) is not applied. Ctrl/Cmd + − 0 stay the browser's zoom. A page
can't set its tab's zoom, so
[`webzoom.js`](../../internal/gui/assets/webzoom.js), loaded right after
`compat.js` and before anything measures, sets CSS `zoom` on the root.
CSS zoom alone left two sizes of pixel: the page lays out in unzoomed CSS
pixels, while rects, pointer coordinates, `innerWidth`/`innerHeight`,
`elementFromPoint`, media queries and `vw`/`vh` are in the zoomed ones, so
a menu put at its anchor's rect opened that far off and the sidebar kept
the width of the whole tab. `webzoom.js` reports all of those in layout
pixels, as a zoomed window does: it divides rects and mouse/touch
coordinates, multiplies `devicePixelRatio`, rewrites each stylesheet
`@media` width to the zoomed value and each `vw`/`vh` length as
`calc(… / var(--wz))`, wraps `matchMedia` for px queries so long-lived lists
fire `change` when the zoom changes, and dispatches `resize`. In the app's
windows it returns at once. `web-text-size.test.cjs` covers a tab: the row
in every language, a menu at its anchor at 150%, the sidebar following the
zoomed width, and no sideways overflow at 840px and 420px.

`settings.UIFont` and `settings.CodeFont` keep the family, style name,
OpenType weight, CSS slope and width percentage. A missing choice keeps the
platform default. A settings POST can restore that default with an explicit
null; omitting the field preserves it, as does every browser-mode save.
`KeepOwn` preserves this computer's choices during sync and backup restore.
Invalid traits reject the save without replacing the previous settings.

[`fonts.js`](../../internal/gui/assets/fonts.js) applies choices at boot and
through `applyPrefs`. After a successful font change `host.fontsChanged`
notifies both existing webviews through `receiveFonts`, without waiting for
the other window to gain focus; a released lightweight webview uses boot
settings when recreated. An in-flight local save ignores the notification
and finishes its own queue.
The selected family precedes the existing platform fallback stack. The
interface and code traits apply independently. A chosen face's weight is
where Regular text sits, and every weight the stylesheets give moves with
it: `fonts.js` sets `--ui-shift` and `--code-shift` (the face's weight less
400), and each authored weight is `calc(N + var(--ui-shift, 0))`, or
`--code-shift` where the text is drawn in the code font, so a label's 500
stays one step above the text beside it. Until 12-02 those weights stayed
put, and a Bold face drew the sidebar's pages Bold beside Settings' Medium
labels, an ExtraLight one the other way round (Yi_timeL on X). Every
family names the chosen font first (`var(--ui-font, var(--font))`,
`var(--code-font, var(--code))`). `font-weight-follows.test.cjs` checks
every word Settings and the sidebar show against the same words with no
font chosen, and every stylesheet's weights and families.
A choice takes precedence over Omarchy's font, while
restoring the default follows the theme again. If discovery finds a saved
face missing, the page retains its name, explains the fallback and uses the
default until the face is available or the user chooses another. A discovery
error never clears a saved choice. The browser's own typography is unchanged.

The menus support search, keyboard selection and refresh. Styles are ordered
by weight, then normal, italic and oblique; width and name break remaining
ties. Family changes keep a matching style where possible, otherwise the
nearest regular face; named variable instances are offered without arbitrary
axis controls.

### Instance name

A browser tab's title names the magpie it shows (starballl on X: several
deployed, every tab titled "magpie"): `<name> · magpie`, plain "magpie"
with none. The name is `settings.Name`, set in Settings › Network and
sharing › Advanced › Name (`instancename.js`, imported when Settings is
drawn), else `MAGPIE_NAME` (`settings.InstanceName`, `EnvName`). The env
var only fills in for an empty field and is never written to the file, so
a name typed in Settings always wins. `CleanName` keeps it one line of at
most 60 characters. boot.js passes the name (`name`) and the env's
(`nameEnv`) and, to a browser tab only, sets `document.title` itself for
the first paint, so app.js's core carries no code for it; `applyPrefs`
sets the title again from every settings read. Only a browser page
(`web`) is retitled; the app's windows keep "magpie". The name is this computer's own
(`KeepOwn`): sync and a restored backup never bring another magpie's. A
Settings save that leaves `name` out keeps it (`settingsapi.Merge`). See
`TestInstanceName*` and `instance-name.test.cjs`.

### Recent-call bodies

`providersState` in [`providers.go`](../../internal/gui/providers.go) sends
recent-call metadata without request or response bodies, including after
provider writes (#1521: forty calls' bodies made `/api/providers` about
20 MB). Each call in the gateway's 40-call ring has an `id`, numbered in
`Server.record`. Opening a recent call on Gateway fetches its captured
previews from `GET /api/gateway/call?id=…` (`Server.RecentCall`), sent
`Cache-Control: no-store`. The route sits on the same mux as the rest of
the API, so `magpie web`'s key guard covers it. The bodies are the ones the
ring kept, masked as the request was (`redacted`); the route doesn't fetch
S3 or change capture, export or archival. A call evicted from the ring, or
a gateway served by another magpie, returns 404. The page keys a row by
that id (`callRow`), keeps fetched bodies in memory while their calls
remain in the list, preserves them across summary refreshes, and offers a
retry after a failed read. See `TestRecentCallBodiesOnDemand` and
`recent-call-bodies.test.cjs`.

With Settings › Privacy & Security's "Show request content" off (`hideRequestText`,
llxth1 on X; on by default, as these views are local, masked and in
memory only), the gateway keeps no call's bodies (see
[gateway routing](gateway-routing.md)'s Prompt row), and
`/api/gateway/call` answers `{"hidden": true}` with the call's headers
while the ring has it, never reading the archive. The Gateway page's
Recent calls, the Routing page's Request and response and the context
card's text view say so with a way to the switch
(`hiddenContentNote`, `ctxtext.js`'s `gone`), and drop the bodies they
fetched before when it changes (`hidRead`, checked as each draws). See
`TestRoutingRequestOpensItsBodies` and `request-text-hidden.test.cjs`.
The usage ledger, the route history and app.log leave out a vendor's
words for a failure while it is off, as those can quote the request
(#12086, `internal/gateway/kept_words.go`): the Usage page then says that
they aren't kept, with the status and the kind of failure.

In gateway mode the switch is off unless the user turned it on there
(`showRequestText`; TuChuan9527 on X: a gateway shared with other people
showed whoever opens its page what each of them asked, with the switch
on by default). `gateway.HidesRequestText` asks `gateway.InGatewayMode`,
which the gui sets to `gatewayModeKept` (Settings' choice, `--gateway`, a
container app, or an agents look kept 30 s, on `magpie web`'s page only),
so the gateway in the same process keeps nothing either. `/api/settings`
says the answer as `requestTextHidden`, which the switch, `hidRead` and
the notes read; an admin who never touched the switch reads Off, and
turning it on saves `showRequestText` with `hideRequestText` false. The
notes there say only that magpie keeps none of it, with no way to the
switch, and the Routing page's line for a request the ring no longer has
leaves out the Request archive (`gone` in `ctxtext.js`,
`hiddenContentNote`, the Routing page's `rt-bodies-gone`). Settings ›
Privacy's masking pages say nothing of what a request said either: a
record keeps neither its snips nor the request as sent
(`noteMaskedUntil`), and `/api/masking/value`, `POST /api/masking/values`,
`/allow`, the search by value and `/sent` answer as after a restart
(`teller`, `hidesMaskedText`, `maskrec.ForgetText` letting go of what was
kept). The calls are still listed with their model, status and tokens.
See `TestGatewayModeKeepsRequestContentFromThePage` and
`gateway-mode-request-text.test.cjs`.

A request on the Routing page opens to the same bodies (Fate on Discord):
its story's head has "Request and response", which fetches
`GET /api/gateway/call?route=…` (`Server.RouteCall`) only when pressed.
A call carries the Routing request it was (`Call.Route`, the trace's
`Route.ID`, set where `serve`, the Codex backend, a refused title and a
System One request an app sends (`/v1/systemone`, `serveDecideTries`)
record it; the Codex backend's refused key and empty failure too, but not
a compaction's, which opens no route: `TestCodexKeyRefusedCarriesItsRoute`);
a route id is not a call id. When the ring no longer has it,
the story shows the request archive's copy through `archivePanel` if the
route names one (`Route.Archive`, `call.archiveName()`, set only when the
archive was on for that request), and otherwise says how to turn the
archive on; with the archive on (`gateway.archive.on` in
`/api/providers`) it says instead that this request isn't in it, made
while the archive was off or not saved (wangb on Discord). With the archive
on, `/v1/systemone` is kept as a chat request is, and a routing group's
Jev classifier, which magpie asks itself, is kept as it went (`archiveOwn`
in `systemOne`; its usage row names it): `TestArchiveKeepsSystemOne`,
`TestArchiveKeepsJevClassifier`. Still not archived: the Codex backend,
draw, embeddings and video, and replies magpie writes itself
(`answeredHere`). The Routing page captures nothing of its own. The archive's switch
(`POST /api/settings/archive`) sets `RequestArchive` while sync has an S3
bucket and `RequestArchiveLocal` while it has none; `GET
/api/archive?name=…` reads this computer's copy first and then the bucket's
(`TestArchiveSwitchKeepsOnThisComputer`, `request-archive.test.cjs`). See
`TestRoutingRequestOpensItsBodies`, `TestArchiveWholeBodies` and
`routing-bodies.test.cjs`.

Under the bodies, on Gateway and on Routing, "HTTP headers" folds open a
call's headers both ways (usrname1833 on Discord: 查看原始请求和原始响应的
http头): the client's, as they reached magpie, then each request magpie
sent upstream for the call, its method, address and headers, and the
status, protocol, headers and time of its answer, or the error in place of
one (`wireHeadersView` in plugins/usage/page.js; `headers` in
`/api/gateway/call`, `Call.Headers`,
[`wire_headers.go`](../../internal/gateway/wire_headers.go)). The client's
are taken by `headerLogged` in `Handler()` for every request that isn't a
GET, HEAD or OPTIONS; what goes upstream by `rpmTransport`, under
`s.client`, as it is sent (so a header Go's transport adds itself,
`Accept-Encoding` or `Content-Length`, isn't there), and by
`provider.SendsThroughPlugin` for an account served by a plugin, which is
shown as handed to the plugin: the plugin sends it on to its vendor with
headers of its own that magpie doesn't see, and the view says so. A call
keeps its first 8 upstream requests (`headerTriesMost`) and a count of the
rest. Recording is a copy of each header map; nothing is masked as a
request goes. Secrets are taken out when the headers are read, by what
each header is (`redact.SecretHeader`: Authorization, cookies, `x-api-key`,
any `*-Key`, `*-Token`, `*-Secret`, `*-Auth`, `*-Signature` but
`Idempotency-Key` and a count of tokens such as
`anthropic-ratelimit-tokens-remaining`), any Bearer or Basic value, and any
secret `redact.Scrub` finds in the rest; an address loses its password, a
secret-named query value (`?key=`) and its fragment (`scrubURL`). They live
with the call in the 40-call ring, and the request archive keeps the
upstream ones as `upstream` beside the request's and response's headers,
masked the same way; magpie's own requests (System One's decision, a
title, a search) keep none. See `TestRecentCallHeadersBothWays`,
`TestRecentCallHeadersEachTry`, `TestPluginHandOffHeaders`,
`TestSecretHeaderRealNames` and `call-headers.test.cjs`.

### Plugin check-in switches

A plugin's Usage-card Auto check-in button reads the persisted
`settings.pluginCheckins[provider]` first (`pluginCheckinOn` in
[`app.js`](../../internal/gui/assets/app.js)). `/api/state` returns that map
without the derived `checkinPlugins` list included by `/api/settings`.
An explicit saved false wins over the list; when no saved choice exists,
the list's resolved vendor default remains the fallback, and without the
list (a state refresh) the switch of the built-in check-in the plugin took
over is (`PLUGIN_CHECKIN_INHERITS`, the ids `provider.PluginCheckinOn` names;
a test reads both). This keeps a saved
switch on through a focus refresh and lets the next click turn it off.
[`plugin-checkin.test.cjs`](../../internal/gui/tests/plugin-checkin.test.cjs)
covers both response shapes, refreshes and the subsequent toggle.

### Plugin options

A plugin provider's editor shows the options its plugin declares
(`pluginOptionsField` in [`app.js`](../../internal/gui/assets/app.js); see
[provider-plugins.md](provider-plugins.md#a-plugins-own-options)). The
plugin's label, description and `confirm` text go in as text, never as HTML.
A change is kept in `draft.pluginOptions` until Save, which posts each one
to `POST /api/settings/plugin-option` before the provider's own save. An
option switched back to where it was is dropped from the draft, so it isn't
posted and doesn't make the editor dirty.
[`plugin-options.test.cjs`](../../internal/gui/tests/plugin-options.test.cjs)
covers it.

### A plugin's own page

A community plugin that declares `magpie.page` gets a tab in a Plugins
group at the sidebar's foot (`pluginpages.js`, loaded after `plugins.js`),
listed from `GET /api/plugin-pages` and again whenever Plugins reloads its
list (`window.loadPluginPages`). The tab's title is the plugin's own and is
not translated; `renderCrumb` and the sub-nav's label read its plain
`<span>` where a built-in tab has `span[data-t]`. The frame is made the
first time the page opens and fills the view (`.view.plugin-page`,
`.plugin-frame`). The theme and language reach it on every change of
`data-theme`, `lang`, `class` or `style` on `:root`; with no page or panel
that has said hello nothing is read (`pushTheme`), since its computed-style
read laid the open page out again on each such write (jimlee0824v2 on X,
`models-switch-restyle.test.cjs`). A page gone off or
away loses its tab, and the window goes to Plugins if it was on it. The
security model, the bridge and the reads are in
[plugin-runtime.md](plugin-runtime.md#p4-community-plugins-at-every-point).
[`plugin-page.test.cjs`](../../internal/gui/tests/plugin-page.test.cjs)
covers it in both engines, every language and a narrow window.

### Shared UI rules

- Windows desktop windows and tray panels keep the modal's dimming veil without backdrop blur or saturation: full-window filtering can stall WebView2 while a provider test or sign-in dialog is open. The existing `win` marker from [`layout.js`](../../internal/gui/assets/layout.js) scopes the rule in [`app.css`](../../internal/gui/assets/app.css) to the desktop app; browser pages and other platforms keep their existing effect. `modal-backdrop.test.cjs` checks the computed filter and veil in both engines and modes.
- A compound selector never puts `:has()` on an `:is()`, `:where()` or `:not()`
  that itself holds a `:has()` (`:is(.a, .b:has(…)):has(…)`). Such a rule makes
  WebKit slow at putting any large piece on the page, not only what it matches:
  5,000 menu rows took 1.8 s with one and 0.4 s without. Put the second `:has()`
  into each branch; the specificity stays the same (`has-in-has.test.cjs`).
- What is dragged to reorder (accounts, keys, agents, providers, pages, routing groups and the rest) shows the grab and grabbing hands through `--grab` and `--grabbing` in [`app.css`](../../internal/gui/assets/app.css). Under the `win` marker both are `default`: Chromium on Windows (WebView2, Chrome) draws those hands as its own small white bitmaps, whatever pointer scheme and size the user set, and the pointer was lost on a light card mid-drag (Kevin8 on Discord). The Mac's and Linux's hands are the system's, in the user's pointer theme, and stay. `drag-cursor.test.cjs` drags an account under each platform's marker in both engines and holds every grab and grabbing cursor in the GUI's styles to the two properties.

- Settings → General is laid out as macOS System Settings is (1ooogle on X): a row says its name alone when that says enough (Appearance, Colorblind mode, Language, Text size, the fonts, the tray click, Open at login, Show in Dock), and keeps one short line where the setting isn't clear from its name or has a consequence (Lightweight mode, Prevent sleep, Session terminal). Codex's, Claude Code's and Grok Build's own settings (Codex subagents, Long conversations, which is all of Grok Build's, background compaction, thread titles and descriptions, composer predictions, the auto-review and memories models) aren't here: they are in the agent's opened row on the Agents page (`AGENT_PREFS`, `connectPanel`), the panel's row has a Settings line that opens them in a sheet (`openAgentPrefs`), as does the agent's menu, and Settings' search finds them with a row that opens that sheet (`#agentPrefLinks`). Each row is one element moved between its places, so its handlers and state go with it (the owner, 10-20; `agent-prefs.test.cjs`). Long conversations is the exception with no Codex, Claude Code or Grok Build here, in gateway mode or a magpie in Docker: it sets the windows the gateway serves, which agents on other computers read, so it stays in General (`renderAgentPrefLinks`, Linka on Discord). A font row's line shows only while its fonts load or fail; the text size keys are the choices' tooltip, and Colorblind mode's note is its Off/On control's (`#colorblindSegs`). The default chart palette (`--c1`…`--c7`) keeps adjacent series at CIE76 ΔE >= 40 and at least 3:1 on its card, in both themes (`default-curve-palette.test.cjs`, #8403). Colorblind mode (`settings.Colorblind`, `data-colorblind="1"` on `:root`, #2073) switches the chart series (`--c1`…`--c7`) in both light and dark themes to an Okabe–Ito palette where adjacent series differ in hue and lightness. On the Usage charts and their ranking a thing keeps its series colour by its id, not its rank (`ledCategories`, #3361): the slot its id hashes to, or the next free one, taken in id order, so a reload or a change of metric or rank doesn't recolour it. On a quota curve each window (`data-series`, its index mod 7, set by `drawQuotaPlot` and `quotaCurve`'s legend only) gets a dash of its own on `path.qc-line`, its legend key shows a sample of that line (`.qc-sample`) for the dot, and the even paces (`line.qc-even`) are dotted; the curve's tooltip says so. The balance curve sets no `data-series` and keeps its solid line, dashed fit and dot. The Context tab's "good" grade takes a blue (`--c1`) in both palettes, as `--c2` is amber in each; outside colorblind mode its tools keep a sky (`--c5`) and its memory an amber (`--c2`), away from results' orange. Language is one menu button showing the language picked, opened in the app's menu (`renderLangPick`). See `settings-general.test.cjs` and `quota-curve.test.cjs`. Open at login reads `autostart.Enabled`, which on macOS 13 and later also asks Background Task Management about magpie's launch agent (`SMAppService.statusForLegacyURL:`, matched by the plist's Label, not its path); a record the user switched off in System Settings › General › Login Items reads as needing allowing, and the row keeps On with one line saying so and a button that opens Login Items (`/api/open` allows that one `x-apple.systempreferences` URL). The status read again when the window comes back to the front clears the line. On macOS 12, in a build without cgo, or when the system can't be asked, the plist alone decides, as before (#2120, `login-allow.test.cjs`, `login_allow_test.go`). On Linux it reads the autostart entry the desktop starts: the user's own over a package's in `$XDG_CONFIG_DIRS` (/etc/xdg when unset), as the XDG Autostart spec has it. Off over a package's entry that starts magpie writes a Hidden entry of the user's over it, and on takes that away rather than writing this copy's path (#3372, `autostart_other.go`).
- A setting row's line under its name (`.row.pref .sub`, in Settings, Plugins › Built-in and an agent's own settings) wraps whole beside its control, never cut to one line with an ellipsis (arculongus on Discord, `settings-lines-wrap.test.cjs`).
- In a provider editor's Advanced, a field's name stays on one line in its column, but a tick's words (`label.tick`) wrap beside its box, and a preference's name (`.prov-prefs .row.pref .name`) wraps anywhere in its column: a German tick or a wide interface font pushed the editor's body sideways, and a long name ran past its column (#8121, `provider-editor-overflow.test.cjs`).
- A model's chip is one line: its words are cut with an ellipsis, its tags and a test's dot are not, and the tooltip has the whole text with the chip's own title after it ([`settingshints.js`](../../internal/gui/assets/settingshints.js); #10361, `model-chip-long.test.cjs`). A field of a few lines (`textarea.words`) has the look of the one-line fields beside it (`input-look.test.cjs`).
- A dialog's editor is its head, its fields and its buttons: `frame` in [`app.js`](../../internal/gui/assets/app.js) moves every node between the head and the bar into `.ebody`, the part that scrolls, placeholders (`Comment`s) a lazily imported module fills later included. A Remote magpie's switches, Model names and Update rows ([`remotemagpie.js`](../../internal/gui/assets/remotemagpie.js)) are drawn at such a placeholder; left behind, they sat between the head and the fields, the tick at the far left and its label at the far right (LOYSoLuI4PG4WlN on X, `remote-rows-in-body.test.cjs`).
- A provider editor's Cancel and Save are one group at the end of its bar (`.bar > .ends`), and on a phone, where the bar wraps, what ends it keeps to its end: Save never stands alone at the left of a second line (weixinzhuyi on Discord, a preset's sheet on a phone; `phone-provider-foot.test.cjs`).
- An account's row in a provider's editor is two lines on a phone (the web page up to 600px wide): who it is, its plan and its quota's refresh on the first, what can be done with it at the end of the second. On one line the name was cut to a few letters, the plan to its first, and the last button ran past the row (ErEbus on Discord, a ChatGPT provider with five accounts). The two lines are only a break (`.acc-line::before`) and `order`, in the order the controls are in the page, so Tab goes the way they are read (`account-row-phone.test.cjs`; one line on a wide page: `account-row-line.test.cjs`).
- A provider editor's Model settings opens in a sheet of its own over the editor (jwaitq on Discord: the list inside the editor was hard to work in). It is the list `drawNames` draws, left where it is in the editor so its `.editor` rules and lookups hold, wrapped in a window-wide `.msheet` by [`modelsheet.js`](../../internal/gui/assets/modelsheet.js) (imported when it opens) and laid over the window; the editor's other parts are `inert` till it closes, and `modalDepth` leaves the dialog where it is for an element in it. Its fields stage into `draft.modelPrefs` as before, closing it keeps what they staged (a field left mid-typing is blurred, so staged), and only the editor's Save saves. Escape, Done and a click beside it close the sheet alone; an Escape in a field being typed in only puts back what it had, as a field's Escape did, and the next one closes the sheet; a menu open in it closes first, and stays open while the card scrolls by itself (a row drawn shorter as the menu opened, `scrollCloses`) as it does for a view. A model chip's right-click has *Model settings…* (`modelActs` in [`modelorder.js`](../../internal/gui/assets/modelorder.js)), which opens the sheet on that model alone, its search saying the id, till the search is changed; `priceTypedError` opens it on the model whose half-typed price holds a Save. The card's top stays put, so a row growing or a search narrowing it never moves Done from under the pointer. The focus goes in and back to what opened it. It comes in on the strong ease-out in 240ms and leaves in 150ms; with reduced motion it only fades. `model-settings-sheet.test.cjs`, `names-fold.test.cjs`.
- ⌘F (Ctrl+F off the Mac) finds in the app, which a browser's find doesn't reach (yrmkejun on X; `findHere` in [`app.js`](../../internal/gui/assets/app.js)): the search of the page shown when it has one in sight (Providers, Plugins, Sessions…), focused with its words selected, else Settings' search (`findAnywhere`, as ⌘K and the header's magnifier), which lists other pages' places through [`finder.js`](../../internal/gui/assets/finder.js). Over a dialog it is the dialog's search or nothing; in magpie web it is the browser's own find. Settings' search lists what magpie's own words set on an agent (`ownWords`: Codex's sign-in, applies to, protocol) by its name and its choices' names, so "Always magpie" finds Codex's sign-in; Open opens a connected agent's row, lights the control and opens its choices. An agent that can connect and isn't shows no such control, so none is listed. `find-here.test.cjs` guards it.
- Settings' search-provider picker offers **Off**, saved as `searcher: "off"`. Its help explains API-only search and suppresses provider fallback/own-search hints while off; the search priority row is hidden because no provider competes with the APIs. See [gateway search behavior](gateway-routing.md#turning-provider-search-off), [`renderSearcher`](../../internal/gui/assets/plugins/search/settings.js), `TestSettingsSearchProviderOff` and `searcher-pick.test.cjs`.
- A searcher named there gets an "If it fails" row right under it (`renderSearcherThen`). The row holds numbered chips for `searcherThen`, the providers that search in its place, in order. Add offers every searcher but the one named and the ones already listed. A chip's picker changes it or removes it. The row isn't shown for Automatic or Off. The failure line names the one that searched instead (`searchFailed.instead`), or says the ones after it failed too. See `searcher-then.test.cjs`. A picker's item is pressed through `pickItem` in `reader.cjs`, which waits for the list drawn again after `/api/model-speeds` answers (#4274).
- Settings › Models › Routing starts with **Fallback models** (`fallbackall.js`, imported when the page is drawn, GoldenLoaf12h on X): numbered chips for `fallback`, the models and routing groups every provider's requests go on to after the provider's own fallbacks. It takes the searcher row's chips and classes: Add offers every model and group in the model picker (`titleModels`) not listed yet, a chip's picker changes it or removes it, and a save sends `fallback` alone. A saved one no longer served shows by its id. See [candidates](gateway-routing.md#responsibilities-and-sources-of-truth), `fallback-all.test.cjs`.
- Settings' search APIs are asked in their listed order: each API's row (with its keys' row) is dragged as one, or moved with Alt+↑/↓, and has a switch that turns it off without removing its key (#2286). See [the search APIs' order](gateway-routing.md#the-search-apis-order-and-one-switched-off), `searchArrange` in [`plugins/search/settings.js`](../../internal/gui/assets/plugins/search/settings.js) and `search-order.test.cjs`.
- Settings' Search APIs add row has a base URL field under the key for every API (#1580): the vendor's own address is its placeholder, picking an API already added fills in its saved URL so a new key alone keeps it, and Add with no key changes only the URL. See [a search API's base URL](gateway-routing.md#a-search-apis-base-url), [`renderSearch`](../../internal/gui/assets/plugins/search/settings.js) and `search-api.test.cjs`.
- Every user-visible string has zh, zh-TW, ja, de and ko translations with the same placeholders. `gui-zh-tw.test.cjs`, `gui-ja.test.cjs`, `gui-de.test.cjs` and `gui-ko.test.cjs` fail on a missing one; `gui-zh-tw.test.cjs` also fails on a zh-TW string with a Simplified character left in it.
- A click never moves the page. Code scrolls a view only with the reader's event in hand (`scrollOnPurpose`); `click-scroll.test.cjs` guards this. A click is taken where the reader left the view: a scroll not theirs made just before it, whose scroll event the browser sends only at the next frame, after the click, is put back first (`backToReader` in the click guard, #1554). What was clicked is held where it was (`hold`); a view at its top when clicked stays at its top, and what comes in above the control moves it down instead (#2134, `update-auto.test.cjs`), as long as it moves less than what was clicked was tall: the innermost held part that has a height (the pressed button, not the row or list it is in), measured at the click. Its height is kept from the click because it may be gone by then: Unhide's button goes with its row, and what was held then was a whole list, taller than any such move, so the line under it dropped a row (#2276, `usage-agents-hide.test.cjs`). When what the click does leaves the page shorter under it (a list emptied), the view keeps room at its foot for it to stay (`.view-room`), room that goes as the reader scrolls back. A control under what it unrolls (`data-unrolls`, "Show 7 more") goes down with what it opens: what's held is the part it is in, so the rows open downwards. A heading drawn anew whose only neighbour above is a zero-height pad (the first part of a skill group's windowed list) is marked so too: the hold passes over a neighbour with no height, so it held the next part's heading, which the rows opened pushed down, and the clicked one went off the top (jinpwng on X, `partHead` in plugins/library/client.js, `library-group-steady.test.cjs`). Anything larger above it, as the stage a day picked on Routing brings in above the bar, is scrolled past, and the control stays where it was clicked (`routing-days-fit.test.cjs`, `routing-failed-open.test.cjs`). A part drawn in place of what was clicked, a routing group's row opening into its editor, is put first in the hold (`heldOpens` in plugins/routing/client.js), where the row was, so it opens downwards: the redraw makes every row anew, and the hold fell to the folded groups magpie found under the last of the reader's own, which stay, and the editor opened upward, off the top (chen on Discord, `routing-group-opens-down.test.cjs`). A routing group switched on or off stays in its row under the pointer while the reader is on the page (`gStay` and `listBand` in plugins/routing/client.js; Jiabubu on Discord): it went to the ones off or on further down and `groupAction` scrolled the page after it. It is listed with the ones off, or back with the ones on, once the reader leaves the page and comes back, and `groupAction` brings a row into sight only for the editor or Smart create folding on its Save (`group-switch-stays.test.cjs`, `group-switch-add-many.test.cjs`). Picking groups (Select), a row is drawn as its card is: one switched off keeps its words, greys its logos and says *switched off*, one with no member ready is dimmed and says *no member ready* (`groupLook`, `stateTag`). What a button opens is where the button is: *Add gateway key*'s form is the first row of the keys, right under it, not after the last of them, out of sight below a long list, where the button seemed to do nothing (Yi_timeL on X; `addGatewayKey` in plugins/gateway/keys.js). The page moves for it only from a button at the view's foot, and Create, which adds the key last, takes the reader to its row when that is out of sight (`gateway-key-add-in-sight.test.cjs`).
- A page's head that stays at the top while the page scrolls is held at `top: 0`, which is under its view's top padding (`--ring-room`, 3px): just the room a focus ring takes. The heads were held at `-2px`, from when that padding was 2px, and the Providers search's ring had its top cut off once the list was scrolled (the owner, 01-02; `held-head-ring.test.cjs`). The Library's and the Plugins' head (`.lib-head`) stays at `-2px`: it has 8px of its own over its controls.
- A page scrolled a screen down shows Scroll to top and Scroll to bottom (emo172, #1090): a small capsule of two chevron buttons at the open page's lower right, in its right margin when a wide window leaves one, else over its corner; above any sticky foot the page holds at its bottom (a Routing group editor's bar, Plugins' install box `.pm-manual`, the Library's `.lib-savebar` and `.lib-pickbar`: the capsule covered Install, WaiooT on X; `view-ends-install-bar.test.cjs`), and above any control marked `data-scroll-ends-clear` that comes under it (a Routing group editor's Smart edit and History, which its head puts in the same corner on a narrow window; #9208), gone while there is no room over that control. It goes again near the page's top and over a dialog, and, over the corner, at the page's foot, where the last row can't scroll out from under it, unless it has the pointer or focus. It is placed again on a scroll, a resize, a page shown or hidden, and whenever the open page or one of its own children changes size (a `ResizeObserver`, so a Routing group opened or closed moves it off the editor with no scroll, Jiabubu; see `view-ends-relayout.test.cjs`). It never changes the page's height, which the guard below measures. A press is the reader's scroll (`scrollOnPurpose`, then `arrived` once the page stands still), smooth unless motion is reduced; Scroll to bottom is `aria-disabled` at the foot. Each button's name and tooltip are in every language. The code is [`scrollends.js`](../../internal/gui/assets/scrollends.js), imported on the window's first scroll so the core doesn't carry it; the tray panel has none. Home and End scroll a page as before. See `view-ends.test.cjs`.
- A scroll not the reader's is put back, so every way the reader scrolls has to count as theirs: the wheel and a trackpad's coast after the lift (WebKit on the Mac plays the coast itself and the page hears its scrolls with no wheel for each, so the wheel starts the same chain a touch fling does, `flings`/`flingUntil`: each scroll keeps the next one the reader's till it rests, and a click ends it; issenn on Discord, `view-trackpad-coast.test.cjs`), a wheel or coast the page is never told of (macOS 13's WebKit, Safari 16.6's, scrolled a view under wheels it never dispatched, so every scroll was put back and only the bar's drag moved the page: three scrolls put back the same way within a second are taken as the reader's run and given back, and so is each one after it that goes on the same way within a second of the last, so a wheel turned slowly or on a loaded Mac loses no step; a scroll by code is one, not a run, and two at rest are still put back; issenn on Discord, `view-wheel-unheard.test.cjs`. Under a click's 4s hold the same holds: only a put-back that comes with the page redrawn since the hold last held (`redrawn`: the view's height or where the first held parts sit moved from `h.lay`) is the hold's and never counts toward a run, so a profile opened on the Agents page and wheeled through at once scrolls, issennknight on Discord, `view-wheel-after-click.test.cjs`. The parts `h.lay` measures are those still in the page that scroll with it: a part drawn again since (the Usage page's tabs, the agents' list under an agent opened or closed) is a redraw once, not at every scroll, and a sticky one (Settings' tabs at a narrow width) is left out, as it sits still while the page scrolls; `view-wheel-after-redraw.test.cjs`), a touch and its fling, the keys, a drag, the scrollbar's own drag (`barDrag`, #1089) and the middle button's autoscroll (`panning`, 多喝热水 on Discord). Each window the reader's input opens (`readerScrolls`, `flings`) lasts its time or the next three frames drawn, whichever ends later, up to 2s (`readerTurn`): a scroll is heard at the frame after it, and where a frame takes longer than the window (WebKitGTK drawing the Library's long MCP list on Linux, a busy machine), every scroll a wheel or the bar's drag made came after it and was put back, so the list barely moved (aublurer on X, Omarchy; `view-slow-frames.test.cjs`, which makes every frame, the one right after a wheel or a lift too, take 400ms, and Page Down's own frame 600ms). WebKit sends the bar drag's scrolls only after the lift, and plays a scroll key's scroll over frames as it does a coast, so a scroll key starts the fling chain too (`flingUntil`, `flingFrames`), as the wheel does: past one slow frame at the key, the rest of its scroll was put back. Frames are counted only while a window is open. Chromium and WebView2 give the autoscroll a press of button 1 and then no event of the reader's while it scrolls; from that press the view follows it till Chromium ends it, on the next press (which reaches the page only as a pointerup), a key (a keyup), or the lift after the mouse moved while held. A field the guard brings back into view after putting a scroll back is one focused since the reader last scrolled that view, not one they scrolled away from (`scrolledFrom`): the middle press focuses the button under it. See `view-middle-autoscroll.test.cjs`.
- A load that lands puts the view back where the reader left it (`show`'s `back` on the page's first reads, the Providers pages' reload after `render`): what it drew may have pulled the view up, the browser clamping it to a page shorter for a moment. While the reader scrolls, the place last heard is late (the page hears of a scroll a frame or more after it, WebKit scrolling on its own thread), and putting it back took their last steps and stopped their coast each time a load landed under the wheel, so Routing and Usage, scrolled as they opened, shook and snapped back (issennknight on Discord, macOS 13). `backAfterLoad` keeps a view that has gone on the way the reader's own scrolls go (`readerWay`, set from each scroll of theirs) as theirs, and puts back only a move against it, which is a redraw's clamp. The browser's scroll anchoring stays on: as data comes in above, it lowers `scrollTop` with what's on the screen still, which the reader never sees, so the test tells a put-back (the view up, what was under the pointer going down with it) from that. The room a view keeps under a page grown shorter (`.view-room`) is never that anchor: WebKit went down with it to the end of the longer page that came in above it (`settings-tab-top.test.cjs`).
- The Usage page's allowance cards come in at different times (each vendor's read while `X-Magpie-Reading` asks again, then the curves' history), and a card drawn above the one being read used to push it down the screen (liuzhengdong99 on X). Overview keeps the card being read in place (`keepInView(..., true)` in `plugins/usage/page.js`: the highest card, or part of the page under them, starting in sight; found again by its `data-key` once `renderQuotas` draws the cards anew, and followed after every `packUsage`). Such a view leaves the browser's own anchoring on while it keeps nothing (at its top, on another tab, and while the cards are dragged or moved by keys: `unpin`, so a card lands where its slot showed). Each card's height drawn in full is kept by its key (`usageTall`, localStorage `magpie.usageCardTall`), and a card still waiting on its read or its curve (`usageWaiting`; the history's first answer ends the wait, an empty one too, `loadQuotaHist`) is packed at least that tall, and packed in the number of columns they were last drawn whole in at that width (`usageTall["#" + most]`), since the heights kept are that layout's; so on the next start the cards fill in without the page moving. See `usage-cards-steady.test.cjs`.
- Where the window's WebKit scrolls under wheels it never tells the page of (macOS 13's, 16.6), each gesture's first scrolls were put back until three the same way made a run (`puttingBack`), a shake at the start of every gesture, the first on a page just opened included. The first run given back is remembered (`deaf`, kept in localStorage as `magpie.unheardWheels` for the next start); from then on a scroll at rest waits 120ms before it is put back (`waitsBack`), and one more the same way within 80ms (a frame or a few; code's two scrolls in a row come further apart and are both put back, `view-wheel-unheard.test.cjs`), with the page's height the same (no redraw between them), makes it the reader's at once. A lone scroll (a redraw's, code's) is still put back, 120ms later; one under a click's hold is put back at once as before. See `view-open-wheel.test.cjs`, which starts the wheel before the first data, tells the page of each scroll 80ms late or never, and counts every write that moves the view up under the wheel. What the wait puts back is recorded as an at-once put-back is, so a wheel heard later than 120ms still gives it back (`givesBack`).
- An editor's fields stay where the reader left them too. While a field is typed in, `keepPin` holds it where it is on the screen and puts back any scroll of the editor's that isn't the reader's (`modalPin` in modalpin.js, on `#modal`, so every editor sheet; app.js brings it in with the first dialog's focus; `modal-field-holds.test.cjs`). Theirs are the wheel, its slow next frames (`frameWin`) and its coast (`flingUntil`), as on a page, and touch, a press and the keys that scroll (Home and End too: on a Mac they scroll from a field). Typing in the field ends their turn at once. A wheel or a finger the page hears of only after its scroll gives back what was put back just before it (`puttingBack`, `givesBack`), as on a page. Once they have wheeled the field out of sight (`away`) it stays there till they type in it: the Mac's WebKit brings the focused field back to the middle at a later layout, which a pointer passing over a row can cause, and just after a wheel too, where it is told from their scroll by going against the wheel or landing right in the middle. It is put back at the frame after, so in the Mac's window the fields can flicker for a moment there: WebKit does it for as long as the caret is in the field, and taking the caret out would lose what is typed next. `modal-field-press.test.cjs` forces each of these. A Save or an Add refused over a field puts the focus in it with `focusStill`, its folds open and the editor left where it is, so one out of sight is `away` from the start, till the reader scrolls or types (`vertex-editor.test.cjs`).
- Typing never moves the page either. A textarea that grows with its text (the Library's `autosize` in plugins/library/client.js: a set's text, an agent's own text, a skill's description, a subagent's fields) is measured at height auto with what holds it kept at its height, so the page never goes short for a moment: a page gone short has its view's scroll clamped by the browser at every input, an input method's every composing step included, and the guard's putting it back pulled a textarea taller than the view to one of its edges (#2636, `library-ime-scroll.test.cjs`).
- A box that scrolls inside a page keeps the wheel at its ends: wheeled past its top or foot, the page stays where it was (碳碳双键 on Discord, Requests' list on Usage). `holds` in app.js marks every box between the pointer and its `.view` that scrolls vertically and overflows (`.holds`), on `pointerover` and on each wheel, and app.css gives `.holds` `overscroll-behavior-y: contain` (the Mac's bounce stays, on the box). It is not one CSS rule for every box because Chromium (WebView2, magpie web) holds the wheel in a box told to contain even when it doesn't overflow, and in one that scrolls only sideways, so a short list or a wide table would stop the page. `.holds` is under `:where()`, so a rule that passes the wheel on still does (`.mchips` in a short window, #833). The page itself (`.view`) and the document chain as before. An engine with no `overscroll-behavior` (Safari 15, macOS 12's WebKit until Safari is updated; Safari 16+, WebKitGTK and Chromium have it) gets the same from `compat.js`: a wheel over a `.holds` box at its end in the wheel's direction is cancelled, so there the Mac's bounce at the box's end is lost. A guard in `inner-scroll-contain.test.cjs` builds every rule in every stylesheet under assets that scrolls a box vertically from its own selector, fills it and points at it, and fails naming the file and selector of one that doesn't hold the wheel (a rule that sets `overscroll-behavior` back to auto, or a box `holds` doesn't reach). See `inner-scroll-contain.test.cjs`.
- An agent's row says only what its switch doesn't (keshen754041 on X). The line under its name (`connectLine`, `connectSaid`, `STALE_SHORT`) has no "Connected ·" or "Not connected ·": a connected row gives its detail (how many models in its `/model`, the tiers Claude Code switches, what to reopen) and one not set up what it is on now. Words a switch can't say stay: a changed config, an error, a sign-in to fix, a restart pending. The line over the list (`agentsLead`) shows only as the welcome, while no agent is connected. The agent's logo and its model's in the chip beside it both stay, the same logo twice included (Codex on a ChatGPT model): the reporter asked for that pair to be kept. `agents-quiet-status.test.cjs` holds this.
- The Agents page has a search (`#agQ` in `#agHead`) in the window once it lists 8 agents or more, never in the panel or on the Other computers tab. It finds an agent by each word of its name or id, spaces, dots, dashes and case aside ("claudecode", "gemini cli"), folded and hidden ones too, in one list in the page's order: the ones in use, then those not set up, then the hidden ones, each drawn as it is in its fold. While it has words there is no fold, no Show more and no Manage bar, and rows neither drag nor move with Alt+Arrow, since only some of their neighbours are in view. With none it says "No agent matches “…”" (`#agNone`). Escape empties it, and again leaves it; ⌘F (Ctrl+F) reaches it through `findHere`. Beside the sidebar it is in the title bar like Settings' search; with the tabs across the top `.ra-head` moves into `#agHead` and the search sits at the tabs' end, held at the top on Settings' frosted strip as the list scrolls, and below 560 points on a line of its own. app.js's `agentsBox` shows the box and imports `agentsearch.js` the first time it does, which finds (`agentsFound`), so the core carries only the box. `agent-search.test.cjs` holds this.
- An agent's model list (`openAgentModels`) shows every model by default; an agent with none shown can't connect and says so (AllHiddenError opens the list), so the default stays and a saved list is never changed. In its rail of providers (more than two providers, 600px or wider) each row has a tri-state tick at its end (`.am-rk`, `role=checkbox`, `aria-checked` true, mixed or false): a click shows or hides every model of that provider without picking it, a model in use staying shown as Hide all keeps it; *All providers*' tick is the foot's Show all / Hide all, asked twice (coolAndyHe on X, `agent-models-provider-ticks.test.cjs`).
- An agent's model list goes by provider or by maker (*By provider* / *By maker* beside its title, kept as `magpie.agentModelsBy`; elis_pina on X). By maker, the routing groups stay first, then a server of the user's own (a `KindLocal` preset such as Ollama or LM Studio, or a Remote magpie: the model's `server`) keeps its models under its name as by provider (maohy915 on X), and every other provider's models stand under their maker, in the provider editor's order of makers and the newest first. Either way each group's models go by the day they came out, the newest first, Other's by the name shown as the editor's (quentin_hsu on X), unless the user dragged an order (`agentGroups`, `released`; elis_pina on X) (`makerGroups` in [`modelorder.js`](../../internal/gui/assets/modelorder.js), from each model's `maker`, the editor's `modelMaker`); a row draws its provider's logo and name, the rail's first row is *All makers*, a maker's tick shows or hides its models of every provider, and a search also matches a maker's or a provider's name. The Order view hides the choice. A Remote magpie's own routing groups (its list's `magpie_by` is `routing group`, `catalog.ByGroup`; `Entry.RemoteGroup`, the model's `route`) stand with the routing groups, by maker and by provider alike: a group of their own named *Routing groups · <the Remote's name>*, right after the user's own and before every other, drawn with the fan and no maker's logo, its tick taking out that magpie's groups alone, and the Order view's row saying whose it is (maohy915 on X: they were among the makers). They keep the Remote's name as their `group`, so what is shown and the order go by that provider as before; the field picker and connect still list them under the Remote. The Remote's editor draws them first under *Routing groups* (`modelOrder`). A Remote magpie's models a server on that computer runs (its list's `magpie_local`, `Entry.LocalServer`; the model's `local` with `runBy`, the server's name there, and `runIcon`, its logo) are a group of their own the same way, by maker and by provider: named *<the server> · <the Remote's name>* ("Ollama · Office"), with the server's logo, right after the user's own local servers' groups (the model's `local` without `runBy`), else right after that Remote's group, its tick taking out those alone, and the Order view's row saying whose it is (maohy915 on X: 远程magpie中Ollama的还没有单独列出). The Remote's editor draws them after its routing groups, under the server's name, not among the makers (the editor model's `local`). `TestAgentModelsSayTheirMaker`, `TestAgentModelsSayTheirServer`, `agent-models-by-maker.test.cjs`, `agent-models-other-by-name.test.cjs`, `TestRemoteGroupsSayTheyAreGroups`, `remote-groups-apart.test.cjs`, `TestRemoteLocalModelsSayTheirServer`, `remote-local-apart.test.cjs`.
- A model picker never drops a routing group without a word. A field gets the user's groups its options lack as `unserved` (`unservedIn` in [`agent_models.go`](../../internal/gui/agent_models.go), each with the value the agent's picker takes it as, `group/<id>` or OpenCode's `magpie/group/<id>`, and `provider.UnservedGroups`' why). A group is named as the agent's lists name it (`Group.Ref`): a found group the user saved as theirs is `auto/<model>`, so a picker offering it has no grey `group/auto-<slug>` twin saying the agent can't use its models, and picking one taken out of the agent's list puts that id back (#9362, leohxj, JJasonSun; `TestSavedFoundGroupIsOneRowInEveryPicker`), and `unservedRows` in app.js lists them last in the Routing groups section, the why as the row's note in the page's language. One the gateway can't serve now is greyed (`.unserved`, `aria-disabled`) and a click picks nothing. One only the agent's own lists leave out (`pick`) is picked as any other: `setPick` first sends `POST /api/agent-models/{id}` with `show` (`provider.ShowFor`), then sets it (@CHENGJIAHEGOXIS on X: DeepSeek-API-Agents was in no section of Codex's picker). Neither has a favourite star. `TestModelFieldSaysWhichGroupsItLacks`, `picker-unserved-groups.test.cjs`.
- Which of a provider's models agents list is one choice under its models in the editor, *In agents' lists* (`.lists-as`, the app's own menu; #2105): *All models*, *Hide those in a routing group* (`hideGrouped`) or *Only through routing groups* (`unlisted`). A save sends both, at most one of them true. `/api/providers` gives a provider with the middle one `leftTo` (each model that is listed only as groups, by `provider.LeftToGroups`, with their names): the chip's tooltip says which groups, and the Gateway page's Models leave it out (`gatewayModels`). `/api/state` gives such a model among `unlisted` with `grouped`, and a picker's search that finds it says which group to pick, only when that picker offers the group. `lists-as-menu.test.cjs`, `TestHideGroupedSavedAndSaid`.
- An agent's model list never drops a provider without a word either. A provider whose every model serves only through routing groups (its own *Only through routing groups*, `Provider.Unlisted`, or a group that lists alone, `Group.Unlists`) has none in the list, so `GET /api/agent-models/{id}` gives it as `left` (`agentLeftOut` in [`agent_models.go`](../../internal/gui/agent_models.go): its models, `unlisted` or the groups that keep it out as `by`, and `via`, the listed routing groups its models are used through: the user's own first, then those magpie found of a model the same on another provider, listed as the model, `auto/<model>`; three are named at most). One that hides its models in a routing group (`Provider.HideGrouped`) and has every one in a group is given as `grouped`, with the groups its models are listed as in `by`. [`agentleft.js`](../../internal/gui/assets/agentleft.js), imported beside the list's read, draws a row each in the rail (no tick, the routing groups' fan) and a section each after the providers with why, in the page's language; an unlisted or grouped one has *Open {name} in Providers*, which opens its editor in the window (from the panel, `window/main?view=providers&edit=<id>`, which `mainView` passes on). A search finds one by its name or a model's (Sec_211 on X: 0-onaiproxy and its copy, 16 models each, were in no agent's list with no word why). A copy (`provider.AddCopy`, the editor's Duplicate) doesn't take *Only through routing groups* from its original: it is in none of the original's groups, so it would be in no list and serve nothing. `TestAgentModelsNameProvidersLeftForGroups`, `TestAddCopyIsListed`, `TestMainView`, `agent-models-left.test.cjs`.
- A model picker never drops a provider kept to its agent's own sign-in without a word either. Claude's or Antigravity CLI's accounts with *Only switch {agent}'s sign-in* ticked (`Provider.KeptToAgent`) serve no request through magpie, so `Served` and `/api/groups` leave their models out, and a routing group's *Add a model* found none of agy's (Zaneyunlive on X). `/api/state` gives those models as `keptToAgent` (`provider.KeptToAgent`, `keptModels` in [`api.go`](../../internal/gui/api.go): the model, its provider and the agent, `KeptAgentName`). When a model picker's search finds one, the list ends with a line per such provider saying it only switches the agent's sign-in and how to use its models here, with *Open {name} in Providers* (the provider's editor; from the panel, the window's). The agent's own picker leaves it out, since there they are offered. The line and the unlisted models' (`keptNote`) are drawn by [`picknotes.js`](../../internal/gui/assets/picknotes.js), imported the first time a search wants one. The Providers row says *only switching {agent}'s sign-in* in place of its model count (`keptTo` on its `/api/providers` row). Not covered: an agent's model list (`openAgentModels`) has no row for such a provider. `kept-agent-picker.test.cjs`, `TestProviderRowSaysKeptToAgent`, `TestClaudeSwitchOnlyServesNothingAndStillSwitches`.
- Every Advanced fold, a page's and an editor's (and an editor's More endpoints), is made by `advFold` in app.js, which plugin pages and lazily imported scripts call as a global; index.html's own folds carry its `adv-fold` class. One rule set in app.css (`.adv-fold`) lays them out: a block, its summary on a line above what it folds; on a page what it folds is a `.list` card as wide as the cards above it, and in an editor an `.inner` grid starting where the fields do (`--ed-at` from `edAligned`). Each opens when a value isn't its default or as the reader left it. billion-context's had been hand-made with the Library toolbar's inline-flex `.lib-more`, so its summary sat left of its content (the owner, 11-27). `adv-fold-builder.test.cjs` fails on a fold or an Advanced summary made by hand, or a summary chevron drawn outside `.adv-fold`; `adv-fold-layout.test.cjs` opens every fold on Settings and the Library's billion-context, Memory, subagent and rule editors, in both engines, every language, 1180 and 420 wide, and measures each: displayed as a block, its summary's foot above its content, and on a page its content's edges within 1px of the card beside it.
- There are no native `<select>` elements and no colored left-border stripes. State is shown with a dot or a swatch. A dot never says good or failed by colour alone: a failed state's dot is the same box drawn as an x (`--x-mark`, a mask over its red, scaled 1.5 so it reads as heavy as the round dot), since red and green dots read as one colour to a red-green colour-blind reader (coolmantou on Discord). That holds for Test models (`.tdot`), an agent's status line (`.ag-dot`), the check-in (`.ci-dot`), the request ledger (`.led .st .dot`), Routing's tries, steps and preview (`.rt-req`/`.rt-probe`, `.rt-steps`, `.ps-dst`) and a Library server's health (`.lib-health.err`); see `status-dot-shape.test.cjs`.
- What the window shows can be selected and copied, its controls and chrome can't, as in a Mac app (Outvi V on Discord: nothing could be copied into a bug report; tmr11235 on X: names, versions and errors could not be selected). The body stays `user-select: none`, and `:where()` rules after `body` in `app.css` make a page (`main.view`, a plugin's page too), a dialog (`#modal .dialog`) and the status pill (`#status`) text as a whole, so every name, version, id, path, error and status line in them can be copied. The chrome around them stays unselectable: the title bar (`header.top`, which drags the window through `--wails-draggable`), the sidebar, menus and tooltips appended to the body. Inside a page every control stays unselectable with what is in it: buttons, labels, summaries, tabs and tab lists, menus and their items, options, switches, sliders, separators, segments, anything draggable, grips and handles (any class with `grip` or `handle`), icons. A row or card that is `role=button` but is not a `<button>` (a plugin's card) keeps its words selectable. All of it has no specificity, so a view's own rule still decides, as a list being sorted or a blurred value does; a field stays selectable. A click that ends a drag across words, or a double-click selecting one, in a row that opens on a click opens nothing (`wordsDragged` in `app.js`, one capture listener before every row's own); a plain click, a click that only clears a selection, and a click with words selected elsewhere still open it, and a button, link or field keeps its click. A row that folds at a click (`[role=button][aria-expanded]`: Routing's providers and headings) selects no word on a double-click, as the second click is there to fold it back (chen on Discord); a drag across its words still selects them, and the rows inside it keep the double-click. See `user-select.test.cjs`, `select-names.test.cjs` and `fold-double-click.test.cjs`.
- The tray panel is as tall as the tab showing, from `panelMin` to `panelMax` and the screen's room (`panelFrame` in [`textsize.go`](../../internal/gui/textsize.go)), and shrinks as well as grows: `fit` in [`app.js`](../../internal/gui/assets/app.js) lays every tab out to measure the one showing and asks `/api/window/fit` for its height. A section of `#view-agents` is counted for the tab its id is mapped to in `fit` (the Agents tab's list, the Artifacts tab's newest artifacts, `#panelArt`, a tab a right-click on it turns off, `panelArtHidden` in [artifacts.md](artifacts.md), and each other tab's section); one left out of the map is counted for every tab. A tab picked glides the panel's edge there (`TAB_GLIDE`, 240ms on app.css's `--ease-out`; a jump under reduced motion), which `glidePanel` carries out by the tray icon: on the Mac the system animates the frame with its top edge under the menu bar, elsewhere `stepGlide` sets the size a frame at a time through `sizeOpenPanel` ([`panelrefit.go`](../../internal/gui/panelrefit.go)), which on Linux places the panel by the icon again. On Windows every refit of the open panel (the fit, each glide step, a text size) keeps the place the tray gave it as it opened, its centre and the edge by the taskbar held inside the work area (`panelRefit`, `TestPanelRefitKeepsItsPlace`, `TestOpenPanelRefitsInPlaceOnWindows`): asking the tray for the icon's place again moved it, since an icon in the taskbar's overflow flyout is put flush right as it opens and over the flyout's arrow once the flyout closes (jiangshangmuyun on X). It was held at the tallest tab's height (#124) until a short tab sat over empty room once a tall one had been opened (refeccd on Discord). See `panel-fit-tabs.test.cjs`.
- The Usage page's cards and the tray panel's Allowances tab share one order, `settings.UsageOrder` (`byUsageOrder`). In the panel a balance-only card stands where that order puts it, and balances next to each other share one *Balances* grid (`panelBalances`, #1510); none is gathered after the plans. The panel's *Arrange* (`panelArrange`) moves rows in it and hides subscriptions from that tab alone (`settings.PanelUsageHidden`); both save through `POST /api/usage/arrange`, which changes only the field it is sent, and the Settings save keeps both. Hiding is display only: a menu bar cell's card shows though hidden (`panelPeek`). The panel also leaves out what Usage › Overview hides (onkashiko on X: a card hidden in the main window still showed in the panel): a card whose `cardHideKey` is in `settings.UsageCardsHidden`, left out before `keyCards` puts a key's balance on its plan's card as on the Overview (a balance hidden leaves the plan's card without it, a plan hidden leaves its balance on its own), and the rows in `settings.UsageWindowsHidden` (`withoutHiddenRows`). A subscription whose every card the page hides counts as hidden in the foot and in *Arrange* (both from `panelPageCut`, in the Usage plugin's page.js, which every window loads), and *Show* there drops its cards from `UsageCardsHidden` too, since the panel follows the page. Only a setting makes *Arrange* call one hidden: a subscription left with no card for another reason is not, since its *Show* could bring nothing back (`gone` needs a card of it; FakeshadowzZ on X). The panel reads settings again each time it is shown (`loadBack`), so a hide in the main window reaches it with no restart. See `TestUsageArrangePanelHidden`, `panel-arrange.test.cjs`, `panel-page-hidden.test.cjs`, `panel-arrange-not-hidden.test.cjs`, `panel-hidden-balance.test.cjs` and `panel-balance-order.test.cjs`.
- The panel's Allowances tab folds what has nothing left behind "{n} at 0" in its foot (`quotaAtZero` in `app.js`, runking on Discord; the choice is kept in `magpie.panelZeroOpen`): a fresh reading whose every window is used up or held by one that is (`heldBy`, `provider.WithHeldWindows`: a week at 0% left holds the 5 hours at 100%), and whose balance, if any, is 0 or less. A vendor's group folds only when every account in it is at 0. With every one shown at 0, none folds: a lone account used up keeps its card, which says when it comes back. Not an account that goes on past its windows, by the rule of `provider.GoesOnCredits`: a window with `credits`, which only an account that holds some has, on a ChatGPT account whose *Use credits* is on, or a wallet turned on. *Use credits* itself says nothing of what the account holds: it is on until turned off, and taken for credits it kept every ChatGPT account in sight with its week used up (nb5p on Discord). A reset left to spend, a check-in and a failed or old reading keep a card in sight too. See `panel-zero-fold.test.cjs`.
- A balance card in the panel names its account under the provider's name, by the name the user gave it before the account itself (`panelWho`, which `panelQuotaCard` uses too), so two balances under one provider can be told apart (#2805, broven). A balance with no account is its provider's name alone. Hide accounts masks the account there as on an account's card, and a name the user gave it keeps its words (`.own-name`). See `panel-balance-user.test.cjs`.
- An allowance card can be hidden from Usage › Overview (whqtian_07012 on Discord: StepFun's plan wanted, its balance not). The card's "…" button at its head's end (`quotaCardMore`; jen_celeus on X looked for a way to hide OpenCode Zen's card, which has no usage to show, and found none), a right-click, or a long press on a touch screen (`quotaCardMenus` in `plugins/usage/page.js`) opens the app menu with *Hide from Overview*. The button shows as the card is hovered, at the head's end, with room kept for it either way (drawn over the end, it hid "Show the other accounts in brief", normalcoder_ on X; `usage-card-menu-room.test.cjs`); where nothing hovers it is always shown, drawn at 22px and taken at 44 on a phone; an account of a card with several says *Hide this account from Overview*, and a plan card carrying its key's balance (`keyCards`) also offers *Hide its balance from Overview*, which keeps the plan. Each is kept by its tray card id and kind (`cardHideKey`: `stepfun|balance`, `kimi|me@x|plan`; the card of one of a provider's keys by the key's fingerprint, `relay|<KeyID>|balance`, never the key's name, which a rename changed and two keys could share: ManTouMT, #9103, `provider.QuotaCardID`, `trayCardID` in app.js, so a menu bar cell of such a key in `settings.TrayUsages` is kept by it too (one an older magpie kept by the name is still drawn, `trayPick`, and listed in Settings as its own ticked row until unticked; kept with the fingerprint's, the card is drawn once); an entry an older magpie kept by the name, `provider.QuotaCardWas`/`trayCardWas` in `plugins/usage/page.js`, still hides the card, and the next hide or Unhide writes it as the fingerprint's; `TestQuotaHideKeyIsTheKeysFingerprint`, `TestTrayKeyCellIsTheKeysFingerprint`, `usage-key-card-hide.test.cjs`) in `settings.UsageCardsHidden` through the same `POST /api/usage/arrange` (`cardsHidden`), and kept by the Settings save. `overviewCards` leaves them out before `keyCards`, so routing, caps, the counting and the Accounts list never hear of it; the tray panel's Allowances tab, the menu bar's cells, tooltip and Windows' tray figure (`trayShown`), and `magpie tui`'s Usage page leave it out too (above, and `provider.ShownQuotas`). A cell naming an account takes its card the Overview still shows (its balance with its plan hidden); a cell following the account in use is left empty while that account's card is hidden, rather than moving to another. `settings.TrayUsages` keeps the cell, so it comes back with the card, and `POST /api/usage/arrange` wakes the menu bar (`onTrayUsage`) when `cardsHidden` or `windowsHidden` is sent, with no restart. See `TestTrayLeavesOutWhatTheOverviewHides` and `TestUsageArrangeWakesTheMenuBar`. Such a card's menu offers *Show in Overview*, not Hide again, since the "{n} hidden" line leaves it out while it shows. A "{n} hidden" line under the cards (`#quotaHid`, `renderQuotaHid`) opens them, each with *Unhide*, and *Show all* from two. The line is drawn in `--muted`, not `--faint`, so it can be read and found (3:1 or more), and while any are hidden every card's menu ends with *Show {n} Hidden*, which opens the line with the keyboard on it and brings it into sight on the menu's click (`openHidden`; yuu003348 on Discord found no way back). See `TestUsageArrangeCardsHidden`, `usage-cards-hide.test.cjs`, `usage-card-more.test.cjs` and `usage-hidden-way-back.test.cjs`.
- A provider with no balance or plan to read still has a card on Usage › Overview (Puremilk_chun on X: a Qwen (China) pay-as-you-go DashScope key had none, beside DeepSeek's balance, and no switch for it). `/api/usage` carries `providers`, the period's calls summed by the provider set up for them (`providerGroups` in [`usageapi.go`](../../internal/usageapi/usageapi.go); only providers set up now, switched on and shown, with a call in the period). `spendCards` in `plugins/usage/page.js` gives each one that has no card in `/api/usage/quotas` a card of its own (`withSpendCards`, taken by `renderQuotas`, `hiddenQuotas` and the table): its cost as the lead figure, as a balance is laid out (`spendRow`), then its calls and tokens; where no price is known its request count leads. No balance, window or track is drawn for it. It hides and comes back as any card does, under the kind `spend` (`qwen|spend`), and the table's row says `$0.013 · 3 calls` (`spendText` in `quotatable.js`). `renderUsage` draws the cards again when the summary's providers change (`redrawSpendCards`). See `TestSummarySumsCallsByProvider` and `usage-spend-card.test.cjs`.
- A card can be shown inside another provider's on Usage › Overview (FrankYa25198244 on X, after quota groups: a relay's quota source kept as a custom provider of its own, wanted on the card of the provider it pays for). The card's menu has *Merge into…* (not on a card made for others alone, a remote's or one account's part), a spend card's too, its figures then in a box like any other (长安 on Discord), which picks the provider in the shared provider combobox (`pickBound`, `provCombo`): every provider magpie has, from the Providers page's list or the one read in the background since the start (`knownProviders`), and every card's. It is kept in `settings.UsageBound` (from's provider id to the one whose card takes it) through `POST /api/usage/arrange` (`bound: {from, to}`; `to` empty takes it off; `bindUsage` refuses a provider bound to itself or to one bound on; the ones already on from move to to with it), kept by the Settings save and synced with the settings, trimmed and with the empty or self pairs dropped on load (`usageBound` in settings.go). It is display only: routing, keys, holds, alerts, quota history, the table, the tray panel, the menu bar and `magpie tui` keep each provider apart. `boundCards` (page.js) runs after `byUsageOrder` in `renderQuotas`: the source's cards go into the provider's, each source in a box of its own (`.subscription-bound`, `drawBound`) with its name, plan, rows, resets and curve drawn as on its own card, folded with the card; a provider with no card of its own gets one made where its first source stood (`made`), whose Hide hides the sources' cards. One level only, so a binding whose target is bound on, or a provider magpie no longer has, shows the source on its own. A target hidden hides its sources with it. The card then ends with what magpie counted of its provider in the period (`spendRow` of `usage.providers`; *Requests 0* with none), which a range picked draws again; the range no longer reads the allowances again when they are in (`loadUsage(false, true)`), since they follow each provider's own cycle. A source's box has its own menu (right-click or long press): *Show on its own* and *Hide from Overview*; the card's ⋯ lists *Show {name} on its own* for each. See `TestUsageArrangeBound`, `TestUsageBoundKept` and `quota-bind.test.cjs`.
- A balance that one of the card's windows already tells as its left is not drawn apart (FrankYa25198244 on X: a relay's balance and its curve beside its monthly quota group, whose left was the same $87.50). `balanceRepeated` (page.js) matches a single-amount balance against each window's `limit − amount`, or a wallet window's `balance`, at the balance's shown decimals and in its currency when both name one; a scaled figure ("1.2K credits"), several amounts (`balanceParts`), a failed read or a window told `apart` (Vercel's Token Pass beside its AI Gateway credits, both in dollars; tmr11235 on X) never match. `keyCards` drops such a balance, its split and its curve from the card as drawn (`withoutRepeat`, keeping `repeats` for `cardHideKind`), so the Overview, the tray panel and the table draw the windows alone; `boundCards` does the same for a provider's balance that a source bound into its card tells as a group's left, unless the provider has several keys whose sum needs it. The Agents page's account line draws its balance through `aqBalance` (page.js), which asks `balanceRepeated` too, and `magpie tui` asks `provider.BalanceRepeated`, the same rule. Display only: routing, the Providers rows' balance, alerts and the balance history read it as before. A balance that is other money (a ChatGPT account's credits, ClinePass, Command Code, Devin, OpenDesign, SenseNova beside their plan's limits) matches no window and keeps its row and curve. See `TestBalanceRepeated`, `TestQuotaLinesBalanceOnce` and `balance-repeated.test.cjs`.
- A card's quota rows can be hidden one group at a time from Overview (wangshaowei39 on X: Antigravity's Claude & GPT rows unwanted). A row's right-click or long press (`quotaRowMenuItems` in `plugins/usage/page.js`) adds *Hide {group} from Overview* to the card's menu, and the card's "…" lists each group. The group is a pool's or model family's name, else the window's (`windowGroup`), so a pool's 5-hour and weekly rows go together. Kept as `provider|group` in `settings.UsageWindowsHidden` through `POST /api/usage/arrange` (`windowsHidden`), every account of the provider alike, and kept by the Settings save. `overviewCards` hands the page a copy without them (`withoutHiddenRows`); caps, routing and counting read the full card; the tray panel, the menu bar and `magpie tui`'s Usage page leave the rows out as the page does. A card is never left with no row: a card with one group offers no Hide, and one whose every group is named shows all. The "{n} hidden" line counts the rows with the cards, each with *Unhide* (`hideQuotaRows`). See `TestUsageArrangeWindowsHidden` and `usage-rows-hide.test.cjs`.
- A quota window that counts only models its account was set not to serve is left out of Usage › Overview (cards and table) and the menu bar (Axel Burks on Discord). `provider.WithModelsOff` (in [`quota_models_off.go`](../../internal/provider/quota_models_off.go)) marks it `modelsOff` on the `GET /api/usage/quotas` and refresh replies: the window's own binding decides (`CountsIn`: its `Model` word, a plugin's model list, a pool's member windows), checked against every model the provider lists or the user picked, and the account serves a model when the provider's picks (only when the user made some) and its own list (`AccountServes`, a key by its `KeyID`) both allow it. A window of one model goes when that model is unchecked; one several models share goes only when every one is, and a pool's own window only when every member window goes, so a member bound to no listed model keeps its pool (plugins#1891: agy-cli's Orchestrator (Argon), a model the provider doesn't list, was left alone of its Gemini pool and the menu bar showed it in the pool's place; `TestModelsOffKeepsAPoolAMemberStaysIn`); a window with no model link (the account's own 5 hours, a balance) or one whose binding matches no listed model stays, as does every window of a provider set to *Usage only* (`ServesNone`, kept for its balance and usage alone; TonyRL on Discord), another magpie's card or a key card whose name two keys share. `withoutModelsOff` in `plugins/usage/page.js` drops them before the user's hidden rows (`withoutHiddenRows`), so the Overview and the tray panel leave them out. An account left with no row and no balance (`modelsAllOff`) keeps its line beside another of its provider that is shown, saying *No allowance reported* (`besideShown`; BKDL888 on X: three WorkBuddy AI accounts, two on the Overview, the third gone with its Credits while the others had the free model's own window). So does one whose reading told no window at all (`quotaSilent`), in the cards, the table and the tray panel; alone, or beside accounts the user hid, neither brings a card to the panel, nor an all-off one to the Overview. A provider never goes for it: when every card of a provider would be left with no window, balance or error, none of its windows is marked and the cards are drawn whole (`keepEachProvider`; FakeshadowzZ on X: Devin's day and week count every model but its free ones, and an account serving only free ones lost its one card from the panel, the Overview and the menu bar), while an account beside another of its provider that still shows loses its windows and keeps its line. What a provider's accounts have together is worked out from those cards, so an account counts toward a window only while it serves one of its models, and one that told nothing is said as having no data for each window (`without`), never as one that couldn't be read: the "All N accounts" strip on the Overview and in the tray panel (`mergeQuotas`) and a provider's row in the Overview's table (the accounts' mean); the native menu bar's text and tooltip read `provider.ModelsShown`. Nothing else filters: the provider editor, routing, caps, alerts, the quota history and `magpie tui` read the whole card, and nothing is counted as hidden. The Routing page's group and fold rows (`groupQuota`, `foldQuota` in `plugins/routing/client.js`) read the whole cards too, so an account that doesn't serve a model still counts there; a fold of seats keeps only the windows of its seats' model (`seatCard`). See `TestModelsOffRule`, `TestWithModelsOffByAccount`, `TestWithModelsOffKeepsTheProvider`, `TestWithModelsOffKeepsUsageOnly`, `usage-models-off.test.cjs`, `usage-models-off-all.test.cjs` and `usage-accounts-all-shown.test.cjs`.
- An account turned off or paused in its provider's list is not one left to spend (蛋仔 on Discord: a ChatGPT Plus account in use and three Free ones turned off, and the tray panel listed all four under "All 4 accounts · 30 days · free"). `provider.WithAccountsOff` (in [`quota_accounts_off.go`](../../internal/provider/quota_accounts_off.go)) marks such a card `off` on the `GET /api/usage/quotas` and refresh replies, after `WithModelsOff`: an account is off when every saved login of its name (`cardLogins`, matched as `cardsToldPeers` matches them) is neither in use nor turned on, or is paused, the rows the provider's editor greys. A card with no login here (a key's, one another magpie told) is not known to be off and stays unmarked, and a provider whose every card would be marked is marked nowhere and drawn as before (`keepEachProvider`'s rule). The tray panel's Usage tab leaves an off card out, its rows, count and strip, unless a menu bar cell asked for that card (`panelPeek`). The Usage page still lists it, as the provider's list does, but the accounts' strip (`quotaAll` in `quotaall.js`) sums only the others and heads them "{n} accounts in use", its tooltip saying how many were left out; with one account in use there is no strip. The Usage table's row of a provider's accounts (`mean` in `quotatable.js`) is the mean of the accounts in use. A routing group's line (`memberCards` in `plugins/routing/client.js`) leaves it out too. A group held to some of a provider's accounts (`Group.Accounts`), or whose members of that provider are each pinned to an account, has its line and its Tokens row drawn from those accounts' cards alone, as the gateway holds it (`heldCards`, a card tied to its account by its user or key through `groups.accounts`' `user`); a card tied to none of them stays (abcd___1 on Discord, `routing-group-held-accounts.test.cjs`). The native menu bar is untouched: its cards are the ones the user picked, and the in-use `|*` card follows the account in use. See `TestWithAccountsOffMarksTheAccountsTurnedOff`, `TestAccountsOffRule` and `usage-accounts-off.test.cjs`.
- A client in the Usage page's Agents list can be hidden from that list (ikunbots on X): its row's "…" button or right-click opens the row menu with *Hide from this list*, saved by client id in `settings.UsageAgentsHidden` through the same `POST /api/usage/arrange` (`agentsHidden`), and kept by the Settings save. The ledger, the totals and the chart still count a hidden client. A "{n} hidden" line under the list opens them, each with *Unhide* (`hideUsageAgent`), and while any are hidden the row menu ends with *Show {n} Hidden*, which opens it as the cards' does (`openHidden`). See `TestUsageArrangeAgentsHidden`, `usage-agents-hide.test.cjs` and `usage-hidden-way-back.test.cjs`.
- The Agents list folds the clients that are small and idle into one *Other* row at its foot, with no setting (WJaunita45604 on X: dozens of randomly named test clients of ~10K tokens each, every one a row laid out again at each refresh, made the page crawl). A client not hidden folds when it is past the 5 with the most tokens, under 1% of the period's tokens, and either made no call in the last 3 days or is past the top 20 (`usageFoldAgents` in `plugins/usage/page.js`); two or more fold, or none do. The last call is the agent group's `last` (`usage.Group.Last`, set by `summaryCounts.add` and `direct`); a group without one is not idle. Other's numbers are the folded groups' sum (`usageSum`), so every total stays exact. It opens with a click, Enter or Space (`aria-expanded`), the page left where it is, and draws the folded rows, each with its own actions, 100 at a time with *Show {n} more*; closed, they are not drawn at all. With 400 clients a redraw took ~30–54ms in Chromium and ~45–66ms in WebKit; with them folded, one frame (~13–20ms), as with none (`usage-fold` probe, N=400 and 2000). See `TestSummaryAgentsSayTheirLastCall`, `TestLoggedSummaryAgentsLastCallMovesOn` and `usage-agents-other.test.cjs`.
- Usage › Overview's Agents, Models, Accounts and Gateway keys lists each fold under their heading (#2378): the heading is a `.fold` button with its chevron, as on the Gateway page, and the click doesn't move the page (`backToReader`). What is folded is kept per viewer in localStorage `magpie.usageFolded` (`mountUsageFolds`, `showUsageFolds`). The totals leave the cache out, as before, unless the tokens tile's label, a pop-up button (`usageTokensPick`, the app menu), is set to *With cache*: then the tile, the chart and every row's count and share add cache read and written (`usageTokens`), and the tile says the cache's count; kept in localStorage `magpie.usageWithCache`. The Sessions tab counts by the same pick (#2591): its tokens tile carries the same label pop-up and says the cache's count, and the list's rows, the projects and models bars and pickers, the day chart (whose day and week buckets carry the cache's counts), the calendar and the top sessions read `usageTokens` too, the top list ranked again by the count shown (`sessTokens`, `sessSums`, `renderSessChart`, `renderSessTop`); a pick made on that tab refreshes the tab, not the Overview. The per-session median and p90 stay counted in and out (`Stats.Overview`). The account cards' whole-window estimate follows the same pick (Anotiaww on X): with cache, it adds the cache read and written that magpie routed in the window, scaled by the same share used, and says so (`holdsLine`, now in the Usage plugin's `page.js`, redrawn with the cards when the pick changes; `quota-holds.test.cjs`). The Requests tab's total already counts every token (`allTokens`). A token line in parts (the Requests strip's Tokens card, the Overview's and the Sessions tab's tokens tiles) wraps between its counts and keeps each whole (`usageParts`, `.parts`); only a count wider than its card on its own is cut. See `usage-overview-fold.test.cjs` and `sessions-cache-tokens.test.cjs`.
- A click on a row of the Usage page's Requests (or Enter or Space on it) opens that one request on a page of its own, `#ledReqPane` in place of the list, not Routing (geesehowardt7 on X; `ledReqOpen`, `renderLedReq`): Requests ‹ or Escape goes back to the list where it was left and to its row (`ledReqClose`), and leaving the page closes it (`ledLeave`). The page heads with the model and status, then `ledDetail`: time, agent, source IP (`client_ip`; a loopback address is "This computer", a gateway row older than the field "Not recorded"), requested, provider, account, sent, served, effort, then status, error, duration, tokens, cost and the rest; Routing is the *View routing* link in it. A refresh keeps the page as it was opened (`usage-request-page.test.cjs`, `usage-ledger-detail.test.cjs`).
- A request's details in the Usage ledger say its tokens at every width (#1839, `ledDetail`): "{i} in · {o} out · {r} cache read · {w} cache creation", 0 said as 0, with how much was written for 5 minutes and for an hour when it says so. A failure that spent nothing has no Tokens row. See `ledger-cache-tokens.test.cjs` and `usage-ledger-detail.test.cjs`.
- The requests magpie makes by itself (a routing classifier's, a web search's, an image description's) are told apart from the agents' on the Usage page (#1839): magpie's row among the agents and its rows in the ledger carry a "magpie's own" mark (`ownBadge`), an account's, key's or model's row adds "{n} by magpie itself" from the summary's `own`, and an account's card says how many of the period's requests were magpie's own (`ownLine`, drawn again once the summary comes after the allowances). See `own-requests.test.cjs` and `TestSummaryCountsMagpiesOwnCallsApart`.
- The Usage page's Allowances head ends in a Settings › link (`#usageToSet`, wired in `plugins/usage/page.js`) to Settings › Allowances, where how the allowances show and their alerts are set (the scattered settings audit after netube99 on X); it lights the Allowance display row (`#quotaLeftRow`).
- Opening the allowances is asking to see them (#1588, `quotasOpened` in `app.js`): the Usage page from the nav or its Overview tab picked, the window brought back to the front on the Overview, the tray panel's Allowances tab picked or the panel brought up on it, and a menu bar cell clicked each load `usage/quotas?asked=1`, as Refresh now does. An asked read makes the backend read every account again (`AskClaudeUsage`), so an opening within 30s (`QUOTAS_OPEN_GAP`) of the last asked read sends an ordinary read instead, which joins one on its way; Refresh now always asks, with `&all=1` (`loadQuotas("all")`, `AskEveryClaudeUsage`), so saved Claude accounts are read again too, as their cards' refresh reads them (#5380); an opening's asked read on its way doesn't take its place. A panel page loaded while it is put away (hidden, or without focus) doesn't ask. The timed refresh is unchanged and never asks. With *Refresh every* at Off (`usageOff`, the Overview's picker, kept in the browser as `magpie.usageEvery`) none of these openings asks (VIDDsys39 on X, with several accounts): each loads `usage/quotas?kept=1`, which shows what was read last and reads no account at all (`provider.LeftUnread`), in the window and the tray panel alike; Refresh and a card's own refresh read as ever. What the server reads by itself (the background refresh, routing, the alerts, the menu bar's number) is Settings › Allowances' to set, not this picker's. With the background refresh on (Settings › Usage › Advanced, `quotaEvery`), the tray panel's opening loads `usage/quotas?asked=1&open=1` every time instead, which reads nothing new and answers the background's last reading at once ([providers-accounts](providers-accounts.md), `quota_clock.go`); Refresh still reads now. See `allowance-open-read.test.cjs`, `usage-refresh-off.test.cjs` and `quota-background.test.cjs`.
- The Agents and Plugins pages read themselves again with no click (jimlee0824v2 on X). The window back (`loadBack`, on focus or `visibilitychange`) reads the agents' state, CLIs and installs as before, and on Plugins also what's installed and its sign-ins (`pluginsBack` in `plugins.js`: `/api/plugins`, `/api/providers`, and `/api/plugins/npm` for the installed npm names only, whose answer the server keeps ten minutes, asking npm again behind it and drawing its newer answer when it comes). It runs at most every 15 s (a full load or an action's read counts), redraws only when something changed, keeps the scroll, and doesn't run while an action or Check for updates runs, an editor or a row's question is open, a dialog or menu is up, or a field of the page has the focus. Agents opened from another page reads the agents again (`loadBack`) when their last read (`load.at`) is over 15 s old or a plugin was added or removed since (`agentsStale`). Neither ever runs the rescan or a fresh npm check; the header's refresh and Check for updates still do. See `page-reads-again.test.cjs`.
- On Plugins › Installed, Check for updates sits in the bar over the list, left of Origin, and the bar is held at the top while the list scrolls (chen on Discord: at the foot it was a long scroll away and moved with the list). `instCheck` in `plugininstalled.js` makes the button once and changes it in place, so a check never redraws the bar: it is `aria-disabled` while asking, never `disabled`, to keep the keyboard's focus, and its width is held so nothing beside it moves. The bar is drawn for one plugin too when npm or its git repository can be asked about it. See `plugin-check-updates.test.cjs`.
- A window or panel shown again lays out only what changed (Fishking Li on Discord: on Windows the panel hitched as it opened, and the window opened from minimised came up wrong, then right). Each show reads the state (`loadBack`), and `applyPrefs` sets the language again; `translateStatic` writes a `[data-t]` label's text, a `[data-tt]` tooltip or a `[data-tp]` placeholder only where it differs, and so does the profiles' Save button, so a show with nothing changed no longer lays out the whole page anew. On Windows a window restored from the taskbar is never drawn again on top of that, however long it was minimised: Wails hid its WebView2 controller as it was minimised and shows it as it is restored, and the redraw for a window long behind others (`frontRedraw`, `redrawShown`, from 12-04) hid it again and showed it 100ms later, a blank flash and a second read. A restore is a come-up (`frontUp`, `showCameUp` shows a controller Wails left hidden, as after `showMinimised`); only a window brought to the front after `behindLong` behind others is drawn again ([`frontdraw.go`](../../internal/gui/frontdraw.go), `TestAppWndProcRestoredAfterLongIsNotDrawnAgain`, `window-shown-keeps-labels.test.cjs`).
- The menu bar can show magpie's own totals beside the allowances (#1984): `usage:today` and `usage:7d` in `settings.TrayUsages`, offered after the cards in the same picker. `trayUsageCards` sums them with `usage.QueryPage(p, Filter{}, 0, 1).Sum` (the Requests tab's and the panel's cached ledger sum, gateway and session-file calls together) and asks no vendor when only totals are picked; `trayTotalCard` makes every token (in, out and cache, as `allTokens`), marked `Σ` so it doesn't read as the input, over the cost in Settings' currency (with *By provider*, `settings.CurrencyByProvider`, in the currency picked for totals, `TotalCostIn`: a sum of every provider has no one currency of its own; Settings › Usage › Advanced › *Menu bar currency*, `settings.TrayCurrency`, per computer through `KeepOwn`, sets the menu bar's and its tooltip's apart, `TrayCostIn`, while Bark's daily message stays in the totals'; the currency rows are drawn by `currencyprefs.js`, imported when Settings draws its usage prefs), `+` when some calls had no price, the cost row left out when none had one. The Mac draws them as plain cells, the bird beside them saying whose. A click opens the Requests tab at the period (`quotaView`, `?tab=requests&period=`) or the panel's Usage tab (`panelUseFocus`). No 3-day total: the Usage page has no such window. See `TestTrayTotals` and `tray-totals.test.cjs`. With *By provider*, the tray panel's Usage tab and the Requests tab show each cost that is one provider's in that provider's currency (`ledProv` in app.js): a ranking row and its line in the chart's tooltip, a model every provider of which sells in one currency (from `by.modelAt`), and the whole page while it is filtered to one provider (`Ledger.provider`, `usageapi.LedgerPage`); a sum, the chart's axis and a model served in both currencies are in the totals' (onkashiko on X; `TestLedgerSaysItsOneProvider`, `panel-currency-provider.test.cjs`). Settings › *Menu bar cost* (`settings.TrayNoCost`, on by default, on every OS, per computer through `KeepOwn`) turned off leaves the money out (BussanQ on Discord): `trayMoney` drops the total's cost and its count of unpriced calls before `trayTotalCard` and the no-card tooltip `trayIdleTip` see it, so the cards, their tooltip and the idle tooltip say the tokens and requests alone. A relay's or subscription's balance card is money itself and stays. See `TestTrayNoCost` and `tray-cost.test.cjs`.
- The tray panel's Usage tab ends in a heatmap of the recent weeks (eiyuuzaki2333 on X), after the chart and ranking so nothing above it moves: `panelHeatCard` in the Usage plugin's page.js, which shares its grid (`heatGridOf`) and tooltip (`ledHeatTip`) with the window's Requests-tab heatmap. It reads the same cached `/api/usage/heatmap` (gateway and session-file calls, so it can count more than the tab's totals) with the provider and computer picked, at most once a minute and again when the pick changes, and shows as many weeks as the card fits (8 to 53; about 25 at the panel's 440, 17 at 320). Its shades follow the tab's Tokens/Cost/Requests switch (`panelUseMetric`) with no new read. Weeks with no call show no card. `renderPanelUse` adds it only once page.js has run, and page.js draws the tab again when it loads. See `panel-heatmap.test.cjs`.
- Usage › Overview has a year in review (0x0717_ on X). Its entry at the top of the page stays available even for an empty period and folds down to a link for the rest of that year. It uses the totals' colors. With allowances on a desktop, the year, counts and actions share a single line above the cards. On a phone the play button keeps its full height. January opens on the year just ended. The chart button beside Play recap opens the compact sheet when the period has calls (`recapButton` in the Usage plugin's page.js). It imports `plugins/usage/recap.js` on its first press, which opens a sheet from `GET /api/usage/recap?year=` (`usageapi.RecapOf` in [`recap.go`](../../internal/usageapi/recap.go)): the year's calls, tokens and cost, the days with a call and the busiest of them, and the five models, agents and providers with the most tokens, with where its calls begin and end (Jan 1 only when they did). Those lists come ranked and cut both ways, without the cache's tokens and with them (`with_cache`), and the sheet draws the ones that match how the page counts tokens (#10722). The tokens tile says the cache's tokens beside the input and output whether its total counts them or not, and is labelled *tokens with cache* when it does, since the tray panel's total always counts them and its 30 days could read as more than the year (Sheldon43725597 on X). Every call the page counts is in it, the Overview's All, whichever way its switch is set. The sums and lists are one Requests-tab read over the year (`LedgerPageContext`, limit 1), the days the cached heatmap's; days before the heatmap's 53 weeks (the year before, read in January) come from ranges of 60 days at most, whose points are summed by date: a day each, or an hour each when the range is one day (#10721). The year before is offered beside this one once it has a call in the heatmap's weeks. A year picked in the sheet whose read outlives it doesn't open it again (`open` in recap.js). The sheet can open the full recap on the year it shows. A year with no call says so, and a year none of whose calls has a price shows no cost tile rather than $0. See `TestRecapOfAYear`, `TestRecapDayBeforeTheHeatmapIsOneDay`, `TestRecapRanksWithAndWithoutCache` and `usage-recap.test.cjs`.
- Play recap opens [the player](../../internal/gui/assets/plugins/usage/annual/open.js), also reached from the top of the tray's Usage tab (`mainView`, `tab=usage&recap=1`). The tray invitation runs from December 21 through January and can be dismissed for that year. Overview shows active days and the number of model IDs after a successful read. Only opening it loads its modules, typeface and a year of data. Text in the player follows the chosen interface face and weight. In the Mac window the player takes over the title bar. Its Back button clears the traffic lights at 96pt and the row is centred at 26pt even when text is enlarged. The player gets the window type from [the host page](../../internal/gui/assets/plugins/usage/annual/shell.js) since its styles are in a shadow tree. The entry, loading view and player respect reduced motion in Settings or the operating system. Early macOS 12 WebKit has no native dialog. The player keeps focus, Escape and the sheets' backdrops inside its own view there (`prepareDialog`). Audio starts on a gesture. One score runs across automatic page changes. The player owns the request, sound, animation frames, observers and recorder until a different year is picked, Usage is left or the dialog closes. No background poll asks for a recap.
- The player's `GET /api/usage/recap?year=…&story=1&tz=…` reads [one paired ledger](../../internal/usage/year.go) through the viewer's last day, with daily call, token, price and MCP totals. The [monthly and annual rankings](../../internal/usageapi/year.go) cut the largest five by tokens after ranking both ways. Top choices count calls grouped by recognized name. [Session activity](../../internal/sessions/year.go) counts tools, skills and active hours in the host calendar. The busiest three hours can run past midnight. MCP probes can overlap session tools. [Memory](../../internal/memory/year.go) contributes only retained counters. A missing source supplies no preference or price. No accounts, private labels, conversation text, memory text or paths go to the player.
- The [yearly routing comparison](../../internal/gui/usage_story.go) observes the final gateway calls in that same pass, after date and clear filters. It uses [the Routing page’s comparison](../../internal/gui/group_savings_read.go) for each call, including cache and peak rates, against the priciest eligible member of its current group. Only daily sums and counts reach the player. Missing prices contribute to neither cost. More expensive calls reduce net savings. The [running balance](../../internal/gui/assets/plugins/usage/annual/routing.js) and the optional share field appear from one cent of net savings on a readable ledger. The amounts are estimates at model prices. The cache switch affects the displayed token count alone. General’s Routing savings setting applies. See `TestYearStoryRouting` and `usage-annual.test.cjs`.
- The poster, its text and its clip use the same [field choices](../../internal/gui/assets/plugins/usage/annual/composition.js). The poster uses its own typeface so a local font choice leaves the exported layout intact. Cost is estimated in USD. Tokens start with input and output, with cache reads and writes optional. On the yearly poster the [ring](../../internal/gui/assets/plugins/usage/annual/print.js) traces the months in order. Relative token volume shapes the outline, monthly spending shapes its folds, and the distribution of tokens within a month affects its tilt. Hiding a field also removes its effect on the drawing. No account identifier or random seed enters it. The same strokes are the target of the last transition, the still and the first and last frames of the loop. The browser downloads locally. The desktop uses the window's PNG handler and [a desktop-only video save](../../internal/gui/usage_video.go) with a fixed destination, size limit and exclusive creation. No upload or automatic post. The sessions get a minute (`storyActivityMost`): after it the answer carries `activityPending`, the pages and the settings leave the sessions' figures out and say they are still being read, and the one read of the day goes on for the next opening. See `TestYearStory`, `TestYearStoryOpensBeforeSlowSessions`, `TestRankYear`, `TestActivityThrough`, `TestActivityBetween`, `TestYearVideo` and `usage-annual.test.cjs`.
- The tray's icon is the bird alone where the bar's other icons are glyphs: the Mac's menu bar takes `tray.png` as a template image, and a Linux bar (StatusNotifierItem `IconPixmap`) gets the same silhouette in one colour on transparency (`trayIconFor`, `linuxTrayIcon` in [`trayglyph.go`](../../internal/gui/trayglyph.go)), so a bar that tints its icons by their alpha tints the bird, not a tile (ylorn on Discord). A bar that doesn't tint shows it light, or dark when the portal's `org.freedesktop.appearance` `color-scheme` prefers light (`traySchemeLight`), and it is drawn again when that changes (`watchTrayScheme`). No `IconName` is set: a host that found a `-symbolic` name and drew it untinted would show a black bird on a dark bar, with no pixmap to fall back on. The bird is drawn for each size a bar shows it at, not scaled down from one: its belly's ring, 0.6 of a unit of the 44-unit drawing, was a quarter of a pixel at GNOME AppIndicator's 16px and vanished (everyxlol on X). `build/icon/gen.go` hints it (`hinted`): the bottom and the belly's right edge moved onto pixel edges, the rim round each hole widened to a pixel at least (a 32nd of the square from 64px), measured in from the outline by a distance transform, and under 32px the tail's slits filled and the coverage sharpened. Linux gets `traylinux/bird-<n>.png` at 16, 20, 22, 24, 32, 40, 44, 48 and 64px, the bird at .9 of the square: once the item is up, `setTrayBirds` ([`traytip_linux.go`](../../internal/gui/traytip_linux.go)) puts them all in `IconPixmap` in straight ARGB (Wails sends one pixmap, its colour premultiplied, which dimmed soft edges) and sends `NewIcon`, so GNOME takes the 16 (32 at 2x), KDE and Quickshell the nearest, and XFCE and waybar the largest, scaled, so they get the 64 unhinted (#8629). The Mac's `tray.png` (22pt at 2x) and its flap frames have the same rim but are moved up or down only (`macHint`): with the belly's edge on a pixel edge too, the frame whose tail swings furthest is a column over 18pt (`TestTrayIconSize`). The app's tile has the same rim under 64px too (Windows' tray `.ico` and the Mac's small icon sizes). See `TestTrayBellyRingSolid` and `TestTrayPixmapStraightARGB`. Windows' tray keeps the app's coloured icon, unless a card is in the menu bar: Windows' notification area shows no text beside an icon, so the icon itself is the first card's figure (Benjaminliang_1 on X; `trayIconFigure`, `trayNumberIcon` in [`traynumber.go`](../../internal/gui/traynumber.go)). It is the first row of the first card whose first row is a percentage, used or left as Allowance display has it, through *Menu bar windows*' pick, its digits alone, drawn in Segoe UI Semibold (Go's bold where the font can't be read) at `SM_CXSMICON`, white on a dark taskbar and near black on a light one, as tall as fits with a pixel above and below, centred by its ink, and three digits narrowed into the square. A balance or magpie's totals are skipped for the next card; with none the icon is the bird. It is drawn again when the figure, the icon size or the taskbar's theme changes (`SystemThemeChanged` wakes the loop); the tooltip still says every card. Settings › *Tray icon number* (`settings.TrayNoNumber`, Windows' alone, on by default) keeps the bird when off. One icon is set for the current theme, not a light and a dark one: Wails' Windows tray shares one handle between them. Linux keeps its label and tooltip; the Mac its cells. See `TestTrayIconFigure`, `TestTrayNumberIcon` and `tray-windows.test.cjs`. With no cards in the menu bar the tooltip is magpie over today's total (`trayIdleTip`: every token, split into input, output and cache as the today card's tooltip is, then the cost and the requests), brought up to date with the cards' refresh; the tray's menu stays Open, the version and Quit. Wails sets the tooltip only on Windows: on Linux `setTrayTip` sets the StatusNotifierItem's `ToolTip` and sends `NewToolTip` ([`traytip_linux.go`](../../internal/gui/traytip_linux.go)), and on the Mac it is the status item's button's `toolTip` (`trayTipNative` in [`trayimage_darwin.go`](../../internal/gui/trayimage_darwin.go); NextCommit on Discord: no hover there showed anything). See `TestTrayIconPerOS`, `TestTrayIdleTip` and `TestMacTrayTipIsSet`. Every tooltip, the idle one, magpie's totals' and each card's (its use or what is left, the pace, when it resets, "as of …"), is in magpie's language, as the tray menu is: `watchTrayUsage` passes `trayLang(settings.Lang, systemLang)` to `trayCardsView`, `trayUsageCards` and `trayIdleTip`, whose words are in `trayWords` beside the menu's, and a change of language in Settings refreshes it at once (`onTrayUsage`). A window's name and an error are the card's own (yi_time on Discord: English on a Windows magpie set to Chinese; `TestTrayTooltipFollowsMagpiesLanguage`).
- The Mac's bird shows whether the gateway this process serves has requests in flight (normalcoder_ on X; [`traybusy.go`](../../internal/gui/traybusy.go), [`traybusy_tray.go`](../../internal/gui/traybusy_tray.go)). `counted` in [`busy.go`](../../internal/gateway/busy.go) calls `gateway.OnBusyEdge`'s hook only when the count of the agents' requests goes from 0 to 1 and back, so a request pays one compare, and an edge one non-blocking send; `Server.InFlight` reads the count with no lock. `runTrayBusy` steps `trayBusyState` on each edge and on the one timer a step asks for, and waits otherwise: a request over within `busyShowAfter` (300ms) never shows; past it the bird beats its wing in a loop, `trayloop/loop-00.png` to `loop-11.png` (`trayLoopBirds`, drawn by `build/icon/gen.go tray-loop`: one wingbeat whose first frame is the still bird's pose, so the loop has no seam), for as long as anything is in flight, hours included. A single flap and then a held pose, as it was first (v0.1.6972), went unnoticed (normalcoder_ again). The beat's pace follows the load, in three steps (`busyPaceFrame`: a frame 100, 70 or 50ms, a beat 1.2, 0.84 or 0.6s): by the replies' tokens a second (`paceForRate`: 30 up medium, 120 up fast), measured over a second at least (`busyRateEvery`) as a beat starts, from `Server.Output`, the gateway's reply tokens so far, the ended ones included, each reply counted once (`inflights.ended`, added under the lock that removes it, with each in-flight reply's `liveRow.tokens`, the live estimate the Routing page shows). Until a reply in flight has a known rate (none written yet, or a model whose tokens a byte isn't learned, `liveRateMin`) it is by the requests in flight (`paceForCount`: one slow, two or three medium, four up fast). Fast is the clamp: no load beats quicker, so many agents at once never strobe. What a beat costs is AppKit's: it draws the menu bar's item again, for each screen, at every image set, 3.4ms of CPU a frame on one screen and about 5ms with more (measured on an M-series Mac with macOS 27; huipeng on Discord saw 15 to 20% of a core), however the image is made, so decoding the frames ahead (`mpFrame`) doesn't lower it. So with more than one display drawn on (`screensOn`, read as a beat starts) a beat shows every other frame for twice as long (`trayBusyState.skip`): as long a beat, half the images. And while nobody can see the menu bar (`screenAway`: the screen locked, the main display asleep, or another user's session in front) the bird ends its beat and is still, as if the requests had ended; `runTrayBusy` asks at most every `busyAwayEvery` (3s) and only with requests in flight, so it beats again within that and `busyShowAfter` of the screen being unlocked. `busySettle` (2s) after the last request ends the bird beats on, so an agent's step between two requests doesn't stop it, then finishes its beat on frame 0 and is still. Under Reduce motion (Settings', or the Mac's `accessibilityDisplayShouldReduceMotion`, `systemReduceMotion`) it is held on `flap-04` (wing up, tail cocked: `trayActiveBird`) with no beat and no timer; Reduce motion is read as a beat starts and while held, not on each frame, so turned on mid-beat the beat ends first. It costs nothing idle: no timer runs between the edges, and while beating one timer a frame sets the frame (`birdBeat`) through `restBird`. A click's flap ends on `restFrame` and the menu bar's cards draw it, so a card or a click's flap keeps the beat's frame or the held pose. Settings › General › *Tray icon shows requests in progress* (`settings.TrayNoActivity`, this computer's own, on by default, the row the Mac's alone) stops the driver and unsets the hook, so nothing of it runs when off (`followTrayBusy`, through `onTrayBusy` from the save). Windows' icon (the app's tile or a card's figure) and Linux's tinted sizes have no beat drawn and stay as they are (#10936). A gateway another magpie serves isn't seen. See `TestBusyEdgesTellTheTray`, `TestOutputCountsEachReplyOnce`, `traybusy_test.go`, `TestTrayBusyHeldPose`, `TestTrayLoopFrames` and `tray-activity.test.cjs`.
- A Claude account at a used-up limit has a row on its card, on the Usage page and in the tray panel, whose Open ↗ opens claude.ai's Settings › Usage (`claudeResets` in [`app.js`](../../internal/gui/assets/app.js); ahz2ygnhjmIJ0E0 on X). Anthropic's limit resets are free, given now and then to some plans, and used only there, on the web, desktop or mobile apps, never from Claude Code ([support.claude.com 17007452](https://support.claude.com/en/articles/17007452-about-limit-resets)). Claude Code's own hidden `/limit-reset` (`POST /api/organizations/{org}/reset_rate_limits`, programs `cedar_ember` and `juniper_tide`) is a trial behind Anthropic's flags, and magpie never asks Anthropic itself with a Claude sign-in, so nothing is spent from magpie, unlike Codex's resets. The page shows whichever account the browser is signed in to. A card under its limit, with an error, or of another vendor has no row. See `claude-limit-reset-link.test.cjs`.
- A window's Pace is a number on its card's reset line (fflake33 on Discord): the share used less the share of the window gone by, in points, "Pace +12%" over an even pace and "−8%" under it, turned with the meter when it shows what is left, amber while more is used than an even pace would have (`quotaPace`, `paceLine`). The window's start is the gateway's, `startsAt` from `provider.WithWindowStarts` (its reset less its span, `QuotaWindow.Bounds`); a window whose span isn't known, with no limit, or a past cycle has none, and so has one whose use comes back bit by bit (`QuotaWindow.Rolls`: Synthetic's plan windows, whose `nextRegenAt` and `nextTickAt` are the next bit's, not the whole's; `TestSyntheticRollingWindowsHaveNoPace`), which had its line at the wrong place until 12-23. A window that tells no `span` has its length from its name (`windowSpan`): a number and a unit ("5 hours", "7d", "5 小时", "1 个月"), "…ly", or a period alone ("Month", "Per day", "每月", "本周", "今月"; ilren3km18ao on X: OpenKodo 0.3.4's "Month" and qwen-token-plan-cookie's "每月" had no Pace). A name that says no length (OpenKodo 0.3.5's "Plan") has none made up; the plugin has to send `span` (`TestWindowLengthFromItsWords`, `TestPluginMonthByItsNameHasAPace`). Settings › *Menu bar pace* (`settings.TrayPace`, off by default, hidden on Windows, whose tray shows no text but the first card's figure as its icon) puts the same number beside each figure in the menu bar and in its tooltip (`trayPace`, `QuotaWindow.Pace`). *Keep pace* in the menu of an account's meter ([`windowcap.js`](../../internal/gui/assets/windowcap.js), its own file, loaded at the first press, so the core script keeps its budget; the menu of the account's usage cap, `accountCapMenu`, is in it too, and turns the pace off where the row has no meter) holds the account by the same window's line, by the day in one longer than a day: the card shows it held, and when it goes on, by `aheadUntil`, which `WithWindowStarts` works out as routing does ([providers](providers-accounts.md)); a day away or less it says the time, further the day too. See `TestWindowPace`, `TestTrayUsagePace`, `quota-pace.test.cjs` and `window-pace.test.cjs`.
- Credits that run out before a window's reset, or with none (`runsOutAt`, `runsOut`), are said on the same line, "232.4 credits expire tomorrow 00:39 · in 30h" (`runsOutText`); in Chinese "过期于 {when}", as the reset is "重置于 {when}" (Dark_Modest on Discord). Within a week the words are amber, as a pace over is (`.quota-lapse.soon`, 百威 on Discord); further off they keep the line's muted colour, since every WorkBuddy credits window carries one. See `credits-run-out.test.cjs`.
- Settings › Usage › Advanced › *Allowance card details* (`settings.CardHide`, Yi_timeL on X, who found the cards cluttered) picks what a card's reset line shows beside the reset time, which always stays: the Pace number (`pace`), the whole-window estimate with its *not enough data* and loading lines (`whole`), that estimate's API price (`cost`; its tooltip still says it), the card's row of resets (`resets`, Yi_timeL again: 「能否加一个不显示重置卡的选项」), and a ChatGPT account's *Use credits* line (`credits`, Yi_timeL once more). Taken off, `resetsShown()` in app.js leaves out every resets row an allowance draws: the Usage card's with its *Use a reset*, the tray panel's, a used-up Claude account's line to claude.ai's resets (`claudeResets`), Providers' account meters (`accountQuota`), and what a card says of resets used by themselves (Yi_timeL a third time: the *Auto-use resets* lines stayed): those lines with *Last reset used* (`autoResetRow`, on Usage and in the panel, also in the panel's options folded to one line) and the switch beside an account in brief (`autoResetBrief`). The TUI's Usage page leaves them out too (`usageShown`). The *Auto-use resets* list in ChatGPT's provider editor (`autoresetown.js`) stays, which is where the switches still are, and so does the expiry notice (`ResetReminder`, server-side): hiding is what the cards show, not what magpie does, so it never turns auto-use on or off. `credits` taken off, `creditsRow` draws no *Use credits* line on the Usage card or the panel's, its folded options included; the account's ⋯ in ChatGPT's provider editor (`acc-credits`) keeps the switch with its two cases, and credits are spent as set. An Open Design account's *Use wallet balance* stays on its cards, as its switch is nowhere else. Unset shows every part, as before; `cardHide` in `settings.saveOwn` keeps the parts it knows, once each, in the card's order. `quotaWindows` and `holdsLine` read it as `cardHide`, and `applyPrefs` redraws the cards when it changes. The row is the app's multi-pick menu, saved when it closes (`cardDetailsPref` in `currencyprefs.js`), and opens Advanced when a part is off. The menu bar's own *Menu bar pace* is apart. With three or four parts named, the pick ends in … on a narrow row and its title holds the whole list. See `TestCardHideKept`, `TestCardHideKeptUnlessSent`, `TestUsagePageLeavesOutResetsTheAppHides`, `card-details.test.cjs`, `card-resets-hide.test.cjs`, `card-credits-hide.test.cjs` and `codex-auto-reset-settings.test.cjs`.
- Settings › *Menu bar windows* (`settings.TrayWindows`, StrikingRaw on X) picks which of a subscription's windows its menu bar card shows, keyed by provider id (every account of it, the in-use `|*` card too) and by window kind, not position: `trayWindowKind` names a window by its span ("5h", "1d", "7d", "month", "15m"), by `name:` its name when the span isn't known. Unset shows every window, as before; a pick none of whose kinds the card still has shows every window again (`trayShownKinds`), never an empty card. Only the bar's rows, the Linux label and Windows' icon figure are filtered; the tooltip still says every window. Every window shown is drawn, not the first two (jen_celeus on X: Antigravity's four windows, two in the bar): a card with more than two has them in columns of two stacked rows, `mpColGap` apart, the shortest windows in the first column, a third alone on its column's top line (`mpRows`, `TestTrayImageColumns`, `TestTrayEveryWindow`); the Linux label lists them all. One row draws in the menu bar's own font (13pt regular), two or more stacked rows in 10pt regular, both with digits of one width (`mpRowFont`, `TestTrayRowFont`; qingnianxiaozhe on X found the old 9.5pt semibold and 11pt medium heavier than Surge's and iStat Menus' figures beside them). The GUI learns the kinds from `trayKind` on `/api/usage/quotas` (`withTrayKinds`; model and aside windows get none). They are named after `provider.WithModelsOff`, on the windows the menu bar shows: a window of models the account doesn't serve is offered nothing, and the rest are named as the bar names them without it (plugins#1891: with the Claude & GPT pool off, Gemini's 7 days was "7d" to the bar and "7d:gemini · 7 days" to Settings, so picked alone it matched nothing; `TestTrayKindsFollowTheShownWindows`). The row lists a pill per ticked subscription with two or more kinds, opening the app's menu (All windows, then each kind), shown on Windows too, where the first card's pick decides the tray icon's figure; its code is in `traywindows.js`, imported when Settings draws, with the menu bar's other rows (`drawTrayUsage`). Per computer through `KeepOwn`. See `TestTrayWindowsPicked`, `TestTrayWindowsKept` and `tray-windows.test.cjs`.
- Settings' first draw shows the open tab and leaves the other tabs' parts for after it (`renderSettings(soon)`, `setDue`): some 4 ms of them at a time, from 250 ms after the draw and never while the page is still held (`#view-settings.set-wait`). What reads another tab's rows asks for the rest first (`setRest`): a tab opened, the search box, a sheet that borrows rows. A read that brings the open tab's rows goes through `setHold`, or they come in after the tab has shown. `settings-draw-once.test.cjs` watches both.
- A spend cap on an API key and a provider's budget show beside the subscriptions (Goodwu on Discord), not on the Providers page alone. `GET /api/usage/spendcaps` (`spendCaps` in [`spendcaps.go`](../../internal/gui/spendcaps.go)) lists each one set on a provider that is on: a budget per period (`BudgetsOn`, spent by `usage.ProviderSpent`), then each turned-on key's cap (`KeySpendCap`, spent by `usage.KeySpent`), with its window's reset, `held` at or past it and `unknown` when a budget's spend can't be read; the figures are the ones the Providers page and the gateway's hold use, and no vendor is asked. The tray panel's Allowances tab draws them after the subscriptions, before a Remote magpie's sections (`panelSpend` in `spendcaps.js`, imported the first time the tab draws): under "Budget" and "Spend cap", balance cards (`.pq-card.bal`) with the provider's logo and name (and the key's), spent "/ limit" in the cap's own currency (one typed in yuan in yuan, at the rate it was set at), `balanceMeter`, the period and the reset, `soon` when held. With caps and no subscription the tab stays; it is hidden only once both are read and both are empty. Settings' menu bar pick lists them after the subscriptions (`trayUsageOpts` in `traywindows.js`) as `spend:<provider>|budget|<period>` and `spend:<provider>|key|<key id>`; `trayUsagePicked` reads those from magpie's count with the totals (`traySpendCards`, never `trayAsk`), the card's figure is the share spent or left and its tooltip the amounts and the reset (`traySpendText`), and a click opens the provider's editor (`quotaView`). A cap taken off since it was ticked is no card. A renamed provider's ticked ids are not carried over, and Arrange doesn't list them. See `TestSpendCapsListOnlyTheOnesSet`, `TestSpendCapsRoute`, `TestTraySpendCapCard` and `panel-spend-caps.test.cjs`.
- Settings › *Menu bar Claude logo* (`settings.TrayAnthropicMark`, the Mac's alone, off by default; qingnianxiaozhe on X) draws Claude's cards in the menu bar with Anthropic's A\ mark in place of Claude's logo. `trayAnthropic` swaps a cell's icon when its card's logo is Claude's (`claude-color`, or a plugin's `claudecode-color`: `trayClaudeLogos`, kept as `trayCell.Logo`) for `trayAnthropicMark`, an SVG magpie draws itself, and marks it mono, so `mpGlyph` paints it in the bar's text colour like the other glyphs. Every cell's logo is fitted to 16pt (`mpLogo`), the size of other apps' menu bar glyphs (Claude's spark fills 16pt of its 24pt template): at 14pt the A\ read a size smaller than another app's A\ beside it (qingnianxiaozhe on X). *Menu bar logos* off wins: plain cells get no logo. The row shows on a Mac while logos are on and a ticked card is Claude's (a `claude` provider before the cards are read), two logos to pick from; its code is `trayClaudeRow` in `traywindows.js`. A change wakes the menu bar (`onTrayUsage`). Per computer through `KeepOwn`. See `TestTrayAnthropicMark`, `TestTrayAnthropicMarkSaved`, `TestTrayImageAnthropicMark` and `tray-anthropic-mark.test.cjs`.
- In Usage → Allowances, Trends → Cycle offers each account's own recorded cycle menu beside its curve (`quotaCurve`, `quotaRecordedCycles` in [`app.js`](../../internal/gui/assets/app.js)). The longest window (usually weekly) owns the menu; shorter windows are drawn over the selected dates with their own reset breaks. `/api/usage/quotas/history?days=45` supplies all retained readings, including remote cards. Completed cycles come from observed boundaries, not seven-day arithmetic; an early reset ends the previous cycle at the vendor's new start if it fits between readings, otherwise at the first new reading. Each menu option gives its observed duration, so an early reset is not labelled as a full seven days. The selected meters, plot, legend, tooltip and dashed pace use that cycle's last readings, never today's percentages. The rows and lines of a completed cycle are the windows recorded in it, not today's plan's (`quotaWindowsThen`, beside `quotaHistoryView` and `quotaHistoryCard` in [`plugins/usage/page.js`](../../internal/gui/assets/plugins/usage/page.js)): ChatGPT gone from Plus to Pro lost its 5 hours from every earlier cycle, though their readings are kept (Norethcy on X). A recorded window the account no longer has, or has without a limit now, is listed in the cycles from its first reading to its last, in its place by length, short first; a window the account has only since is left out of the cycles that ended before its first reading. A window that existed then without a reading in the selected interval says so instead of showing a current value. A window whose old name's readings end before the new name's begin, of the same length and the same name but for its length's words ("Weekly", "7 days"), is one row under the new name. A row the user hid stays hidden. The current cycle, the other ranges and the tray list today's windows alone (`quotaLines`), whose longest still owns the menu. A window gone has no whole: the server reckons only the cached card's, and its row says nothing of it. A pool's row, already named "Gemini · 5 hours" by `poolWindows`, finds its readings under the pool and its own name (`window`), as history keeps them (`QuotaWindow.LineName`); looked up by the row's name, every Antigravity row said "No readings in this cycle" under a curve that drew them (`lineName`, tmr11235 on X). A local account's past cycle asks `/api/usage/quotas/history/holds?provider=&user=&from=&to=` once per selection (`quotaCycleHoldsOf`), which asks no vendor (#2009, NorethSea): `HistoricalWindowHolds` in [`window_holds_history.go`](../../internal/usage/window_holds_history.go) reckons each window's whole at its own last reading in that cycle, from the request log up to that reading, so the 5-hour figure is the cycle's last 5-hour window, never its short windows added up. Its tooltip names that window's start and the reading's time. It shows "Loading…" until the answer comes. A window it can't reckon says "not enough data" with the reason, as a current card does; a reply that comes after another cycle was picked is dropped, and a card's Refresh or an asked read reckons again. Historical meters show the cycle end and sampling time; current account actions, balances and policies are left out until returning to the current view. Accounts are independent, and a selection survives card refreshes in the same page. Trends → 2 days temporarily shows recent readings; Off removes the curves; the tray always shows its current cycle. See `quota-curve.test.cjs` and the [history limits and reset inference](providers-accounts.md#constraints-and-failure-behavior).
- The Usage page's cards are packed into columns, never all stretched to a row's height (`packUsage`, #860): each card in that order goes to the leftmost column that ends highest, on 1px grid rows, so short cards stack beside a tall one. Every card is as tall as what it holds, the last in a column too: ikunbots on X had each column's last reach down to the tallest's end, which left a card with no windows (OpenCode Zen) as tall as Claude's beside it, mostly empty, and jen_celeus on X asked for cards as tall as their content. A head with nothing under it keeps no margin below. The page's order (DOM, dragging, Alt+arrows) stays `UsageOrder`. The column count is the most 260px columns that fit, or one fewer when three or more fit and that leaves much less empty room; it is chosen again only when the cards change or the width fits another number of columns, so a card opened or folded stays where it is, even as the scrollbar comes in. Two columns are never folded into one: a tall card and a short one stood in one column in a small window with half of it empty (VIDDsys39 on X). Settings › Allowances › Advanced › *Allowance card columns* (`settings.CardColumns`, 0 Automatic, 1 to 4; VIDDsys39 again) sets the number instead, kept in every width of the window: at the app's smallest, 560px, four columns are 127px each. It is held to the cards there are, and in magpie web on a phone to the `USAGE_NARROW` (125px) columns that fit, two at 390px. In columns under 260px the list is `slim`: a card's windows one under another, its head's first line the logo, the name and the fold, its plan or *Show N more* a line of its own, and the ⋯ over the name's end on a hover. The table, the tray panel and a Remote's boxes inside its card don't follow it. When a module fills in the credits switches, a key's limit or the account's usage after that first packing, the last draw of those lines packs the cards before the next paint, once for all that come together. The resize observer alone left an overlap for a frame (#11391). Cards that stand as they were packed aren't packed again (`usagePacked` keeps the width, the number set and each height): out of sight they stay packed, so the page comes back with every card in its place and nothing written, and a read that brings the same measures the cards drawn anew in the columns they stand in only. Back in sight the number of columns is chosen anew when the width or a height differs from those it was chosen by. See `usage-remote-group.test.cjs`, `usage-pack.test.cjs`, `usage-pack-once.test.cjs`, `usage-columns.test.cjs`, `TestCardColumnsKept` and `TestCardColumnsKeptUnlessSent`. The share bars' lists (`usageLineUp`) keep their columns out of sight in the same way: a list without a width isn't lined up, and one that comes back is only when its width, the fonts, the text size or the language changed meanwhile.
- A plan whose usage is told only to a web sign-in has it one click from its card's notice (@Mon01759765219 on X: the tray panel's 「需要登录千问 AI 平台」 could not be clicked). `quotaFixAt` in [`app.js`](../../internal/gui/assets/app.js) imports [`quotafix.js`](../../internal/gui/assets/quotafix.js) for a card whose error may be one; on the Usage page it puts a button after the words (Sign in, in place of Open settings, which opened Advanced while the sign-in is not there), and in the tray panel, full or Minimal, the words themselves become the button, underlined, so the card keeps its size. A Qwen AI platform plan's sign-in starts at once, the same one the editor's *Sign in to the Qwen AI platform ↗* starts (`qianwenSignIn` in [`qianwenplan.js`](../../internal/gui/assets/qianwenplan.js)), for the card's key when the card says one (`signInKey`: that key's own sign-in, a key of another platform account than the provider's, its Change key box's Advanced fold `qianwenKeySignIn` in [`keyedit.js`](../../internal/gui/assets/keyedit.js), `qianwen-key-session.test.cjs`); the notice says Approve the sign-in in your browser… until it ends, and the card is read again then. Baidu Qianfan's console and StepFun's Step Plan sign-ins are brought by a bookmarklet and pasted in the editor, so their notices open the provider's editor (from the panel, the main window's, `window/main?view=providers&edit=`). A card that needs an access key opens Advanced from the Usage page as before; in the panel its notice is still text. `qianwen-plan.test.cjs`, `quota-signin-notice.test.cjs`.
- A window that a community plugin serves in another way names it (`QuotaWindow.Plugin`, its link's words `PluginSays`): a Mistral Vibe key's *Requests from magpie* row names the Mistral Vibe plugin, which spends the Vibe month (dalek on Discord asked how to use it). `quotaWindows` imports [`quotafix.js`](../../internal/gui/assets/quotafix.js) for such a window, and `quotaPlugin` puts the words, as a link, on the window's second line (`.quota-reset`): it opens Discover looking for the plugin's provider id (`openPlugins`) while the plugin isn't installed, its sign-in (`pluginSignIn`) while it is and isn't signed in, and is gone once it is signed in (`providers.plugins`, by `pid`). A providers list that can't be read shows no link. A past cycle's card has none. `mistral-vibe-plugin-link.test.cjs`.
- The Providers page has a search box over its list (#1614, `findProviders` in [`app.js`](../../internal/gui/assets/app.js)): the words typed keep the rows, on and off, whose text or data say them all: name, id, preset, addresses, every model's id and name, the account's user and plan and each login's, account names and key names. The Turned off fold stays open while searching; Escape or clearing the box shows every row and the fold as it was. A row reorders by dragging its logo, Alt+↑/↓ or Alt+Shift+↑/↓ (top, bottom), one switched off among the ones off (`pvMates`, `onProviderIds(off)`; chen on Discord), so the order of the ones on, the one providers are tried in, stays; one that is on also from its right-click menu (`pvMenu` in [`pvgroups.js`](../../internal/gui/assets/pvgroups.js), imported on the first right-click: Move to top, Move up, Move down, Move to bottom, Move to group). While searching, a step or a drop moves it among the rows shown (it takes the place of the row it passes, `stepProvider`) and the hidden ones keep their order; Move to top and Move to bottom go to the ends of the whole list. Every move saves the whole order through `POST /api/providers/arrange`. See `provider-find.test.cjs` and `provider-order.test.cjs`.
- What can be added is under the Providers page's own list too (`#pvBelow`, `drawBelow` in [`addcatalog.js`](../../internal/gui/assets/addcatalog.js); the owner: Partners were seen only behind Add provider), as well as in the add sheet: the same sections and tiles, drawn by one `drawCatalog`, which app.js imports with the editor's scripts (`advMod`) and waits for before the page first draws, so it never comes in late. It has no search of its own: the page's narrows it with the list, and it goes when nothing in it matches. A search ends in a row to Plugins on the same words, as typed (`#pvAsk`, `pluginsAsk`; the owner: someone who found nothing they wanted wasn't told to look there): under the catalog, there whatever matched and when nothing did, and last in the add sheet's own search, where it stands in for the "More in Plugins" tile a sheet with no search has. It isn't there while the sheet has the page, while selecting, with no provider added, or when `providers.json` can't be read. An editor opened from one of its tiles gives the focus back to that tile. A partner there counts as shown when its tile is scrolled to, once a visit, not when it is drawn, and its light runs once a run of the app. A redraw under way (the page's answers coming in, as the sheet opens from Agents) carries the light on from where it was; a search ends it. Add provider glides the page to it (`toCatalog`): one minimum-jerk curve over 360 to 900 ms by the distance, not the app's short-move curves, which leap over a list this long. The target is measured again at every frame, a late frame is a pause, and a wheel, touch, press or scroll key takes over. A second press of the button on the way asks for the scroll again: a click ends the one before it and holds the page, which put the glide back. The button opens the sheet only where the catalog isn't there; a search that finds providers and nothing to add is put away first. The Agents and Routing pages' ways to add a provider still open the sheet. Its row's Custom provider and Import… dock into the held `#pvHead`, right before Add provider, once the row has gone under it (`dockTools`, asked at every scroll, resize and redraw by addfloat.js): a second pair (`#pvDock`), so neither the page nor the head changes its height. The dock is empty while it is away, since a dialog finds the button it came from by the first `data-pick` in the page. Where the words don't fit, `fitDock` shortens them a step at a time (`data-dock` on the head: Custom, then Hide accounts as its eye, then Add provider as its plus), each still read out whole. Its head folds it (`#foldBelow`, open by default, the choice kept in this browser's `magpie.addBelowFolded`): only what comes after Partners folds (`#pvMore`), never Partners or the two buttons beside the head. A search, a sign-in under way in it, and Add provider until the page is left show it whatever the choice, and leave the choice alone. See `add-below.test.cjs`, `add-below-fold.test.cjs`, `add-glide.test.cjs` and `dock-tools.test.cjs`.
- Providers are removed several at once from Select, beside the search box (`#pvSelect`, shown with two providers or more; eiyuuzaki2333 on X). Picking (`pvSel` in [`app.js`](../../internal/gui/assets/app.js); `pickedProviderRow`, `pvSelBar` and `removePicked` in [`pvpick.js`](../../internal/gui/assets/pvpick.js), imported when Select is first clicked, so the core carries only the button and two lines in `renderProviders`) puts a box on every row, takes the handle and switch away and opens no editor: a click on a row picks it, Shift picks the rows shown between, and the bar's box picks every row shown (a search narrows it; the closed Turned off fold's rows are not shown). Remove asks once, in the app's own dialog (`confirmAction`), with the count and every name, and posts `POST /api/providers/delete {ids}` (`providerRoutes` in [`providers.go`](../../internal/gui/providers.go)). That runs `provider.Delete` for each id, as the editor's Remove does, inside one `agent.Reseat`, so agents move once, to where they end up. A provider it can't remove comes back in `unremoved` with why, stays picked and is named in the status; it is refused only when nothing was removed. Done, Escape or a removal that leaves nothing picked ends picking. See `provider-bulk-remove.test.cjs` and `TestProvidersDeleteSeveral`.
- A provider is removed from the list one at a time too, without opening its editor (@Mon01759765219 on X: an API-key provider, one under Turned off too, was removed only from the editor's bottom-left corner). A row's right-click menu (`pvMenu` in [`pvgroups.js`](../../internal/gui/assets/pvgroups.js)) ends in Remove, on a provider that is on and on one switched off (where Move to group was all it had). It is the editor's own: `providerAction("delete")`, behind `confirmRemoval`'s question and `leaveDraft` for an editor with unsaved changes. The rows look as they did. One a setting is on a model of stays, and the status says which setting ([routing](gateway-routing.md)). `provider-remove-menu.test.cjs`.
- Adding a provider highlights the newly added row(s) on the Providers page once the editor or import dialog closes (`pvIds`/`pvMarkAdded` in [`app.js`](../../internal/gui/assets/app.js), loading [`pvadded.js`](../../internal/gui/assets/pvadded.js) on demand): it clears an active search filter only when that filter hides the new row, unfolds a folded group (`pvUnfoldGroup` in [`pvgroups.js`](../../internal/gui/assets/pvgroups.js)) or the Turned off fold if the row landed there, glides the view when the row is out of sight (without scrolling when already visible), and flashes a rounded `--accent` inset outline (`.row.provider.pv-added::before`, `pv-added-ring`) that survives mid-flight `renderProviders` redraws via `--pv-added-delay` and stays a calm static outline under reduced motion (system or Settings). Editing or renaming an existing provider does not flash. `provider-added-flash.test.cjs`.
- The Providers page has the user's own groups (#7230, a Discord user with 30+ providers): Move to group, on a row's right-click menu or Select's bar for the ones picked, puts providers into a group, a new one (Add a group…, named where its header will be) or out of one (Remove from group). Each group is a header like Turned off's, with its name, how many and a chevron that folds it, and a ⋯ (and its own right-click) with Rename, Collect by name… and Delete; deleting a group puts its providers back in the list, none removed. A group's rule (KaCli on Discord: `match`, Collect by name…, typed in the header's place as a name is) collects the providers in no group whose name or id it finds, one added later too: a JavaScript regular expression, any case, searched anywhere in either, so a plain word is "contains" and `^`/`$` anchor it. The page applies it (`homes` in `pvgroups.js`: a provider is in the group whose `members` name it, else in the first group by the groups' order whose rule finds it and whose `out` doesn't name it); Go only trims it and holds it to 200 characters. The box refuses what isn't a regular expression as a name box refuses Ungrouped (`guard`), the fold button's title says the rule, and an empty rule takes it away. A provider put somewhere by hand stays there: Move to group or a drop into a group makes it that group's member, and Remove from group or a drop into Ungrouped puts it in `out` of every group whose rule finds it (`regroup`), so a rule never takes it back; a rule changed keeps only the `out` it still finds, and a group without a rule keeps none (`cleanProviderGroups`). See `provider-groups-rule.test.cjs`. They are kept in `settings.ProviderGroups` (`{id, name, members, folded, match, out}`) through `POST /api/providers/groups` (the whole list; a group's fold kept from the server, so a page that missed another browser's fold doesn't undo it) and `POST /api/providers/groups/fold {id, folded}` (`provgroups.go`, `cleanProviderGroups`: a provider in the first group that names it only), handed to the page as `providerGroups` on `/api/providers`, kept by the Settings save (`settingsapi.Merge`) and renamed with a provider (`provider.Rename`). They change how the list is shown and nothing else: routing, the ids and the order providers are tried in never read them. The page draws each group in `#pvGroups` (`display: contents`, made by `pvGroups` in [`pvgroups.js`](../../internal/gui/assets/pvgroups.js) only while there are groups, which `renderProviders` imports first, and put where `#providers` was) in the list's order, the first made at the top and a new one last. The providers on in no group go under an Ungrouped header among them (chen on Discord: `head(null)`, `.pv-gnone`, `data-group=""`, with `#providers` moved into `#pvGroups` as its list, and back out with the last group gone): folded like a group (`POST /api/providers/groups/fold {ungrouped: true, folded}`, `settings.ProviderUngroupedFolded`), dragged or stepped among the groups like one, last until it is moved, and not drawn while it has no row. Its place is `settings.ProviderUngroupedAt`, how many groups come before it, unset for after them all (so a group made later goes above it): `POST /api/providers/groups` sets it from `ungroupedAt` (a number, or null for last) when the page moved it, and otherwise keeps it after the same groups as before (`ungroupedAt` in `provgroups.go`, so deleting a group above it, or moving a provider, leaves it where it was). Both are on `/api/providers` as `providerUngroupedAt` and `providerUngroupedFolded` and kept by the Settings save. It is no group: it has no ⋯, a row let go in it leaves its group, and a group can't be named or renamed to it, in the language shown or in English, whatever the case (`named`: Enter keeps the box open, marked `aria-invalid`, and says why; a blur leaves the name as it was). A group saved with that name before keeps it. Turned off, with the ones switched off in no group, comes last. With no groups the page is as it was (`provider-groups.test.cjs` compares it). A provider switched off stays in its group, dimmed with its badge, after the group's on rows, so it is always where it was put. Alt+↑/↓ and Move up/down step a row among its own list's rows (`shownProviderIds`, `providerHandle` reading the row's parent). While there are groups, dragging a row's logo (`liftRow`, which `pvGroups` puts on every row's handle in place of `dragRows`) takes it anywhere in the list (chen on Discord): into another group, out of one, from no group into one, or onto a folded group's header (marked `pv-drop`; it goes in after the group's on rows). A group with no row shown takes it when the pointer reaches it, and Ungrouped with no row is drawn while a row is held (`lift`'s `bare`) so it can be let go there. The row is lifted (`lift`: `position: fixed` under the pointer, a `.pv-slot` of its height where it would go, worked out again every frame, so the edge's scroll and a wheel turned while it is held, which `lift` scrolls itself, move what is under it). Letting go draws the move at once, then posts the groups (only when the row changed group) and then the order (`dropRow`): the row goes before the next on row after the slot, or after the last of its new group's, in the one order of every provider; a failed save puts both back. One switched off is dragged the same way among the ones off: in a group its place is after the on rows, and out of every group is Turned off, not Ungrouped (`provider-off-drag.test.cjs`). A group's grip (`.pv-ggrip`, in the margin before its name, drawn only with the pointer on the header, always on a touch screen, as a row's grip is) drags it among the groups (and Ungrouped's, it) the same way with its rows tucked away (`liftGroup`). Its name (the `.fold` button) drags it too (chen on Discord: the grip is a few pixels wide), from a mouse or pen once the pointer has moved 4px, so a click still folds it (the click after a drag is marked `dragged` and folds nothing) and a finger on it still scrolls the page; not while picking, which hides the grip, nor while searching, which disables the fold (`provider-groups-name-drag.test.cjs`). Alt+↑/↓ on the grip steps it (past Ungrouped while that isn't drawn); either saves the list in its new order, with Ungrouped's place, through `POST /api/providers/groups`. Escape, a blur or a resize puts back what was. The things that make room slide with `cubic-bezier(.23, 1, .32, 1)` over .2s (`slide`, a FLIP), not with reduced motion. See `provider-groups-drag.test.cjs`. While searching, a header shows only over a group with matches, open whatever its fold says (the fold button disabled, its saved fold kept; `pvGroupHeads`). See `provider-groups.test.cjs`, `provider-groups-ungrouped.test.cjs`, `TestProviderGroupsKept` and `TestProviderUngroupedKept`.
- Hide accounts (`window.hideAccounts` at the end of [`app.js`](../../internal/gui/assets/app.js)) masks every account name and address in the window's text and tooltips, its menus and dialogs too, by one switch for the whole window and the tray panel. A tooltip the page writes again after it was masked is masked anew, while the masker's own writing (kept per element in `tipWrote`) is not masked twice: the tray panel's Routing stage sets each node's title on every draw, and before this its account was in plain text from the second draw on (`mask-title-redrawn.test.cjs`). Routing's, Usage's and Providers' buttons (`#rtMask`, `#usageMask`, `#pvMask` beside Providers' search box) and Settings › Privacy & Security's row are that one switch, stored in `magpie.maskEmails`: turned on any page, every page is hidden and every button says so, and another window or the panel follows through the `storage` event (paultian in #feedback: Providers had a switch of its own, so one page was hidden while another wasn't). A `magpie.maskProviders` left by the versions that had Providers' own switch is folded in once and removed: hidden on either page then is hidden everywhere now. The other computers requests came from, their addresses and names, are hidden with the accounts on Routing and the tray panel (`noteCallers` in [`plugins/routing/client.js`](../../internal/gui/assets/plugins/routing/client.js)), in Usage's requests and under Agents › Other computers; 127.0.0.1, magpie itself, is not (`routing-hide-callers.test.cjs`). While it is not chosen, it follows Mask personal data, and turning that on turns it on (`provider-mask.test.cjs`). While it is on, an account's name on the provider editor's row (`accountNameButton`, and the one-account line) and on its Usage card (`quotaWho`), and on the tray panel's Usage card (`panelQuotaCard`'s `.pq-who`, in sight while the card is hovered), has an eye (`hideAccounts.eye`), in sight on hover or keyboard focus. A click shows that one account, its address and the name the user gave it together (`kin`), everywhere that page draws it, tooltips included, while the others stay hidden (yogurt36 on Discord, for a screen share). The accounts shown are a set held in memory that `hits()` skips; nothing stores them. The window and the panel are pages of their own, each with its own set: one shown in the window stays hidden in the panel and the other way round, so a screenshot of either shows only what was shown there. Closing the window hides them again: the page stays loaded while the window is hidden, so `hideMain` runs `mainClosedJS` (`hideAccounts.closed`) first. Putting the panel away hides the panel's again, from its `visibilitychange` (the one that drops `panelPeek`) (`account-eye.test.cjs`, `TestClosingHidesShownAccounts`). What it hides is the accounts: their addresses, their vendors' values (`user`, `account`, Routing's `who`) and a name that stands for one, a plugin's (`accountUsers`, a card's `alias` without `named`) or a seat's. An `alias` is an account's only on a record that names its `provider` (a usage card, a key's window): `noteAccounts` passes over a model option's, the id a dated one is another name of (`claude-opus-4-5` for `claude-opus-4-5-20251101`, #496), which it had noted as an account so Claude Code's model ids were blurred on every page, Settings › Privacy & Security's Try it and a routing group's `auto/<model>` reference included (TonyRL on Discord, zz5678 in #7407, `hide-accounts-model-alias.test.cjs`). The name the user gave an account (`AccountNames`; a card's `alias` with `named`, which `withAccountNames` sets) is no account and stays in sight, beside the account it names, hidden (faketrader in #3656: several accounts couldn't be told apart). A label is scoped by its element, never by its value: in the user's own name (`.own-name`), a plan (`.plan`, the Providers row's `.acct-plan`), a model (`.model-value`) and a Usage card's title (`.subscription-head > b`) only an address is hidden, so an Antigravity account whose value is "Google" leaves "Google AI Pro" readable while an address written in a plan is still hidden; the same holds for the tooltips of plans and models (`TIPS`), not for the own name's, which says the account (`LABELS` in app.js, `account-mask-alias-plan.test.cjs`). Which rule a place follows is decided by whose name it says, not by the word (#2462): what the vendor calls an account (`.acct-raw`) is hidden even when a provider of the user's has the same name, which reads everywhere else unless "Hide provider names too" is on; a name the user gave an account always reads, so a pool says which of its `who` are such names (`own`, `ownOn` in groups.go). A line, or a tooltip, made of both is built from parts, each hidden by its own rule: `tParts` and `setTip` in app.js, and in Routing `seatBits`, `seatIn` and, for the sentences of a request's story and caption, `seatsIn` and `toldOf` (`account-mask-one-rule.test.cjs`). Words published for everyone say what they say, since anyone can read them where they were published: a published plugin's summary, maker, README and change notes, magpie's own release notes, and a Library market card's maker and description with the page it opens carry `data-no-pii`. The user's own words beside them don't: a plugin from their folder or git address, a Pi package asked for by its address, and a market card's foot with their own name for what they added (`plugin-notes-unmasked.test.cjs`, `library-market-unmasked.test.cjs`). A key's name is the user's own label too, never an account: a gateway key's on Gateway (`gatewayRename`), on Usage's key rows and requests (`callerLine`), and on Routing (By key's headings, and `whoText` wherever a request's agent and key are named together), and a named provider key's in its editor, are `.own-name`. So are a named key's card on Usage (matched by the card's `key`, its fingerprint, and named by the key's name now, `quotaShown`), a request's key and an account's note on Usage's requests (`ledShown`), and a Routing seat whose account has a note or whose key has a name (`whoOwn`); a key's card is never noted as an account (`noteAccounts`, `names()`), so its mask stays hidden as a key (quentin_hsu on X, `note-labels.test.cjs`). A key named "alpha" stays in sight while an account whose login is "alpha" is hidden everywhere else, and the key's value beside its name (`.plan.mono`) is still hidden as a key (0xBCD18E on X, `key-name-mask.test.cjs`). The tray panel's account card (`panelQuotaCard`) keeps its account, a seat that isn't the user's own name, and a kept reading's "As of" and why in the account's own tooltip (`.pq-user`), masked as an account; the card's tooltip names only its provider, the user's own name, the plan, its term and balance, and is one of `TIPS` (`.pq-card:not(.bal)`), so a plan's word or the user's own name that equals another account's value stays whole there (#4677). An error's whole text is the tooltip of its line (`pqLine`), masked as an account. A balance card's tooltip names its account and keeps the account mask. A provider's own addresses are hidden too (canlee886 on X: a custom relay's base URL stayed in sight): `/api/providers` gives each provider's `hideWords` ([`provider_hide.go`](../../internal/gui/provider_hide.go)), every address the user gave it (its Decisions address among them), whole and by its host, never a preset's own or a loopback address, so api.deepseek.com stays in sight (`TestHideWordsAreTheUsersOwn`). A host alone is hidden only when it reads as an address (a dot, a port, brackets): a Docker service's bare `new-api` in `http://new-api/v1` (or `opencode` in `http://opencode/v1`) is a word that names a provider, a model or a plugin elsewhere on the page, so only the whole URL is hidden, and a `host:port` such as `opencode:4000`. The name the user wrote is among them, and the id made from it, when a word of it is the user's own (`ownName`): neither a vendor's word, from every preset's id, name, short name and host (`vendorWords`, and "custom"), nor a vendor's name in Chinese (`vendorsInChinese`: 火山方舟, 智谱; not one a person may have, as 小米), nor a number. Users name a provider by an account, a team or an Azure resource ("azure-contoso-eus2", "Az-FT lab"), so it is hidden on Providers' rows, those turned off too, on Usage, Routing's group card and headings (`.rt-prov`), Sessions and the tray panel's Usage and Routing tabs (`.pq-gn`, `.ps-dst`) (canlee886 on X: v0.1.5703 stopped sending names, and every one showed again). The names hide only while *Hide provider names too* is on, the row under Hide accounts while that is on (`hideAccounts.names`, stored in `magpie.maskNames`, on until turned off; the panel follows it through the `storage` event): off, a name and the id made from it stay in sight and the addresses are still hidden (Jiabubu on Discord, who tells providers apart by them, `hide-provider-names.test.cjs`). What magpie itself says is never hidden for a name that is the same word (0xBCD18E on X: a provider named 备用, 测试 or Key had the button 测试, the field 备用 and every "Key" of a hint blurred). `hits()` asks `magpieSays` ([`ownwords.js`](../../internal/gui/assets/ownwords.js)), which app.js imports once accounts hide; till it is in, and whenever it can't tell, the name hides, and the page is masked again when it comes. It goes by what an element was written with: `el()` keeps the text `t()` gave last (`tookSaid` in i18n.js), a page's own words are in `data-en`, `data-en-title` and `data-en-placeholder`, and a writer of a text that is magpie's in part, or whole but not from `t()` at once, says so (`tEl`, `tLead`, `_own`); else by the text alone, when one of magpie's phrases says more there than the name does and no phrase has a slot the name may fill. A name put into a sentence of magpie's is hidden in it (`own-words-unmasked.test.cjs`, every language, both engines). An English page has no words of its own to look in and asks for `words.js` once. magpie's own name is never hidden, whatever is called that: an account, an alias, a sync or proxy user, a provider (`NOT_ACCOUNTS`, `finder`, `vendorWords`); a longer name with it, "Magpie attic", hides whole (chen on Discord: "magpie" was blurred in the sidebar, on Plugins and on the add sheet, `hide-never-magpie.test.cjs`). Nor is what a page is called, a plugin's page too: its tab, the header beside the sidebar, the screen reader's heading, its frame's tooltip, and the lists that name pages (`.page-name`: Sidebar pages, More features in the sidebar, the header's ⋯ and the phone's More, Finder's page rows), all in `KEEP` beside a demo's `data-no-pii`; the provider the header names after Providers is still hidden (light-cheng's account is named Light and so is a plugin's page, #10475, `plugin-page-title-unmasked.test.cjs`). A name of vendors' words alone ("Opencode" for an OpenCode Go key, "Azure OpenAI 2", a preset's own name) says whose plan a row is and stays in sight (chen in #help: v0.1.5686 to v0.1.5692 hid it on the group card and the Routing page's headings); an address or an account written into a name is still hidden as one (`provider-name-mask.test.cjs`, `routing-group-mask-name.test.cjs`). `noteAccounts` takes the words as the server sends them. It learns them and masks again what is drawn. They are hidden in labels and on Sessions too (`lean`, beside addresses), not only where accounts are, and a field's value (the editor's Name and Base URL) is never masked. A page that hasn't read the list, the tray panel, reads it once when the switch is on (`provider-name-mask.test.cjs`).
- A new user's Agents page (the window's first page and the panel's Agents tab) has a *Get started* card above the agents in the welcome's place (wangye1644294 on X, `guideCard` in [`app.js`](../../internal/gui/assets/app.js)). Its three steps are: add a model source; connect an agent, where the agents magpie found that can be connected are named and each is connected in one click (`agents/connect`), and the Gateway plugin (`guide` and `openConnect` in [`plugins/gateway/client.js`](../../internal/gui/assets/plugins/gateway/client.js), gandli on X) also puts the local OpenAI-compatible base URL (`/v1`) and loopback key (`magpie`, or a prompt to create a gateway key when `onNetwork` is set) with copy buttons and an *Open Gateway* button that opens Gateway with Connect unfolded (`?view=gateway&connect=1` from the panel, allowed in `mainView` in [`trace.go`](../../internal/gui/trace.go)); and, optional, a routing group, with the most harmless starter template that can be made from the user's models (`provider.Templates`, Never stuck first) added in one click through `POST /api/groups/template`. Every tick comes from the state: the models magpie serves (`served` in `/api/state`, groups left out), an agent wired, or a group that isn't automatic. None comes from the card having been seen. The card goes once the first two steps are done. Its close button saves `settings.GuideHidden` through `POST /api/settings/guide`, so the panel, the window and a reload agree, and the Settings save keeps it. Hiding it says where it comes back, at the press with the card gone, not once the write answers (as the Routing panel's Hide, chen on Discord, 12-18); a write that fails brings the card back and says why. Settings › General has a *Get started* row with Show while it is hidden and setup isn't done (`guideback.js`, imported by `navpages.js`; `getting-started.test.cjs`). See `getting-started.test.cjs`.
- What the user does with magpie decides which pages the sidebar or the header's tabs show (users found magpie too much to take in at first). The picks are seven goals ([`usefor.go`](../../internal/gui/usefor.go) `useForGoals`): own data not tied to an agent (Sessions, Library, Artifacts), subscriptions (none), several accounts (Usage), routing (Routing, Groups), usage (Usage), masking (Masking), other devices (Gateway), or `all`. Agents, Providers, Plugins and Settings always show; plugins.yml is never touched, so a pick changes what shows and nothing that runs. Settings keep `useFor`, `useForChosen`, `useForShown` (pages brought back by hand), `useForLeft` and `useForHintOff`. A page in use when the user picks goes where the picks say: `POST /api/usefor` (`useForPick`) keeps those it leaves out in `useForLeft`, under *More features* like the rest (the owner ticked only their data and the sidebar kept every page they use, so nothing changed). The server works out `useForHidden` and `useForBack` (a page left out that came into use after the pick: not hidden, said once in the status line and then kept through `POST /api/usefor/show`), in the boot script too so the first paint is right; `POST /api/usefor {goals}`, `/api/usefor/show {pages}` and `/api/usefor/hint` answer with the settings. [`usefor.js`](../../internal/gui/assets/usefor.js), imported at the end of the window's first `load()`, draws the rest; app.js only hides what `useForHidden` names (`useForSet`, `navHides`, the panel's Usage and Artifacts tabs by `USEFOR_TABS`). A new user (`useForAsk` at boot, no source and no agent connected) is asked once in a sheet with own, sub and pool ticked; closing it unanswered turns the offer off. The sheet registers as `confirmAsk` so Escape and a click outside discard unsaved picks without touching the provider editor, even before Providers has opened. Anyone else gets a line at the top of Agents (Try it, ×) and the same sheet, with what they use ticked and why ("In use · …", from the built-ins' `use` lines and the providers). That sheet, and the one Settings and *Change how I use magpie…* open, is titled *Choose which pages to show*; in every opening the line under the title says what a tick changes and that it turns nothing on or off (enzyme_dev on X couldn't tell). Hidden pages wait under *More features*, wherever the pages are listed and only while one is hidden: at the sidebar's foot (folded, each with Open); behind a ⋯ at the end of the header's tabs (`strip`, `.uf-strip`), whose menu opens one or goes to the sheet (chaine_ye and tongxiaotuo on X: with the tabs in the header there was no way back); and, in `magpie web` on a phone, as a group of the tab bar's More (`phonetabs.js`). The ⋯ is as wide as its dots, holds to the strip's end while a full strip scrolls (`.top.packed`), and a `MutationObserver` (`watch`) draws it again when the pages move between the sidebar and the header. In gateway mode, whose pages aren't picked, all three open the pages picks made before it still leave out, without *Change how I use magpie…*. The tray panel has no list of its own: *Open the main window* there (`#openMain`) goes to where it is. A built-in turned on by the user brings back the pages it adds (`builtinPages`, `ShowBuiltinPages`: Plugins › Built-in's switch, `magpie plugin builtin on` and `magpie plugin preset`), by adding them to `useForShown`; the picks stay as they are, and a page the reader left out in Sidebar pages stays out, since that is this browser's own `magpie.navHidden`. A plugins.yml edited by hand brings nothing back; its page is in the list. Sidebar pages shows a page the picks leave out as unticked too (`navPageOut`), and ticking it brings it back. Settings › General › *Features to show* names the picks with Change. Get started follows them: step 1 says a subscription when `sub` is picked, the routing step goes when `route` isn't, and pool, own and mask add an optional step each (`useForSteps`). See `usefor.test.cjs` and `usefor_test.go`.
- A connected agent's row in the window opens and closes on a click anywhere on it that isn't one of its controls, as a disclosure row does on the Mac (NG_shiyu on X, `connectRow` in [`app.js`](../../internal/gui/assets/app.js)): the click is handed to the row's *Models {n}* link (`expandLink`), which stays the control the keyboard and a screen reader use and keeps `aria-expanded`. Buttons, links, inputs, anything with a role, the grip and the opened sheet (`.ag-exp`) keep their own clicks, and a click that ends a text selection does nothing. The panel's rows did this already (`agent-row-disclose.test.cjs`).
- An agent whose own model menu is the list picked in magpie (ZCode, Claude Desktop, Cursor Private Inference, …: `listsMenu`) says that list as its ticks are, on its button and on the panel row (`menuSaid` in [`app.js`](../../internal/gui/assets/app.js)): every model ticked is *All N models*, one or two by their names, more as *Showing x / N models*, none as *No models*. It never says the first names and a +N: routing groups come first, so that read as a pick of one group and one model while every model was on (NG_shiyu on X). Other agents' start pickers still say the one model or group they start on (`agent-menu-label.test.cjs`).
- Every page of the window keeps to one width, at most 1200px of content centred, with a 16px gutter in a narrow window (`padding: max(16px, calc(50% - 600px))` on each `#view-…`, #860). Routing, Usage and Sessions are in that rule too (面条 on Discord), so a large screen doesn't stretch them edge to edge while the others sit in the middle; their columns follow the room they get (`byWidth`). See `page-width.test.cjs`.
- Every dialog in `#modal` is 600px wide (`.modal .dialog`), a long text's editor 880 (`.wide`). A provider's editor (`drawEditor`, its accounts, meters and many rows) is `.roomy` and grows with a large window as a Mac sheet takes the room its content needs: 600 up to a 1071px window, then 56% of it, at most 880 (5046312 on Discord). `openModal` copies both classes from the content, so a question that takes the editor's place (Sign out's) stays 600. Its height already follows the content up to the window. See `editor-roomy.test.cjs`.
- A dialog in `#modal` opens on `cubic-bezier(.2, .8, .4, .88)`, 280ms from what was pressed and 180ms with nothing pressed, and never goes past its size (`openModal`). The curve ends with speed left: one that creeps to its end, or a spring that draws back, holds 1px lines between two pixels for a dozen frames, where they lose half their light, so every dashed model in a provider's editor blinked (chen on Discord). See `modal-lands.test.cjs`.
- The page must work in Chromium (Windows' WebView2) and WebKit (macOS, and WebKitGTK on Linux). GUI tests run in both engines.
- A press inside a dialog button holds the button itself in place (`modalMark`, `holdModal` in [`app.js`](../../internal/gui/assets/app.js)). Its label, description and tick all use the same top while the button scales and after release. Repeated presses leave the dialog where it opened. See `usefor.test.cjs` and `segment-press-dialog.test.cjs`.
- Fields scrolled to their end that get fewer by a press (an editor's Proxy going from Custom to Direct) used to come down under the press, since a dialog as tall as the window has no room to go up by that much. `holdModal`'s `fell` has the dialog give it up at its foot, to no less than half its room. The next press among the fields lets it fill the window again, and so do fields that grow again (a fold opened once more; Chromium's scroll anchoring is off for them from then on, or it takes them back to where they were scrolled before). A press on the bar under them doesn't, or the bar's buttons would leave the pointer. A redraw, short only until its rows come in, gives nothing up. See `dialog-foot-held.test.cjs` and `provider-proxy.test.cjs`.
- A redraw of an open dialog (`openModal`) holds only the pressed element or its copy: the element put back, one that says the same, or one of its kind at its own place with new words. "The same" is one in the same kind of row (its parent's first class): the bar's *Remove*, the provider's, a fallback's and an account's say the same and are not each other's copy. The control that merely has its number among the controls gets the focus and is held where it is; for a button it is another button, since WebKit scrolls to a text field given the focus, and it is never the bar's *Remove*. Where a button of the bar has no room above it, the dialog's height is capped so that the button stays put as the fields over it grow; the cap (`modalHold.cap`) never makes a dialog shorter than it was, or than half the window. Before, removing an account took the bar's *Remove* for the account's, held it at that one's height and cut the ChatGPT dialog to a strip (huige545 on X). See `account-remove-dialog-size.test.cjs`.
- Providers' list can come in and be drawn again at any moment, over another page or an ask too. `renderProviders` in [`app.js`](../../internal/gui/assets/app.js) closes an open menu (`protoMenu`) only when its button is on what it draws, the Providers page or that page's own dialog, and before it draws, so that the field a menu hands the focus back to is found again. A menu on another page or in an ask stays open. Once it has drawn, a menu whose button is gone, or on a page no longer shown, closes too. See `menu-late-providers.test.cjs`.
- In the design of macOS 26 the main window has the corners of a window with a plain title bar, and its lights stay where the toolbar had them. `TestMainWindowCorners` ([`titlebar_darwin_test.go`](../../internal/gui/titlebar_darwin_test.go)) measures this in a process of its own, with package `windowshape`: after a new title and size and a new system appearance, as AppKit draws that appearance, where a first press with another app in front begins a window drag, and where a sheet begins. It runs that process as linked against the macOS 26 SDK and against macOS 15's, whatever SDK the toolchain has (`runAppKitSDK` and `stampSDK` give the copy it runs that SDK, and sign it again). It checks each light's centre against 26pt in every case, and against a window with Wails' toolbar, made unified in the earlier design (`macOSMajor` and the SDK pick which). Where a toolbar doesn't change the corners (the earlier design, on an older macOS or with macOS 15's SDK, and macOS 27 with either SDK), it checks that the window keeps its toolbar (#3949); `TestMainWindowRightToLeft` checks that it keeps it with the lights on the right. Both run in CI's macOS job. No test covers `UIDesignRequiresCompatibility`: AppKit reads it from an app bundle's Info.plist, LaunchServices registers each bundle that runs, and a press sent within a process run from one doesn't always begin a window drag.
- While a dialog (`#modal`) is open the header and sidebar are inert (`modalBackground`) and, off the Mac, the scrim covers the title bar, so the dialog's last child `.modal-grip` is a drag strip as high as the bar (`--wails-draggable: drag`), the dialog lies over it and the scrim's padding keeps the dialog below it, so the bar's middle drags too; on the Mac the scrim begins under the bar and the strip reaches up over it (v0.1.3624 left the Mac's bar inert, ssuuuuooo on X again); a click on the strip still closes the dialog (ssuuuuooo on X, `modal-title-drag.test.cjs`). The browser's own confirmation (`action-confirm`, top layer) has no such strip.
- On Linux the panel is frameless and the main window has a hidden title bar (`plainTitlebar`). GTK 3 asks KDE's Wayland session (KWin's decoration protocol) for a frame drawn by KWin on any window without client-side decorations, an undecorated one too, so `ownFrame` tells KWin the panel draws its own on each realize (#1283). GTK 4 builds ask for none themselves. With no KWin title bar, and with a Wayland window placed by the compositor rather than by the icon, the panel's header is its drag handle on Linux, as the window's is (`--wails-draggable` in `app.js`; `panel-drag-linux.test.cjs`); on the Mac and Windows the panel isn't dragged (#1430).
- On Linux the panel is a solid window, as the main window is, and its page paints `--bg` whole (`panelOptions`, `body.linux.panel` in `app.css`). The Mac's and Windows' panels stay translucent. A see-through panel is an RGBA, app-paintable GTK window under a transparent webview, and on KDE Plasma 6 its page, painted at 93%, left a fainter copy of the old scroll position as it scrolled (Wayland and XWayland, compositing mode on or off) while the main window never did (#1803, `TestPanelSolidOnLinux`, `panel-linux-opaque.test.cjs`). Xvfb with picom on WebKitGTK 2.54 doesn't show the ghost either way, so the fix rests on the reporter's machine.
- A Wayland window can't place itself, so under Hyprland and niri the compositor is asked to put the panel under the bar. Under Hyprland `placePanel` gives it a window rule at the cursor (`omarchy.PlacePanel`) and closes it on a click outside (`omarchy.ReportClicks`). The rule names the monitor under the cursor and moves the panel to x, y from that monitor's corner (`omarchy.PanelAt`): Hyprland adds the window's monitor's place to a `move`, so a position across the whole layout put the panel off a monitor not at 0,0 (#1785, `TestPanelAtMonitorOffScreenOrigin`). The cursor and the clients' places that `omarchy.ClickedOutside` compares are both across the layout. niri (`omarchy.Niri`, `NIRI_SOCKET` set) takes no rules at runtime and doesn't report the cursor. There `omarchy.NiriPanel` watches niri's event stream and moves the panel each time it opens: the window of magpie's pid titled `panelTitle`, moved with `MoveFloatingWindow` (after `MoveWindowToFloating` if it was tiled). It goes 6 px under the working area's top, centred on the x the tray host passed to `Activate(x, y)`. Wails keeps that x in its Linux tray (`trayClick`, `TestTrayClickIsWails`), and it is taken across the bar, since that's all a Wayland bar knows. With no click (`magpie panel`), or with one off the output, it goes top right. Wails' `HideOnFocusLost` closes it, since a click on another window takes niri's focus. It still opens in the middle and slides up, and a bar at the bottom or the side isn't accounted for (#1670). Umbriel (`omarchy.Umbriel`, `UMBRIEL_SOCKET` set, and not niri) is handled the same way by `omarchy.UmbrielPanel`: a `windows` subscription on its socket finds the window of magpie's pid titled `panelTitle` each time it is mapped (a hidden panel is unmapped and leaves the list), `window-toggle-floating` floats it if it was tiled, and `window-move-to` with anchor `top_left` puts it 6 px under the usable area's top (the output less the bar's exclusive zone), centred on the click across the output and kept 6 px inside the usable area, on the output the window opened on (`umbrielSpot`). With no click it goes top right. A bar at the bottom isn't accounted for, and it slides up from the middle as on niri (#7881, `TestWatchUmbriel`, `TestPlaceUmbrielPanel`). Other compositors (sway, river, KWin, Mutter) are not asked: the panel opens where they put a new window.
- Wails calls the tray's click handler both for the icon's click (`Activate`) and when the tray host opens the icon's menu (dbusmenu's "opened" event). KDE opens the menu on a right-click, and the panel that click opened took the focus and shut the menu on Wayland. On Linux the handler ignores the call when it comes from the menu opening (`menuOpening` in [`trayclick.go`](../../internal/gui/trayclick.go), which looks for Wails' `(*linuxSystemTray).Event` among its callers; `TestTrayMenuOpenFrameIsWails` fails if Wails renames it or stops calling the handler there) (#1430).
- On Linux the app draws without backdrop blur (`body.linux` rules at the end of `app.css`; `linux-no-backdrop-blur.test.cjs`): `webkit_linux.go` turns accelerated compositing off where it may, and there a blur is repainted by the CPU on every frame (a full-window modal took 25ms a frame against 16ms with none, in WebKitGTK 2.52 on Xvfb). The modal is 92% or more opaque, so the blur is barely seen. A menu, a tip and the scroll capsule paint `--pop-bg`, which is `--card` there, solid: the page's text showed through its 94% (Omarchy's is its theme's background). The bar over a rule's sub-rules (`.lib-subbar`) is `--card-2` there. A head held at the top while the page scrolls under it (Settings, Agents, the Add sheet, Plugins, the Library) paints `--frost`, which is `--ground` there, solid: without the blur the text under a 92% ground showed through between Settings' tabs. Not reproduced on NVIDIA under Wayland (no such machine), so a report of lag there may have another part (#3150).
- How the Linux app's WebKitGTK draws is decided once, at start, by `webkitDefaults` in `webkit_linux.go` (`webkitDecide`, `TestWebkitDecide`). Without a reachable GPU render node (#2827), and under Wayland unless the NVIDIA driver is loaded (myxxts's flicker on AMD and KDE), compositing is off (`WEBKIT_DISABLE_COMPOSITING_MODE=1`). Where the NVIDIA driver draws the window (`nvidiaRenders`, ported from Wails v3's wailsapp/wails#6273: the EGL vendor list, `__NV_PRIME_RENDER_OFFLOAD`, X11, then the card that drives a connected screen), DMA-BUF is off instead (`WEBKIT_DISABLE_DMABUF_RENDERER=1`, the driver's GBM fails), with compositing kept. A hybrid laptop whose screen is on the Intel or AMD card gets neither: Wails beta.24's own `init` set DMA-BUF off whenever `/sys/module/nvidia` existed, which made the window copy every frame through shared memory, and magpie read that as the user's choice (ZDegress on X, #5176, #6184), so `webkitDefaults` now undoes what Wails set. The user's own variables are told apart by `/proc/self/environ` (the environment at exec, which `setenv` never rewrites), and what magpie set is recorded in `MAGPIE_WEBKIT_SET`, so a restart or an update, which hands the environment on, doesn't take magpie's values for the user's. A variable the user set, `0` or empty too, is theirs: magpie changes neither, and adds DMA-BUF off only where NVIDIA draws and they left it unset. Settings › General › Advanced › GPU rendering (`gpuRendering`, this computer's own; `gpuRow` in `gpurender.go`, shown only by the Linux app) overrides the pick at the next start: on clears both variables except DMA-BUF where NVIDIA draws (a blank window there couldn't be undone from it), off sets compositing off. Unchosen, or chosen equal to the pick, it follows the pick; with the user's variables set the row names them instead of offering a choice (`gpu-rendering.test.cjs`).
- On GTK 3 builds, the app gives GDK a font DPI before the first webview when it has none (`fontDPI`, [`fontdpi_gtk3.h`](../../internal/gui/fontdpi_gtk3.h)). GDK's unset value is -1, and WebKitGTK 2.54's GTK 3 settings reader multiplies it by 1024 unchecked, so every page lays out at a negative width with a 9000000px font (#1371). An unset DPI takes `gtk-xft-dpi`, or 96, times a valid `GDK_DPI_SCALE`; a positive one is left alone. Wails initialises GTK (its GtkApplication) only inside `Run` and makes each window from a default-idle-priority callback on the main loop, so `fontDPI`, called just before `Run`, queues the check as a `G_PRIORITY_HIGH` idle: it runs on the main thread after GTK's own start, before the first window. `TestFontDPIUnset` opens a real WebKitGTK page through `magpie_font_dpi` and needs a display (Xvfb).
- On Linux the pages' `prefers-color-scheme` follows the desktop's light or dark (`followDesktopScheme`, [`desktopscheme_linux.go`](../../internal/gui/desktopscheme_linux.go); HandyWote1 on X: GNOME on Wayland set to dark, Appearance on System, a light window). WebKitGTK answers that query from GTK alone (`gtk-application-prefer-dark-theme`, or a theme named `-dark`), while GNOME 42 and later and KDE say dark only in the settings portal's `org.freedesktop.appearance` `color-scheme` (1 dark, 2 light, 0 none), which GTK 3 never reads. So the app reads that key over its own session-bus connection, or GNOME's `org.gnome.desktop.interface` `color-scheme` from a portal that predates it, waiting at most 3s before `Run`, and follows `SettingChanged` after. On GTK 3 builds each answer sets `gtk-application-prefer-dark-theme` from a `G_PRIORITY_HIGH` idle on the main loop, as `fontDPI` does ([`desktopscheme_gtk3.h`](../../internal/gui/desktopscheme_gtk3.h)); no preference, or no portal, puts back the value GTK had, so a theme or `settings.ini` decides as before, and WebKitGTK repaints every page as the setting changes. The GTK 4 build and macOS and Windows are unchanged. Settings › Appearance's Light and Dark still win in the page. `TestPortalScheme` and `TestWatchDesktopScheme` (a fake portal on a private `dbus-daemon`) cover the reading; `TestPagesFollowDesktopScheme` reads `matchMedia` in a real WebKitGTK page through `magpie_prefer_dark` and needs a display (Xvfb).
- Tests never touch a live agent config. The package's `TestMain` runs under `testenv`'s home of its own. A macOS test that shows windows runs them in a process of its own through `runAppKit` ([`appkit_darwin_test.go`](../../internal/gui/appkit_darwin_test.go)). AppKit and WebKit take their home from the account, not from HOME, so `runAppKit` gives them a temporary one with `CFFIXED_USER_HOME`; appearance, contrast and languages still come from the account. The test fails when that process leaves a folder in the real `~/Library/WebKit` or `~/Library/Caches`. Playwright tests serve `assets/` with isolated `/api` fixtures.
- `POST /api/settings/codex-auto-review` accepts an empty value (Codex's own choice, or the session's model when Codex's sign-in is on a Free plan), `session` (the session's own model when it is one of magpie's; "Same as the session" in the picker), or an exact model/group ID in `provider.Served`, including unlisted providers. A known provider with an unknown or empty model name is rejected without changing the saved reviewer or catalog tag. Generic gateway request resolution remains permissive; it is not the validator for this setting. See `Handler` in [`api.go`](../../internal/gui/api.go) and `TestCodexAutoReviewSetting` in [`codex_auto_review_test.go`](../../internal/gui/codex_auto_review_test.go).
- `POST /api/settings/codex-images` sets where Codex's own image tool draws ("Codex image generation" under the Codex sheet's Advanced, first in it, the fold open while it is set: `AGENT_PREFS_FOLDED`, `drawCodexImages` (drawn with `drawCodexAsync`) and `ownFieldsFold` in agentcompact.js; kaitalinq on Discord): an empty value (the ChatGPT accounts, as before), `session` (the provider the conversation's turn went to; "Same as the session"), or an image model's ID among the state's `imageGenModels` (what Settings › Models › Images offers). A chat model or an unknown ID is refused and the saved value kept; the Settings page's other saves keep it (`settingsapi`). See `TestCodexImagesSetting` in [`codex_images_test.go`](../../internal/gui/codex_images_test.go) and `codex-images.test.cjs`.
- `codexNoDraw` in the settings state is set only while the ChatGPT account Codex is signed in to is on the Free plan (`provider.CodexSignInPlan`; an API key, or a plan that can't be read, isn't): Codex offers no image tool there, whatever provider its session is on, so "Codex image generation" has nothing to steer (xiaoxiaofeihh on X). It is how Codex stands with Magpie Image (`library.SelfDrawing`): `add`, `off` (switched off in the Library) or `on`. The row then says in one line that Codex has no image tool of its own on a Free account, with one button in place of the picker (`drawCodexNoTool` in agentcompact.js): with an image model picked in Settings › Models › Images it posts `/api/settings/codex-draw`, which gives Magpie Image to Codex alone (`library.GiveSelfDrawing`; the other agents keep what they have); with none picked, Automatic included, it leads to that setting; switched off in the Library, to the Library. Nothing turns it on without the click, as each picture costs money. With it on the row names Magpie Image. The saved `codexImages` is left alone. See `TestCodexDrawOnAFreeAccount` in [`codex_draw_test.go`](../../internal/gui/codex_draw_test.go) and `codex-no-draw.test.cjs`.
- `Settings -> Sync and backup` and `/api/davsync/{action}` configure and run encrypted WebDAV, S3 or GitHub setup sync. They share the CLI's operations and expose credential presence, never the secrets. State, merge, failure and compatibility behavior are described in [Sync and backup](sync-backup.md).

`openModal` makes the background inert when an editor opens fresh, leaving
confirmations and menus interactive through redraws. The status pill
(`#status`) stays live too, while the rest of its footer is inert, so a
long failure of Test models can be scrolled and copied over the editor
(`modalBackground`; #8115, huige233; `status-long.test.cjs`). `closeModal` releases
that background as soon as the close animation starts, so clicks reach the
page while the editor fades away. Opening an editor during that animation
protects the background again. `ux-safety.test.cjs` checks these transitions.
Routing groups have a page of their own, `#view-groups`, beside Routing
under Models (11-06; below every request on the Routing page they were a
long scroll down). The routing plugin adds both pages, and `routingPage`
draws the groups' section (`.rt-gsec`) into the second one's `#rtGroups`
(`window.routingGroupsHome`, again after its Try again), so one draft and
one `dirty` hook (`magpie.call("routing", "dirty")`) serve both; `rtView`
in app.js asks it on leaving either. Its toolbar is the filter, how many
groups there are and how many are on, then Templates, Import, Select and
New group (`text primary`); the list follows, then Settings (found groups,
the names agents' lists show), then the providers routing over several
keys. A request's group or pool link (`goRouting`) opens the page first,
then brings the row into sight when the reader's click asked for it.
The window opened with `view=groups&newgroup=<model>` (`mainView` keeps
`view=routing&newgroup=` too) opens a new group of that model
(`routing-groups-page.test.cjs`). Its tab sits in the sidebar only: the
header's row has no room for it (at 860px it pushed the logo out,
`brand.test.cjs`), so there app.css hides it, `markNav` lights Routing's
tab for both pages, and Routing's head shows `#rtToGroups` instead.
The groups page leads back up as a Mac app's back button does
(unscientific9 on Discord): its toolbar starts with `‹ Routing`
(`.rt-gback`, `groupsBack`), which shows Routing and gives the request's
group it came from the keyboard again. It shows where the page was opened
from Routing (`openedFrom`: a request's group, `#rtToGroups`; `.rt-gfrom`
on `#view-groups`, cleared once the page is hidden) and always where the
header has no tab of its own for the page; beside the sidebar, opened from
its own tab, it has none. Escape does the same while the button shows and
nothing on the page takes it: not in a field, nor with a group's editor,
Import or Select open, nor under a modal (`routing-groups-back.test.cjs`).
⌘[ and the mouse's Back take it too, as every sub-page's back control
(below).
The groups others shared (the Group gallery, `view=gallery`) are a page
with no tab, opened from Group gallery beside Import on the groups
page's toolbar (chen on Discord: a tab and a "Shared by others" link were
two ways to one place). Its page part says `under: "groups"`, and
`tabOf` reads it: `markNav` lights the groups' tab, `renderCrumb` reads
My models › Routing groups › Group gallery, `offView` hides it with the
groups, and finder.js offers it while they show. Its toolbar starts with
`‹ Routing groups` (`.rt-gal-up`), which Escape and the mouse's Back take
when no group is open and the search isn't focused
(`group-share.test.cjs`).
The mouse's side buttons go Back and Forward through the window's sub-pages
as a browser's do (xMopf7RF on X: Usage › Requests › a request, whose
`‹ Requests` the Back button didn't take), and so do ⌘[ / ⌘] on the Mac and
Alt+← / Alt+→ elsewhere, outside a text field. The app's windows keep no
history (`show` only replaces the URL), so one handler, `backforward.js`
(imported by app.js in the window, not the panel; a browser's own Back is
webback.js's, below), takes Back as
the back control in sight: an element marked `data-back`, a page's own
before the header's `#navBack` (a request's `.led-req-back`, a redaction's
detail, Routing's `.rt-gback` and a shared group's). It runs the control's
`onclick` with the reader's event, so the page's own guard asks before
unsaved work goes (Routing's group editor, the provider editor through
`show`) and `scrollOnPurpose` puts the list back where it was. A control's
`forward()`, read before Back runs, says how to open again what Back closed;
Forward is offered only while the page is still the one Back left, so
anything opened meanwhile drops it. Nothing happens, and nothing scrolls,
with no back control in sight, under a dialog or menu, or while one runs.
`#navBack`'s click moved into the module too. Engines differ in what they
hand the page: Chromium (WebView2) sends button 3 and 4 and would go back in
its own history on the mouseup, so that is cancelled; the Mac's WebKit
sends button 3 and 4 as mousedown, mouseup and auxclick (tried on mote with
CGEvent's other buttons); WebKitGTK 2.52 sends both as button 0 with only
an auxclick (its `WebEventFactory` knows buttons 1 to 3), so on the GTK 3
build `side_buttons` in [`titlebar_gtk3.go`](../../internal/gui/titlebar_gtk3.go)
connects to the web view's `button-press-event`, which runs before
WebKit's, and sets `window.magpieSide` to which button it was for the
auxclick that follows. The GTK 4 build and native WebView2 weren't tried.
See `back-forward.test.cjs`.

In magpie web the browser's own Back (Android's button and gesture, iOS's
swipe, a browser's arrow) is [`webback.js`](../../internal/gui/assets/webback.js),
which backforward.js imports in a browser only (jimlee0824v2 on X: Back
closed the installed web app at once, whatever was open). One Back is one
step: it closes the top of what is open, else goes to the page before, and
on the first page leaves. What is open is read from the page (`layers`): a
menu, `dialog`, `#modal`, then a page's own `data-back` control or the
button that ends a routing group's editor, Import, Smart create or picking
several (`SHUT`). Each closes by its own way out (Escape, a dialog's
`cancel`, the button), so unsaved changes ask as they do there. A part that
opens in the page itself and has none of these marks its way out
`data-back`, or Back passes it by. The browser only tells the page where
it landed, so while there are steps the page keeps entries of its own under
Back, one a step and two over, and goes back to the first one (`move`) once
nothing is left, so that the next Back leaves. They are pushed when
something opens, on the reader's touch: Chrome, Safari and Firefox pass
over entries added without one, which is also why a Back counts as one step
however far it went. The state of each entry is `{mp, pages}`: how far it
is from the first, and the pages before this one, so a reload keeps them.
Forward opens nothing and comes back to where it was. A page keeps its own
scroll (`scrollRestoration` is manual). See `web-back.test.cjs`.
The page's New group goes through `newGroup`, which asks before replacing a
dirty group draft; Cancel retains the draft and Discard opens the new editor.
`newGroupWith` applies the same guard when creating a group from a model and
waits for `show("groups")` to accept navigation before creating its draft.
A provider editor's model chip (a chat model's, and an image model's) puts
its model in a group from its right-click, *Add to routing group…*
(Echio233 on X; `groupAct` in [`modelorder.js`](../../internal/gui/assets/modelorder.js)).
It reads the groups again (`routingGroupsFor`) and lists, in the app's
menu, the user's own groups whose Add a model would offer that model:
decision models to groups of decision models, the others to the rest,
empty groups to both; found and hidden groups are left out. A group that
has the model already, named, at a level, on an account or by a pattern,
is ticked and off. A pick saves the group through `groups/save` as a
change made outside the editor does (`savedOf`, the model's full id after
the named members; `routingAddMember`, which asks first when that group's
editor has changes of its own). *New routing group…* goes through
`newGroupWith` or the window's `newgroup=`, as *Make a routing group of*
does. A model no group can take (not picked and saved) gets a line in the
footer instead of a menu. `model-add-to-group.test.cjs`.
Live, the Routing page's card (its head, story and context window) tells of
one request, `cur`, chosen by `told()` in `plugins/routing/client.js`: it
stays on the request it tells of until that one is done, then goes to the
newest, except that a newer request routing hasn't picked for yet does not
take it from one that was routed. Requests that come meanwhile still fly on
the stage, without a caption of their own. With several
conversations sending at once it used to follow the newest and jump between
them (qiang2040 on Discord, `routing-concurrent-hold.test.cjs`).
While two or more sessions send at once, a block for each sits under the
context window card (`renderCtxSessions`), so the card never moves when one
comes or goes. Each shows its session's newest reading,
keyed as the card's own line of prompts is (`sessionKey`, else the
conversation), named by the agent's title for it (`sessionName`), else
its folder's last level, never its id alone. A session is live while a
request of it is under way or its newest is within 15 minutes of the newest
request; at most six show, the newest session first, and a block keeps its
place while the sessions take turns. The block of the request the card
tells of is lit (`aria-pressed`); a click picks that session's newest
request. The card's footer names the session by its title too (tjhhhh on
Discord, `routing-ctx-sessions.test.cjs`).
A request that ended on a provider's refusal a fallback would take (429,
5xx, out of quota or credit, overloaded, slow), with no fallback in its
order and not for a routing group, ends its story with a line that the
provider has no fallback (`fallbackWanted` in `plugins/routing/client.js`,
judged against the provider as it is now). Its Set a fallback opens the
provider's editor with Advanced open and its Fallback's box focused, where
a model or a routing group is picked. A user whose one free key answered
429 asked for a group to go on to, not knowing the Fallback was there
(jimlee0824v2 on X, `routing-fallback-none.test.cjs`).

The Plugins page updates the npm search-results section when a search answers,
leaving suggested plugin cards in place so a click begun before the answer still
opens the intended plugin. `plugin-market.test.cjs` holds the search response
between pointerdown and pointerup to check this in Chromium and WebKit.

A kind or an origin picked on Discover (`pluginglide.js`) with the strip
held at the top leaves the strip where it is: the new list starts right
under it in the same frame, and only a view scrolled past that comes back
to it (chen, 12-24, `plugin-kind-steady.test.cjs`, which reads every
frame). It is the strip that stays, not the page's scroll: Partners, above
it, is drawn under All and the partners' own kind only, so what is above
the strip grows and shrinks with the pick, and a view put back at the
scroll it had showed the strip Partners' height too low until the glide
took it up (chen again, 12-25). Three things keep it so. `room` reads where
the strip is on screen and puts a view's height at the end before the body
is drawn again, so a short list can't pull the page up; `land` puts the
strip back there once it is drawn; and the browser's own scroll
anchoring is off for two frames, since it runs after the frame's callbacks
and would follow the install bar down as a long list came in above it.
Installed's strip has only the page's head above it, so a pick there never
moves it out of view, and it has no glide.
The install box ("Have one in mind?", `.pm-manual`) is held at the foot of
the same view, and Partners above the strip can put the strip's own place
right there. The box is drawn over the strip (z-index 4 over 3), as it is
over the cards (惜萱 on Discord).
Held, its strip paints `--ground`, so no card shows through round it. In its
own place at the list's end nothing is under it, and `hold()` in
pluginglide.js gives it `.rest`, which paints nothing: over a background
picture `--ground` is a piece of the picture fixed to the window, and
Chrome was seen showing the piece of where the box had stood (chen on
Discord).

### Routing shown by the magpie that serves the gateway

A magpie on this computer that does not serve the gateway shows the serving
one's routing in its Routing page, instead of the notice that its routing
cannot be watched here (#2606). The trigger is `served.Load()` being nil while
a magpie answers at the gateway's address. Then `/api/gateway/trace` reads
the serving magpie's `GET /v1/magpie/trace` over loopback
([`OwnerTrace`](../../internal/gateway/trace.go)) and answers with it as its
own (`mine` true, so the page plays it), and `/api/lanes` reads
`GET /v1/magpie/concurrency` ([`OwnerLanes`](../../internal/gateway/trace.go))
so a provider's rows show the same pills. Both are read on loopback alone
(`ownerURL`): a gateway address on another interface or host is never asked,
whatever `MAGPIE_ADDR` says, and one listening everywhere is read at
127.0.0.1. `OwnerTrace` lets a hung magpie go 5s past the 25s long poll, or
when the page stops asking; `OwnerLanes` waits 700ms, as `ServedBy` does, and
is asked only when a magpie answers. The state read carries the serving
magpie's `serves` and `pid` ([`gatewayJSON`](../../internal/gui/providers.go)),
and the trace carries them as `by`. The Routing page's heading names the
magpie from `by` ("serve (pid 49217) is routing · 127.0.0.1:3525"), so the
name goes with the trace: when the page's trace comes from another magpie
than before (a takeover, either way), it drops the routes it had and reads
the new one's whole trace. Nothing is written; serving and takeover are
unchanged. A
magpie that serves the gateway keeps its own trace, and one older than the
endpoint keeps the notice as before (a refused or unreadable read is unknown,
never empty: `OwnerTrace` says so with its second result). See
`TestConsoleShowsTheServingMagpiesRouting` and
`TestConsoleKeepsTheNoticeFromAnOlderGateway` in
[`trace_peer_test.go`](../../internal/gui/trace_peer_test.go), and
`TestGatewayTraceIsLoopbackOnly` in
[`trace_peer_test.go`](../../internal/gateway/trace_peer_test.go).

Its rests are lifted there too. Try now (`POST /api/gateway/unrest`) in a
magpie that doesn't serve the gateway asks the serving one's
`POST /v1/magpie/unrest` on loopback
([`OwnerUnrest`](../../internal/gateway/unrest_owner.go)), and a replaced
key's rests (`liftRests` in
[`key_replace.go`](../../internal/gui/key_replace.go)) go the same way with
`all`, its models' rests with it. Before, Try now answered a bare 400
"nothing to lift" and the account waited for a restart (mayne_wong on X).
When it can't be asked, the 502 says why: nothing answers at the gateway's
address, the serving magpie is too old to be asked (404), the address isn't
on loopback, or the serving magpie's own refusal. See
`TestUnrestReachesTheServingMagpie` in
[`unrest_owner_test.go`](../../internal/gui/unrest_owner_test.go).

So is what its readings find. A Usage refresh in such a magpie (an agy
plan upgraded and read again, a key's limit raised, a window started
again) is told to the serving one (`gateway.TellOwner` in `startBackend`,
[`told_owner.go`](../../internal/gateway/told_owner.go)), which asks again
or lifts the rests the reading would have there. Before, the window showed
the new room while `magpie serve` answered the old refusal till it was
restarted (mayne_wong on X). See `TestReadingBesideServeAsksItsRestAgain`
in [`told_owner_test.go`](../../internal/gateway/told_owner_test.go).

### A Quit asks while agents go through magpie

Quitting magpie ends the gateway, and each agent wired to it fails until
magpie runs again with nothing to say why: Codex retried "502 Bad Gateway"
on `/backend-api/codex/responses` five times and gave up, and its user
found magpie's `openai_base_url` in config.toml only after a long search
(Aisiverto on X). So a Quit the user chooses asks first when
`quitAgents` (`agent.Detected()` filtered by `Wired`) names any agent and
this process serves the gateway (`served`; when another magpie serves it,
that one keeps serving the agents and the Quit goes on).

- The tray's Quit and the page's Quit (`POST /api/window/quit` without
  `now`, on a host that is a `quitAsker`) call `AskQuit`. On the Mac,
  `askingQuit` puts magpie's own Command-Q item in place of the app menu's
  Quit role. `AskQuit` brings the window up on the question: it opens
  `/?ask=quit` when the window is gone or loading, else runs
  `window.askQuit()` in the loaded page.
- `quitask.js` (lazy-loaded, so it adds nothing to the core) reads
  `GET /api/quit` and draws the sheet: the agents, the sentence that they
  stop while magpie is closed, a note that closing the window keeps magpie
  running (the menu bar on a Mac, the system tray elsewhere), and Disconnect
  and quit, Cancel, and Quit (focused). Quit posts `window/quit?now=1`.
  Disconnect and quit posts `quit/disconnect` (`quitDisconnect`), which
  puts every connected agent back as Put agents back when quitting does
  (`agent.RestoreOnQuit`, no disconnected mark, recorded in
  `quit.restored`), so the next start connects them again
  (`RewireOnStart`), whatever that setting says. Each row's Disconnect,
  which it used, left a mark that kept every switch off at every start
  after (jtbbtnt54249 on X). A failure leaves magpie open, named in the
  status line. With nothing connected any more it quits without drawing.
- A second Quit within a minute of the question (`quitNow`, `quitAgain`)
  quits, so a window that can't show the question doesn't trap the user.
- Don't ask again (zhujiu on Discord), a tick above the buttons, unticked
  each time, goes with the Quit or Disconnect and quit chosen as
  `noAsk=1`: the handler saves `settings.QuitNoAsk` (`SetQuitNoAsk`, that
  field alone) before quitting, and a save that fails keeps magpie open.
  Cancel saves nothing. With `QuitNoAsk` set, `quitAtOnce` quits without
  asking; a settings file that can't be read asks. Settings › General ›
  Ask before quitting (`#quitAskRow`, the app's only) shows it as On/Off
  and saves `quitNoAsk` through `POST /api/settings`, which keeps it when a
  page doesn't send it.
- Put agents back when quitting (tudjam17795 on X: after magpie quits,
  the harness it was connected to can't go on) is Settings › General ›
  `#restoreQuitRow`, the app's only, Off by default: a connected agent
  keeps magpie as it quits, which is what this page's question names. On
  (`settings.RestoreOnQuit`, `restoreOnQuit`), `OnShutdown` runs
  `agent.RestoreOnQuit` over the agents with magpie in their config
  (`restoreAgentsOnQuit`), only when this process serves the gateway and
  has not arranged a replacement process for a restart: each
  agent's own `Disconnect`, so its files come back as they were before
  magpie, `*.before-magpie` byte for byte. Unlike the Disconnect button it
  leaves no `.disconnected` mark, and it records the ids it put back in the
  stash (`quit.restored`). The next start (`rewireAgentsOnStart`, unless
  the gateway is paused) connects exactly those again
  (`agent.RewireOnStart`, once: the record is taken out first), skipping
  one the user disconnected meanwhile (the mark) or connected by hand. An
  agent the user disconnected before the quit is neither touched nor
  connected again. `quitAtOnce` quits without asking while it is on, as
  nothing is left to cut off. `TestRestoreOnQuitAndRewireOnStart`,
  `TestRestoreOnQuitLeavesUserDisconnected`, `TestRestoreAgentsOnQuit`,
  `TestRestoreOnQuitKeptUnlessSent` and `restore-on-quit.test.cjs`.
  A successful relaunch keeps the agents connected across ordinary,
  manual-update and automatic-update restarts, including a failed Unix
  handover's fallback (`restartArranged`). A relaunch that fails leaves
  this process running, so a later normal quit still restores the agents
  (`TestRestartKeepsConnectedAgents`,
  `TestRestartFailureStillRestoresOnLaterQuit`). An explicit Disconnect
  and quit still restores them (`TestRestartKeepsExplicitDisconnect`).
- `finishAgentRoutesOnQuit` in
  [`restoreonquit.go`](../../internal/gui/restoreonquit.go), called by
  `OnShutdown` after ruling out update handover, ends legacy Codex failover,
  ports Codex rollouts, restores agents if requested, then asks
  `agent.RelayOpenCodex` about pending old processes. A prior Disable has
  already ended failover; its false return does not suppress this relay.
  Restore must precede that decision because Disconnect and quit and Put
  agents back when quitting can remove the endpoint at this quit. Only the
  app serving the gateway ends failover, restores its agents or starts the
  relay; handover leaves them to the successor. The persisted endpoint and
  process cutoff are described in
  [agent wiring](agent-wiring.md#codex-recovery-after-endpoint-removal).
  `TestQuitRelaysCodexAfterDisconnectAndRestore` exercises both paths and
  the non-serving app, using the helper `OnShutdown` calls.
- Not asked: a restart to update, Uninstall, a browser's page (`magpie
  web`), logging out or shutting down, and the Dock's Quit (AppKit's
  `terminate:`).

See `TestWindowQuitAsksFirst`, `TestQuitListsWiredAgents`,
`TestQuitAPIListsAgents`, `TestQuitNow`, `TestCommandQAsksFirst`,
`TestQuitDontAskAgain`, `TestSetQuitNoAsk`, `TestQuitNoAskKeptUnlessSent`,
`quit-ask.test.cjs` and `quit-ask-setting.test.cjs`.

### Pausing the gateway

Disconnect and quit was the only way to stop the gateway, and it quits
magpie too (me2seeks on X). Pause does the same without the quit: the
tray's Pause Gateway (Resume Gateway while paused), Settings › General ›
Gateway (`#gatewayPauseRow`, Paused/On, the app's only) and the Gateway
page's Resume gateway, all through `POST /api/gateway/pause {"on": bool}`
([`gatewaypause.go`](../../internal/gui/gatewaypause.go)).

- `pauseGateway` disconnects each wired agent as its row's Disconnect does
  (its own settings put back), writes the ids to `gateway-paused.json` in
  the config folder, then stops the gateway this process serves
  (`stopServedLocked`, requests in flight drained). An agent that can't be
  disconnected keeps the gateway serving, those before it connected again,
  and is named in the status line.
- While the file is there `serveGatewayLocked` serves nothing, so neither
  the 15 s watch, a port change nor a handover starts it; a magpie started
  again stays paused. A file that can't be read or parsed counts as a pause
  (a failed read is unknown). The file is this computer's alone: backup and
  sync don't carry it. Only the app pauses (`pausable`); `magpie web` and
  `magpie serve` never read it.
- `resumeGateway` removes the file and serves again (`startHere`). A port
  held by something else keeps the pause and says what holds it
  (`gatewayFixSays`). Then each agent named in the file that is still
  there and not connected is connected again.
- The Gateway page's Start or Restart (`orResume`, outside `gatewayMu`)
  resumes, and so does connecting an agent or picking one of magpie's
  models for it (`resumeOnWire`): it would otherwise point at nothing.
  An agent wired from the CLI while the app is paused
  does not resume it.

See `TestGatewayPauseAndResume`, `TestGatewayPauseRollsBack`,
`TestGatewayResumesOnWire`, `TestGatewayPauseFileUnreadable`,
`TestTrayMenuLabels` and `gateway-pause.test.cjs`.

### The Update pill and its 3-day ×

The header's Update pill (window and tray panel alike) lights as soon as a
newer version is downloaded and waiting (`ready`), found with downloads off
(`found`) or out where magpie can't download it (`available`), unless
`/api/update` says `quiet`. A release comes every few minutes, so the ×
(or a right-click) that hid the pill only until the next version had it
back within minutes (certhon520, jkd6688, Yuyuaneth and milianxinqi on X,
11-12): it now also hushes it for `update.Quiet` (3 days, the Stable
channel's soak) across the releases out meanwhile (`quietAgain`,
`update.QuietAgain`), kept across restarts in `update-behind.json`
(`update.Behind.Hushed`, for the version running, so an update starts
afresh). Settings › Update button says "Hidden for 3 days" while it holds,
with Show again (`unhush`, `update.Unhush`, an empty `update-skip`).
Nothing else holds the pill. From 0.1.3879 to 0.1.4181 a quiet was also
counted from the first newer version seen; with a release every few
minutes it started over on each update, so a downloaded update waited
with no pill for days (visamzh and normalcoder_ on X, 11-14). Those
versions' notes keep that time as `since`, which is never read as a
dismissal. An urgent release (a line starting "**Urgent release:**" in the
latest's notes, or in any release between this one and it,
`urgentBetween`) lights the pill through a dismissal. Settings › Version,
the tray's Restart to update, quitting and Restart automatically work at
any time. Plugin updates have their own dot on Plugins, which lights only
for a plugin that does not update by itself. See
`TestPillLightsWhenANewerVersionIsOut`, `TestUrgentLightsThePillAtOnce`,
`TestDismissalHoldsForTheQuiet`, `TestUpdateQuietUntilBehindAWhile`,
`update-quiet.test.cjs` and `update-hide.test.cjs`.

In a browser on a phone (`phoneWeb`) the header never pushes a button past
the window's edge, whatever stands in it (rigentei on X: "正在下载… 16% ·
94 KB/s" took Settings off an iPhone's). `phonetop.js`, imported by
`phonetabs.js`, draws the pill at work as a ring with the percent in it, or
with the arrow and turning while there is none, and the speed or the step
beside it. app.js's own words stay in the pill for a screen reader. What
doesn't fit gives way in `fit`'s order, as little as will do: magpie's name,
the words of the pills (Update and a plugin's page at work, `pagebusy.js`),
the bird, then Find. Each step is a class on `.top`, measured with nothing
shrinking (`ph-fit`). Until the module has loaded, `app.css` cuts the words
short instead. `fitTop` still does nothing there. See
`phone-update-pill.test.cjs`.

An install click belongs to the app, so another panel or window sees it
too (#7667, TTAWDTT): `/api/update` says `updating` while any install
request is running (`installRequests`, counted down when each handler
returns), the feed check and the platform's update prompt included. It
stays true through a click's own check and download after the handler
returns (`fetch` with `checking` or `downloading`). The pill follows that
state with Updating, the check or the download's progress, and asks for
no second update meanwhile. A restart still waiting on a check or
download (`waiting`) carries the pill through those steps too; an
ordinary background download doesn't light it. A failed or cancelled
request lets every window offer the update again. See
`TestUpdateRequestIsSharedBetweenWindows`,
`TestUpdateClickedDownloadStaysSharedBetweenWindows` and
`update-window-state.test.cjs`.

### What's new since the last update

Settings' Since last update range starts at the release run before the
last upgrade, after a restart too (#6640). `whatsNew.start` in
[`whatsnew.go`](../../internal/gui/whatsnew.go) writes the range
(`whatsnew-last-update.json`: this release and the one before) before it
moves `last-version` on; when the range can't be written, `last-version`
stays as it was, so the next start works it out again. A start of the
same release takes the range back for Settings and opens no popup. The
next upgrade writes a new range, a downgrade shows its own notes only,
and a build from source leaves the file alone. A marker that can't be
read, names another release or has a lower bound that isn't an older
release is not guessed from. An install from before this change has no
marker and shows the current release's notes until its next upgrade.
See `TestWhatsNewSinceLastUpdateSurvivesRestart`,
`TestWhatsNewRangeMarkerDoesNotGuess`,
`TestWhatsNewUnreadableRangeMarkerKeepsFiles` and
`TestWhatsNewRangeWriteFailureKeepsLastVersion`.

Settings' When to show what's new (`whatsNew`), under the What's new row,
is a menu of Off, Before updating and After updating (humorce on Discord).
`Settings.WhatsNewWhen` reads it; not chosen, the old switch `noWhatsNew`
on reads as Off (Alex on Discord), and anything else as Before updating,
the default. Before updating puts the notes in the ask before a restart to
update (`confirmUpdate` in whatsnew.js, which reads the same rule as
`wnWhen` and restarts at once on the other two; the menu is its
`wnWhenPick`); that
restart's `updated-in-app` marker keeps `whatsNew.get`'s `show` false on
the new version's first start, while an update put in outside magpie
still shows them then. After updating restarts at once and shows them on
that first start, marker or not. Off does neither. The header's Update
pill on a version only found (Download automatically off) downloads it
and restarts once it is in. On Before updating the ask comes first, before
anything is downloaded, and names the newest its notes' check finds
(`freshen` asks a found one's feed again too); its Restart to update
downloads that and restarts once it is in, with no second ask (`pulling`
"1" in `renderUpdateBadge`). Downloaded first and asked after, as from
#2296 to this change, a Later left that version to put in while newer
ones came out (噜噜噜~ on Discord). Later downloads nothing and leaves the
pill as Update, whose next click asks again; a failed download's click
downloads again and asks once it is in (`pulling` "ask"), and a restart
asked already that downloads a newer version first isn't asked again
(`update-found-asks.test.cjs`). The tray has no room for the
ask: on Before updating the panel's Update (`confirmUpdate`) posts
`window/askupdate`, and the tray menu's Restart to
Update on a downloaded update (`trayAsksFirst`, not while a restart waits
for the gateway or after one failed) calls `host.AskUpdate`; either opens
the window on `/?ask=update`, or runs `window.askUpdate()` in one open,
which makes the pill's click there, so the ask is the window's
(`updateask.go`, `update-ask-window.test.cjs`, Kelen_Yc on X). A page
with no window to open (204) restarts as before. The window and magpie
web's page both follow `show`, and asks with `all` (the What's new row's
Open) have the notes whatever the setting. Settings that can't be read
count as Off. `settingsapi.Merge` keeps the two keys in step: a save that
changes `whatsNew` sets `noWhatsNew` to whether it is Off, so a magpie
from before reads Off as off, and a save from such a magpie that turns
`noWhatsNew` on sets Off, off again clears Off. A save that sends neither
keeps both. See `TestWhatsNewSwitchOffKeepsItShut`,
`TestWhatsNewWhenAfterARestartToUpdate`,
`TestWhatsNewAndTheOldSwitchFollowEachOther` and
`whats-new-switch.test.cjs`.

While an update waits (ready, available, downloading or found), the same
range is the releases after the one installed up to that update, all
marked Not installed yet, and nothing older: `waiting` in `whatsnew.go`
asks the site for them, with the update's own notes when the site can't
say, and the route sends those alone, with `total` when MostNotes cut
them. So the dialog's Not installed yet heading and its count line name
one range (AlanWang1027713 on X: 0.1.5476 – 0.1.5477 over 22 releases
from 0.1.5456). See `TestWhatsNewListsEveryReleaseUpToTheWaitingUpdate`,
`TestWhatsNewKeyedByChannel` and `whats-new.test.cjs`.

The notes put what the user uses first (neko1990 on X). `wnTies` in
[`whatsnew.js`](../../internal/gui/assets/whatsnew.js) gathers the names
of agents connected or set up (`agentUsed`), providers added, subscriptions
with accounts (and the agent of the same id), and plugins installed and
on, against the names of those that aren't. `wnFocus` matches each list
line by name (whole words, longest first, case as written; names under
three letters and protocol or magpie words in `WN_LOOSE` tie nothing):
a line naming one of the user's comes first in its section, a line naming
only unused ones moves under a closed Other changes fold under its
heading, and a line naming none stays. With nothing used, or the lists
not had within 1.5 s, the notes are drawn as before. The dialog after an
update, Settings' and the update's ask all do it. See
`whats-new-focus.test.cjs`.

Each kind's lines are grouped by area (tw2k on X). The release's notes
name an area with a `###` heading under its kind (`## Features` /
`### Routing`), which yetone/magpie-releases' `scripts/notes.sh` writes
through [`site/notes-cli.mjs`](../../site/notes-cli.mjs): DeepSeek is
asked for JSON entries naming the commits each came from, and
[`site/notes.mjs`](../../site/notes.mjs)' `areaOf` reads the area from
those commits' subject prefixes (`gateway:` is Routing, `provider, gui:`
Providers, `perf(gateway):` by its scope, Routing, a bare `gui:` by its
words, else Interface), never from the
model's wording. The areas, in `AREAS`' order, are Routing, Agents,
Providers, Plugins, Usage, Sessions, Library, Masking, Artifacts,
Settings, Interface, Other; the headings are the GUI's own words (the
Chinese below the zh marker is i18n.js's, `notes.test.mjs` holds them
the same). `mergedNotes` in whatsnew.js draws several releases' lines
under kind, then area in that order whatever order each release wrote
them in; a line from a release from before areas goes under Other, and
when no line in a kind has an area the kind is drawn as before.
`wnFocus` keeps a line's kind and area in the Other changes fold. An app
from before areas gets the notes without the area headings: the site's
`/api/notes` takes them out (`withoutAreas`) unless the app sends
`areas=1`, which `update.siteNotes` does. See
`whats-new-areas.test.cjs`, `site/notes.test.mjs` and the worker test
"notes: /api/notes takes the area headings out unless the app says
areas=1".

Long notes get an outline (tw2k on X: 153 releases, and nothing said
which group was being read). `wnOutline` in whatsnew.js, run on notes of
at least six headings and fifteen lines (`WN_LONG`), lists each kind and,
indented under it, its areas, from the notes' own headings outside the
Other changes fold. The sheet grows to 760px (`wn-outlined`, which
`openModal` copies to the dialog) and the outline sits beside the notes,
outside their scroller. A click on an item scrolls the notes to its
heading through `scrollOnPurpose` (smooth unless Reduce motion), and the
item is held marked until the reader scrolls (wheel, touch, a click or a
key in the notes). Scrolling marks the group whose heading is the last at
the notes' top, and its kind; at the end, the last heading in sight.
A dialog under 640px (a container query, and every engine without them)
has no outline: a bar pinned at the notes' top (`.wn-pin`, sticky, its
edges fitted to the notes' padding) names the kind and area being read
once the kind's heading has scrolled out. The dialog after an update,
Settings' and the update's ask all do it. See
`whats-new-outline.test.cjs`.

### When an update downloads

With downloads automatic (`NoAutoDownload` off, the default), a version
magpie finds is downloaded at once, in the background, by whichever check
found it: the clock's (`checkByClock`, 5 s after start, then every
`UpdateEvery`), Check now, the Version row's refresh of a stale "latest"
(`refreshLatest`), or a page asking in another language (`relang` sees a
newer version and starts the clock's check). A newer version found while
one is downloaded and waiting replaces it. Only these leave the waiting
copy as it is: the update dialog's check (`keep`, `freshen`), which names
it; the clock's check while a restart waits for the gateway to go idle
(`waiting`); and downloads on a click.

With downloads on a click, a copy downloaded and left there (the ask's
Later, or Settings' Download update with no restart) gives way to a newer
version out since (`lapsed` in `run`): the copy is dropped, the state is
`found` with the newest, and nothing is downloaded until a click asks for
it. Before, the copy stayed `ready`, the dialog's check kept it (`keep`)
and the restart went into it, so each update left the user one more to do
(噜噜噜~ on Discord). It stays while a restart waits to go into it
(`waiting`), and for `freshAfter` after it came in (`stagedIn`), so a
check that came during a click's download (`again`) doesn't take it from
the restart that follows. Downloads automatic are unchanged: their copy
gives way by `givesWay` and one unclicked download a day. See
`TestLaterGivesWayToTheNewest`.

Every restart asks the feed first (`recheck`, `restarting`): the page's
Restart to update, the tray's, and the restart Settings' AutoRestart or a
click waits for. A newer version out is downloaded in place of the waiting
copy and the restart goes into it once it is in; the clock's check runs
every half hour or more, and magpie releases many times a day, so the
waiting copy was often behind, and the new version's first check had the
user update again at once (char1es_lu on X, 11-16). The feed isn't asked
when the waiting copy is one a restart's own check downloaded or found to
be the newest (`restartGot`): the header's Update restarts once a click's
download is in, and asking there again downloaded again and never
restarted (elis_pina on X). Nor is it asked with downloads on a click
(`keepsStaged`): the copy clicked for is what goes in (sakamotokurome on
X). From 0.1.4051 to this change a restart never asked with a copy
waiting (canlee886 on X); the cost now is that a click may wait for a
download. A click's restart that the feed's answer or the download
holds up is carried through by the app itself (`waitIdle` from the
install route, `waitFor`), not by the page: the route answers `checking`
or `downloading` with `waiting`, the waiting copy isn't shown as `ready`
meanwhile (`jsonIn`), and the restart is made once the newest is in, the
gateway idle (or at once after Restart now, `waitNow`). Settings' Version
card shows the check and the download and, once the app is gone, that it
is restarting (`again` in `renderUpdate`); the header's Update shows them
and then the wait. Before, the route answered a bare `checking` once
`recheck`'s 10 s ran out, the card read the waiting copy as `ready` again
and offered the same Restart to update, so the click did nothing and only
a second one restarted (canlee886 on X, 0.1.4582 with 0.1.4617 waiting).
A download that fails ends the wait and the card says why (`error`). See
`TestRestartTakesTheNewestOut`, `TestUpdateStagedGivesWayToNewer`,
`TestRestartAfterItsDownloadDoesNotAskAgain`,
`TestRestartPutsInTheClickedDownload`,
`TestRestartClickOutlastsASlowFeed` and `update-restart-check.test.cjs`.

One download runs at a time (`begin` refuses a check while one is under
way). A check that comes meanwhile sets `again` (`supersede`), and once
the download is in the feed is asked again; a newer version then takes
its place. The minute loop also fetches what was left behind
(`fetchDue`): a `found` version once downloads are automatic again, and a
failed download (`error` with `retry`) after `retryAfter` (30 minutes),
not at the next `UpdateEvery`. See `TestUpdateClockFetchesNewerThanWaiting`,
`TestUpdateCheckDuringDownloadTakesNewer`,
`TestUpdateWaitingRestartKeepsItsDownload` and `TestUpdateFetchDue`.

### A restart to update hands the gateway over

On a Mac and on Linux, a restart into a downloaded update (the Update pill,
Settings › Version, the tray's Restart to update, Restart automatically)
starts the new version beside the running one and hands it the gateway's
listening socket, rather than ending the gateway and waiting for the new
one to listen again (xuanwo on X). Nothing an agent sends meanwhile is
refused: the port never closes, and requests already in flight finish in
the old process.

The trigger is `handsOver` in
[`handover.go`](../../internal/gui/handover.go): the app (`Run` sets
`handoverHost` and `startExe`), on darwin or linux, serving the gateway
itself, not a dev backend (whose own handover is `gateway.Handover`,
below) and no `MAGPIE_NO_HANDOVER` in the environment. `restartInto` in [`update.go`](../../internal/gui/update.go)
then calls `beginHandover` instead of the relaunch-after-exit. The steps:

1. The old magpie opens an Offer ([`internal/handoff`](../../internal/handoff/handoff.go)):
   a unix socket in a 0700 temporary folder (in `/tmp` when `TMPDIR`'s
   path leaves a socket's name no room, `sockDir`), named by `handover.json` in
   the config folder with its pid, its program path and the time. Then it
   starts the new version beside itself: `open -n` on the bundle on a Mac
   (`update.OpenBeside`), the binary at the path it started from on Linux
   (`update.StartBeside`; `startExe`, since `/proc/self/exe` reads
   "(deleted)" once the update replaced it).
2. The new magpie's `Run` calls `takeOver` before anything else: a pointer
   fresh (2 minutes), of a process still running, for the same program and
   not its own is dialled, the new one says hello, and receives the
   listening socket (SCM_RIGHTS) with the address, the bridge's callback
   socket and the old pid (`handoff.Take`). The peer's uid is checked on
   accept. `gateway.Inherit` keeps the socket for the next `ListenAndServe`
   on the same address (`sameAddr`; another address lets it go), which
   serves on it and then acks.
3. The old one, on the ack (`AwaitAck`), withdraws the pointer, hides
   itself where it can (below), calls `gateway.Server.HandOff`, ends its
   backend and waits for its requests, then quits. `HandOff` closes the
   old one's own copy of the socket at once, so every connection from
   then on waits there for the new one: one the old one took as its end
   began was closed unanswered (#3568). A handed-off server's shutdown
   waits up to `handedOffDrain` (15 minutes) for requests in flight, not
   the 2s an ordinary quit gives them (`shortDrain`), and first lets each
   connection it took send its first request (`unreadWait`, 5s at most),
   since `http.Server.Shutdown` closes one whose request it reads after
   it began. Its `OnShutdown` then skips what goes with the gateway,
   which the new one now does: ending Codex's failover, porting Codex
   rollouts and installing the update.
4. Should the Offer not open, the new version not start, not say hello in
   60s (`helloWait`), not ack in 90s (`ackWait`), or drop the connection,
   the old one keeps the socket, takes its instance lock back and restarts
   as before: the new one opened once it has exited (`fail`,
   `update.Relaunch` or `relaunchBinary`). It first waits, still serving,
   for its requests in flight to finish (at most `fallbackWait`, 15
   minutes), since the restart was let go without waiting for them. A
   second restart click while a handover is under way does nothing
   (`pending`). When neither the new version nor the relaunch can be
   started, this one stays up, and Updates says the new version is
   installed but couldn't be started (`notRestarted`,
   `TestHandoverNeitherStartsStaysUpAndSaysSo`).

On a Mac the install never deletes the app the old magpie runs from
(#4983, #2362). macOS 13 ends every program a process whose program file
is gone starts, before its first instruction, while `fork` and `exec`
still report success. So the handover's `open -n` and the relaunch's
shell died unseen, the hello wait ran out, relaunch.log was never written,
and magpie quit with nothing to bring it back. `update.Install` and
`InstallAsAdmin` move the old app to `.magpie-old/<n>` beside it, the
first free number (`retiredPath`; `<pid>-<random>` before, a new path
each update, #8280). That folder is on the app's own volume, and Stage
doesn't clear it. Its name isn't an app's (#3965). A copy goes once lsof
finds no process running a program in its `Contents/MacOS`
(`RemoveRetired`: at start, every 30 minutes (`KeepRetiredClear`), before
`Install` picks its place, so an update's copy is `.magpie-old/0` unless
an older one still runs (`TestRetiredCopyKeepsOneName`), and in the new
magpie as soon as the one before has exited (`clearOnceGone`,
`TestRetiredCopyGoesOnceTheOneBeforeQuits`): two versions on the disk is
what Apple's TN3179 names as a source of odd local network privacy
behaviour). A `magpie web` started from the
app runs on as the old version after the app updates. The admin install
removes the unused copies in its own script, since they are root's. Each
shell `OpenBeside` and `Relaunch` start writes a byte to fd 3 before
anything else (`startShell`). A shell that ends first, or says nothing in
10s, is an error, so the restart stays up instead (see
`TestInstallKeepsTheAppItRunsFrom`, `TestRetiredKeptWhileRunFrom` and
`TestRelaunchShellThatNeverRanIsAnError` in
[`retire_test.go`](../../internal/update/retire_test.go)).

When `.magpie-old` is another user's, the replaced app can't go there and
stays where the new one was staged, `.magpie-update` beside the app. `Stage`
clears that place only when no process, another user's included, runs from
the app in it (`freshStageDir`, `stageInUse`). While one does, or when that
can't be told, the download goes to the next of `stagePlaces`, `update-1` to
`update-3` in the user's cache; with all four taken it clears the first, so
an update never stops here (#12224, `TestStageKeepsAnAppStillRunFrom`,
`TestStagePlaceIsTheFirstFreeOne`).

A Mac takes no release whose app needs a newer macOS than it has
([`macos.go`](../../internal/update/macos.go)). The release says it in a
comment line of its signed `SHA256SUMS`, with the last version for an older
macOS, which `latestAt` then hands on with `Release.Held` naming what was
passed over (the feed's `?older=N`, or the tag on GitHub). `Stage` reads the
unpacked app's `LSMinimumSystemVersion` once more and refuses with a
`BlockedError`. The state stays `latest` or `blocked`, `/api/update` has
`held`, and `tellHeld` notifies once for each macOS needed (`SayHeld`). A
missing or unreadable line, or a macOS that isn't said, holds nothing back.
`latestFrom` asks as `User-Agent: magpie`: `forMac` in
[`worker.js`](../../site/worker.js) takes Go's own agent for a magpie from
before this, and hands it the last version for the older macOS first. Don't
change that header without the worker. See
[`macos_test.go`](../../internal/update/macos_test.go),
[`update_held_test.go`](../../internal/gui/update_held_test.go),
[`older-macos.test.mjs`](../../site/older-macos.test.mjs) and
`update-held-macos.test.cjs`.

From the moment a handover begins, the old one runs from the copy moved
aside, and its loops that reach other computers by themselves stop
(`pauseReaching` in [`reaching.go`](../../internal/gui/reaching.go)): the
remotes' updates (`provider.KeepRemotesUpdated`), the linked instruction
sets' sync (which follows a Remote magpie's picks and borrows its skills),
quota alerts and sign-in alerts. Before, they ran until the ack, and on for
the up to 15 minutes a handover given up waits (#8280: macOS asked again
about the local network after every update). A handover that stays
(neither start ran) runs them again (`resumeReaching`). The gateway's
requests finish as before.

Once handed over, the old one does nothing beside the new one but finish
its requests (#4938): its loops end with its backend (`backendCtx`):
the linked instruction sets' sync (`library.KeepLinked`), quota alerts
(`provider.WatchQuotas`), the background refresh of the allowances
(`provider.KeepQuotasRead`), the menu bar's usage and the update check and
automatic restart (`updates.start`); its hidden pages are let go as in
lightweight mode (`lighten`, so their polls stop); and it exits by the end
of its drain and `quitGrace` (3 minutes) after, whatever holds its quit up
(`quitBy`, `TestHandedOverQuitsByItsDeadline`). Before, a copy an update
left lived on hidden for three hours, writing and fetching beside the new
one.

On Windows there is no handover: the new version is started with
`MAGPIE_REPLACES` (`relaunchBinary`) and waits in `update.AwaitPredecessor`
(`awaitGone` in
[`predecessor_windows.go`](../../internal/update/predecessor_windows.go))
for the old magpie, up to 60s, and then for its msedgewebview2 processes,
before it opens the gateway's port and the WebView2 profile. The old one
ends through `endProcess` ([`exit_windows.go`](../../internal/cli/exit_windows.go)),
`TerminateProcess` on itself rather than `os.Exit`'s `ExitProcess`, whose
DLL detaches (WebView2's, COM's) can wait forever on a thread it already
ended, leaving a process with one thread on port 3425 and the profile and
the new window "Not Responding" (BESTLJP0412 on X). A predecessor that
still sits with one thread for a second (an older version, stuck so) is
ended by the new one (`awaitExit`). See `TestEndProcessSkipsAStuckDetach`
and `TestAwaitGoneEndsAMagpieStuckInItsExit` (Windows). One cause of that
one thread was magpie's own: the no-activate hook, left on while
`ExitProcess` ran, was called from its FLS cleanup and wedged the exit
(#6705). It is taken off as the app shuts down (`unhookNoActivate`).
`endProcess` and `awaitExit` stay: for the other detaches, for an
`os.Exit` while the app still runs (Wails' on a fatal error), and for
versions before the fix.

The old one waits up to 20s (`startWait`) for the new one to write the
file `MAGPIE_STARTED` names (`startChecked` in
[`blocked.go`](../../internal/update/blocked.go)), and else ends it, puts
itself back and notes the version as refused (#894). That file is made in
the temp folder, or beside the exe when the temp folder can't be written,
as when TEMP names a drive that isn't there: every update was refused
then, which is one way to 柒拾's "didn't start within 20s" on Discord
(`markerPath`, `TestRelaunchWithoutATempFolder`). `Forward`'s does the same.
Its name ends in a random suffix and it is made new and the user's own
(`os.CreateTemp`, 0600): /tmp is shared on Linux, and a link another
user left at a fixed name was written through, over the file it named
(`TestRelaunchMarkerNotAGuessableName`).

Two magpies never show at once. On a Mac the old one lets go of its
instance lock before it gives the socket (`releaseInstance`), so the new
one's `runningAlready` takes it, and once the ack comes the old one hides
its menu bar icon, panel and window and leaves the Dock (`onHandedOver`,
`leaveMenuBar`). AppKit keeps a status item's `setVisible:NO` in the
app's defaults by its autosave name (`NSStatusItem VisibleCC Item-0` on
macOS 26), which the new one's item and every later one start from, so
the hide is forgotten once it is made (`forgetTrayHiddenLater`,
[`trayshown_darwin.go`](../../internal/gui/trayshown_darwin.go)). From
v0.1.1354 to v0.1.1367 it wasn't, and the icon stayed gone after the
update, through a quit and reopen too (Mitsuha, audie). `bringTrayBack`
forgets a kept hide once per computer before the tray is made, and a
magpie handed over to by an older one forgets it again once that one has
quit (`awaitExit`), unless a hide was kept when it started: one kept after
the bring-back is the user's (`TestHandoverLeavesTheMenuBarIconForTheNextMagpie`).
On Linux the D-Bus name Wails holds can't be let go, so the new one serves
the gateway at once but waits for the old pid to end (`awaitExit`, at most
`handedOffWait`, 16 minutes) before it makes its app and tray; the old one
keeps its tray icon until it has drained.

What the old process alone has:

- Sticky routing (which account each conversation stuck to) is flushed to
  disk before the socket is given (`gateway.FlushSticks`).
- Claude Code runs the subscription bridge started send their tool calls
  to the gateway's port, which the new one now serves. The old one serves
  them on a unix socket in the Offer's folder (`ServeCallbacks`), and the
  new one forwards a claude-mcp token it doesn't know there
  (`ForwardCallbacks`, `forwardCallback`; `ownCallback` lets them in while
  forwarding is on). See [Claude subscription bridge](claude-subscription-bridge.md#a-restart-to-update).
- Bridge turns can't move to another process, so a restart that hands
  over waits only for them (`restartBusy`, `blocking`: `Busy.Bridge` as
  Requests, `Tools`, `BridgeLast` as Last). The page is told
  (`updateJSON.Handover`) and says it waits for the Claude subscription's
  replies, with other requests carrying on across the restart.
- Refreshes of rotating OAuth tokens hold a file lock across both
  processes (see [Providers and accounts](providers-accounts.md)).

Not carried over, accepted: each process counts its own requests per
minute and concurrency, so for the drain a provider's limits can be
exceeded by what the old one still has in flight; a bridge run idle
between turns ends with the old process, and the next turn starts a new
run as after any restart; the new one's start-up migrations run while the
old one still serves its last requests.

Windows has no SCM_RIGHTS for a listening socket in this form, and
`magpie web` re-executes itself in place; both restart as before, waiting
for the gateway to be idle (#577). `make dev` keeps its own handover, a
new backend listening beside the old one (`gateway.Handover`, `devBackend`).

Before `magpie web` returns from Quit or re-executes for an update,
`Web.Wait` stops its page server and waits for its own gateway to finish
(`stopServing`). That shutdown saves the idle Claude sessions for the
[next start to resume](claude-subscription-bridge.md#a-restart-to-update),
before the plugin hosts end and the process is replaced. Without the wait,
Web updates skipped the saved-session index and replayed the conversation
on its next turn (recih). A gateway served by another magpie is left alone.
`TestWebShutdownKeepsClaudeSession` exercises Quit and a real Unix re-exec,
then checks that the next turn resumes the session with only its new message.

`magpie web` and `magpie serve` put the new version in their place through
`update.Restart` ([`restart.go`](../../internal/update/restart.go)). Nothing
is served by then, so nothing in it may wait for good: the plugin hosts get
a minute to end, and a new version that hasn't started after three ends the
process with exit code 1 and a line in the log, for launchd or systemd to
start it again. On a Mac the exec is `proc.Exec`
([`exec_darwin.go`](../../internal/proc/exec_darwin.go)), made from C:
Go's own `syscall.Exec` first waits for every preemption signal it has sent
to arrive, and one sent to a dispatch queue's thread (FSEvents calling
`internal/dirent`) never does, so the process hung with nothing listening
and SIGTERM ignored (#6244). `TestNoExecBypassesExec` keeps `syscall.Exec`
out of the rest of magpie; `TestExecAfterALostSignal` loses such a signal
(`internal/testenv/deafthread`) and restarts.

A plain `magpie serve` that waits for the gateway's port looks at its
program before the wait, and again once the port is free: an update put in
meanwhile is run then, before anything is served (`updatedWaiting` in
[`serve_follow.go`](../../internal/cli/serve_follow.go),
`TestServeUpdatedWhileItWaited`).

The same drain runs on desktop `OnShutdown`, before update installation,
including normal Quit, Windows restart and a failed Unix handover. Web and
`serve` commands register their gateway with the CLI signal handler
(`stopGatewayOnSignal`): SIGINT, SIGTERM and SIGHUP wait for the gateway
before flushing the indexes and preserving the signal's exit status. The
`serve` return path joins a signal already shutting it down, so main cannot
exit or re-exec midway through saving. `stopServing` also prevents the
background watch from starting a gateway after shutdown begins.
`TestSignalWaitsForGatewayShutdown` holds the drain for each signal;
`TestDesktopShutdownDrainsGateway` checks the native callback's ordering
without starting a desktop in a headless test.

Accepting the handed-over socket is not proof that Claude sessions are
saved. The successor waits on the predecessor's Unix callback endpoint
`GET /_magpie/claude-ready` before serving a Claude subscription turn. It
answers after `abortAll`; other providers and forwarded tool callbacks
continue during the drain. The predecessor saves only once every request
it holds has ended, of any provider, so a turn waits `predecessorWait`
(90s) at most and then goes on, replaying what the shelf would have
resumed, as every turn after it does (`errPredecessorSlow`); a shelf
written later is still read at the next turn no session is found for. A
cancelled wait returns 503 to the caller already gone. A predecessor
without this endpoint (404) keeps the old handover behavior; the ordering
guarantee applies when the predecessor includes this change.

The terminal closing (SIGHUP) is left to magpie by Wails and bubbletea
(`ownSignals`), so `runGUI`, `runPanel` and `runTUI` register the gateway
they serve with the signal handler (`stopGatewayOnSignal`:
`gui.StopServing`, `tui.StopGateway`), and it drains, the idle Claude
sessions saved, before magpie dies of the signal.
`TestHangupDrainsTheGatewayFirst`.

`magpie update` in a terminal restarts the app the same way
(gaubeebangeel on X: an agent the gateway serves ran the update at 4am,
and the app ran on as the old version until it was quit and reopened,
which cut the agent off). Once it has put the new version in
(`updateCmd` in [`update_cli.go`](../../internal/cli/update_cli.go)),
`restartRunning` posts the version to `gateway.RestartPath`
(`/v1/magpie/restart`, [`restart.go`](../../internal/gateway/restart.go)),
answered only to a program on this computer over loopback, never to a
page or another Host (`restartRefused`, the heap profile's rule). The
updater's `restartBeside` ([`update_beside.go`](../../internal/gui/update_beside.go))
restarts only when it was the copy replaced (`replaced`, which now also
compares a Mac's `.app` binary, `bundleExe`), takes the version as
`ready` without asking the feed, and runs Settings' AutoRestart restart
(`autoRestart`): at once when the restart cuts nothing short, else
through `waitIdle`. It answers `restarting`, `waiting` (with `Busy`),
`current` (another copy) or `unsupported` (`magpie serve`, which has no
restarter and is restarted the way it was started), and the command says
which. A magpie older than this answers 404, and the command says to
quit and reopen it, so the first update into this version still needs
that. On Windows, with no handover, the restart waits for an idle
gateway as above, so nothing in flight is cut but the port is closed
while the new version starts (#4521). See `TestUpdateInATerminalRestartsTheAppWithoutCuttingIt` in
[`update_beside_unix_test.go`](../../internal/gui/update_beside_unix_test.go),
`TestRestartAskedOnlyFromThisComputer` in
[`restart_test.go`](../../internal/gateway/restart_test.go) and
`TestUpdateAsksTheRunningMagpieToRestart`.

A restart magpie makes by itself (Settings' Restart automatically,
`magpie update` from a terminal, a Remote magpie's ask, another copy
replacing this one's binary; `restartBySelf` in
[`update.go`](../../internal/gui/update.go)) brings the main window
back when it was open (StringKe on X: after an update only the menu bar
icon was left), at its saved place and size, maximised if it was
(`placeMain`), and leaves it closed when it was closed (`mainAsLeft`,
`bySelfWindow`). A window minimised at the restart comes back minimised
on Windows (#3495) and not at all on the Mac (#5926). The window comes
back behind the app in front, so it never covers the user's work
(eating_dream on X, who had it put back over their work after every
update, which is why 269e54de5 brought nothing back for a while): on
the Mac `showQuietly` shows it through Wails, so its close button
works, at alpha 0, orders it back and restores its alpha (`showBehind`
in [`space_darwin.go`](../../internal/gui/space_darwin.go)); on
Windows the no-activate hook keeps it from activating. Linux brings
none back, since its quiet show still asks for focus (#6634). The mark
(`<seconds>[ minimised]`, [`quiet_restart.go`](../../internal/gui/quiet_restart.go))
tells the new version the restart was quiet. A restart the user clicked
opens the window as it was. See `TestRestartBySelfBringsTheWindowBack`
and `TestQuietShowStaysBehind` (an AppKit run).

A restart magpie makes by itself also waits while the user is using one of
magpie's own windows (BESTLJP0412 on X: the window closed and came back
in the middle of adding a provider, the gateway idle). Every page (the
window, the tray panel, a browser on `magpie web`) posts
`/api/update/using` on a press, a key, typing or the wheel, at most
every 20 s and at once when the dialog (`#modal`) opens or closes, with
whether it is open (app.js, beside `renderUpdateBadge`). `inUseAt` in
[`update_wait.go`](../../internal/gui/update_wait.go) counts the user
as using magpie for `usingFor` (2 minutes) after that input, or
`openFor` (15 minutes) while a dialog was open, which may hold a form
half filled in; `waitFor` waits through it when the wait wasn't asked
for (`waitAsked`), and `restartBeside` doesn't restart at once. The
post writes nothing, so `held` keeps what it holds. The wait says so
(`using` in `/api/update`; Settings › Version and the Update pill add
"waiting while you use magpie"; `using` in the gateway's `RestartReply`,
which `magpie update` prints as waiting for the window). The line names
only what the wait is for (`updateWaitWhy` in app.js): the Claude
subscription's replies only while they are in flight (with handover,
`busy` counts those alone), the gateway while it has something in flight
or, without handover, settles after a request, and the window alone when
nothing is in flight (T3tzuu on X: no Claude subscription, and the line
named its replies). A restart the user asked for (the pill,
Settings › Version, the tray) never waits for it. A window left open
and unused for longer is not in use, so the restart still comes. It
also waits while the main window is full screen (StringKe on X: the
window came back out of its Space, `heldAt` asks `inFullscreen`, set in
app.go; `fullHeld` lets `/api/update` say `using` without asking the
main thread under the updater's lock). See
`TestAutoRestartWaitsWhileTheWindowIsUsed`,
`TestAutoRestartWaitsWhileTheWindowIsFullScreen`,
`TestTerminalUpdateWaitsWhileTheWindowIsUsed` and `update-using.test.cjs`.

The app and `magpie web` open together each have an updater of their own
over the same program, and the gateway's ask reaches only the one serving
the gateway (visamzh on X: one restarted to update, and the other ran on
as the old version, its Update pill still offering the version already
in). So every updater also looks at its binary every 5 s
(`followReplaced` in [`update_beside.go`](../../internal/gui/update_beside.go),
`replacedTick`) and, once another magpie replaced it, restarts into it
through `restartBeside` once, whatever Settings' automatic restart says:
an old version left running is what the user asked to leave behind. A
gateway busy has it wait as above (`waitFor` restarts into what is on
disk without asking the feed again), a process restarting into its own
install (`installed`) or already following one (`followed`) doesn't, and
a build that isn't a release (`update.Released`; `make dev`, `go build`)
is never followed. A browser's page (`magpie web`, the app's page) learns
the version that served it from boot.js (`bootPrefs.version`) and reloads
when `/api/update`'s `current` names another (`servedAnew` in app.js), on
the reads it already makes (load, focus, coming back into view) and once a
minute while it is shown; the app's own windows come back with their new
process. See `TestAnotherMagpiesUpdateRestartsThisOne`,
`TestOwnUpdateIsNotFollowedAgain`, `TestOwnBuildRebuiltIsNotFollowed`,
`TestAnotherMagpiesUpdateWaitsForTheGatewayThenRestarts`,
`TestUpdateClickedOverAnothersIsNotFollowedAgain` and
`TestBootNamesTheVersionThatServedThePage` in
[`update_follow_test.go`](../../internal/gui/update_follow_test.go), and
`update-served-anew.test.cjs`.

The page names the generated boot script `boot.js?v=<version>` (#7494,
MRQC-st), so a reload after an update asks for the new version's address
instead of reusing the previous version's file from the browser's memory
cache, which kept `pageVersion` old and reloaded the page every few
seconds. Its response stays `no-store`, with or without a version in the
address, and the page's own scripts and styles keep their content hashes.
`TestBootJSAddressFollowsVersion`,
`TestBootJSAddressKeepsVersionAsOneQueryValue` and
`TestVersionedBootJSKeepsNoStore` cover the address and the response.

A Remote magpie follows this one's version too (nnlrl_75403 on Discord).
`provider.KeepRemotesUpdated` (started with the updater, and by `magpie
serve`) runs `UpdateRemotes` 30 s after start and hourly: a released
build with automatic updates on asks each Remote magpie on an older
release (`GET /v1`) through `POST /v1/magpie/update` with the provider's
key, once in six hours for a version, and keeps the answer
(`RemoteUpdateOf`). On the other side `updater.updateAsked`
([`update_remote.go`](../../internal/gui/update_remote.go)) downloads
(`download`) and restarts once idle (`waitIdle`), or answers why not:
nothing newer, automatic updates or downloads off there (the user's
setting stands), or a copy it can't replace (`stuck`: container,
package with its command, a folder it can't write, a build from
source). `magpie serve`'s `serveUpdateAsked`
([`serve_update.go`](../../internal/cli/serve_update.go)) puts the
latest in where it runs from, one at a time and never elevated, and
`serveFollow` restarts into it. The provider's row on the Providers
page appends `remoteUpdate` (`remoteUpdateNote`: an English `say` and
`tip` the page translates) to its line: "updating to v…" for 30
minutes, or why it can't, with the command over it. See
`TestUpdateAskedByAnotherMagpie`, `TestRemoteUpdateNote`,
`TestServeUpdateAsked`, `TestRemoteMagpieAskedToFollow` and
`remote-update.test.cjs`.

An update can also be pushed to a Remote magpie from here (KaCli on
Discord), for a remote whose own link to GitHub is poor. A saved Remote
magpie's editor draws an Update row (`remotemagpie.js`, which draws
the Model names tick and the Library's and agents' switches too, all off
the core script) when
`/api/provider/pushlook` (`provider.RemotePushLook`) says it is behind
this magpie's latest release and can take one; Push update calls
`/api/provider/pushupdate` (`provider.PushRemoteUpdate`). That asks the
remote `GET /v1/magpie/update-push` for the release file it installs
from (`gateway.Pusher.PushAsset`), takes it from this magpie's own copy
or downloads it here (`update.ForPush`), and sends the release's signed
checksum list, its signature and any attestation bundles first alone
(`POST …?check=1`), then with the file as multipart. The remote
(`gateway.takePush`, [`update_push.go`](../../internal/gateway/update_push.go))
takes it only from the owner, as `/v1/magpie/update` does: a full,
unheld gateway key, never a web page (`Origin: null`, an app scheme,
`*.localhost`, a rebound Host), from another machine only while shared.
`update.PushedRelease` checks it as the remote's own download would be:
the ed25519 signature against its built-in key (required even with
`MAGPIE_UPDATE_FEED`), a version newer than its own, the asset it
installs from, and bundles that attest the signed checksum (none sent is
the attestation unknown); `update.ReceivePushed` hashes the file as it
comes. The updater (`updater.TakePush`) or `magpie serve`
(`servePusher`) then stages it with `download` reading the pushed file
and nothing else, and restarts once idle. The sender's row says
"updating to v…" (`pushed`). Containers, package managers' copies,
folders it can't write and builds from source refuse with the same
reasons as an ask. See `TestPushNeedsTheSignature`, `TestPushTaken`,
`TestPushNeedsAFullKey`, `TestPushRemoteUpdate` and
`push-update.test.cjs`.

See `TestRestartHandsTheGatewayOver` (the new version a second process,
a stream across the restart finishing whole, requests during it answered,
and the old one quitting only after its stream) and
`TestHandoverNotMadeRestartsAsBeforeOnceIdle` in
[`handover_unix_test.go`](../../internal/gui/handover_unix_test.go),
`TestRestartWaitsForWhatAHandoverCantCarry` in
[`handover_test.go`](../../internal/gui/handover_test.go), the gateway's
[`handover_test.go`](../../internal/gateway/handover_test.go), the
socket passing in [`handoff_test.go`](../../internal/handoff/handoff_test.go),
and `update-wait.test.cjs`.

### Restart magpie, with no update

What a user changes is meant to apply live, and most of it does; a restart
is the way out for what doesn't yet, without quitting and opening magpie by
hand (yansheng1003 on X: "请在刷新旁边增加一个重启按钮"). Settings › Version
has **Restart only** beside Check while no update is on
offer, named for what it does: a bare Restart beside Check read as
installing an update (realfxw on X restarted again and again on a
version newer than Daily's). It isn't shown once one is
found, downloading, downloaded (its Restart to update is the only one) or
blocked, nor with a newer version named or a download failed, whose own
buttons fill a narrow row (`renderUpdate`), and the tray's
restart item is always there: *Restart magpie*, *Restart to Update* once
one is ready (`trayMenuLabels`).

Both go through `restartSelfNow` in [`restart.go`](../../internal/gui/restart.go),
the updater's restart with nothing to install: `beginHandover` on a Mac and
Linux, so the gateway's requests carry on, else `update.Relaunch` or
`relaunchBinary` once this magpie has exited (Windows; requests in flight
there are cut). An update ready is installed on the way (`restartToUpdate`).
The page's `POST /api/restart {view}` answers 204 and quits (`leave`); a
relaunch that can't be arranged answers 400 and magpie runs on, the row
saying "Couldn't restart magpie". A browser on the app's page restarts the
app; `magpie web` runs again in its place (`webReexec`). `/api/update`
carries `run`, when this run started, and a browser's page reloads once a
run other than the one it restarted answers (`restartSelf` in
versionrow.js, imported when Restart is pressed). Every page of Settings is
drawn from one read of `/api/settings`; one that fails says so in the view
with Try again and is read again by itself, at 2, 4, 8 s up to every 30 s
(settingsunread.js, `settingsUnread`), where before the pages were left
blank with the error in the footer for 8 s (WaiooT on X,
`settings-unread.test.cjs`). See
`TestRestartStartsMagpieAgain`, `TestUpdateSaysItsRun`,
`TestTrayMenuLabels` and `version-restart.test.cjs`.

### Where Windows installs magpie

There is no installer: the Windows exe opened from Downloads, the Desktop
or a temp folder installs itself (`update.Settle`, called from `gui.Run`).
So does one still named as the site's download (`magpie-windows-amd64.exe`,
`… (1).exe`; `downloadName`) anywhere else, as a browser saving to
`D:\下载` or a download moved into a folder and updated in place there
leaves it, but only through the dialog below, never unasked: run there,
deleting the download deleted magpie, and every copy opened was an app of
its own to Windows (@XBJNTMs2mDbsvPH on X). Cancel on such a copy is kept
(`HKCU\Software\magpie` `NotInstalled`, the exe's path): it runs where it
is from then on, is not asked about again and never opens the installed
one in its place. A copy renamed (`D:\Tools\magpie.exe`) is left alone.
The first time, with nothing installed, it asks where in Windows' task
dialog (`installDialog` in
[`installdir_windows.go`](../../internal/gui/installdir_windows.go)): the
folder, Install, Change… and Cancel, in the tray's language, with a footer
naming the exe it was opened from, which can be deleted once installed:
the install copies it and never deletes it (@jiangshangmuyun on X: "the
original is still there"). Change… opens
the folder picker, and a folder picked gets `magpie` added unless it is
named that already (`update.InstallDir`). The default is
`%LOCALAPPDATA%\Programs\magpie`; another folder is recorded at
`HKCU\Software\magpie` `InstallLocation`, so the next exe downloaded
replaces the copy there without asking (feng_21795_78266 on Discord).
A folder only an administrator can write to (Program Files, Windows) or
one downloads land in is refused in the dialog (`update.Installable`), not
elevated: magpie is installed for the user alone (HKCU's Run, the user's
PATH) and updates itself without elevation, so an admin folder would
stop its updates. Cancel runs the exe where it is. The shortcut, App
Paths, autostart, the `magpie://` scheme, PATH and self-update all take
the running exe's folder, so they follow the choice. Uninstall forgets
the record (`update.ForgetInstallDir`) and leaves the program where it
is, as before. The question comes before anything starts, the gateway
included, since Install opens the installed copy in this one's place; so
a start no one can answer is never asked (`unanswerable`): `CI` set (any
CI service's), or a window station no one sees (a service, SSH). Such a
copy kept outside Downloads runs where it is, nothing recorded; one in
Downloads installs to the default as with no dialog. v0.1.4160 to
v0.1.4166's release check waited on the dialog with no gateway
(`TestNoInstallQuestionOnCI`). See `TestSettleAsksAboutADownloadKeptElsewhere`,
`TestSettleDeclinedElsewhereIsKept`, `TestDeclinedRecord`,
`TestSettleInstallsWhereTheUserChose`,
`TestSettleOffersTheChosenFolderAgain`, `TestInstallableRefuses` in
[`install_test.go`](../../internal/update/install_test.go),
`TestInstallWordsEveryLanguage` and `TestInstallDialogSaysTheDownloadCanGo`.

A folder on another drive (`D:\magpie`), or at the top of `C:`, has what the
drive gives every account: to change what is in it, magpie.exe included,
which then runs as the user. So the folder an install makes, and the exe,
`magpie.com`, `magpie.cmd`, `claude-magpie.cmd` (each of `update.Launchers`)
and a waiting update in it, are the user's, administrators' and SYSTEM's to
change and everyone else's to start only, from the moment each is made
(`appdir.MkdirProgram`, `appdir.CreateProgram`).
`update.KeepProgram` does the same at each start for what an older magpie
left, and for a portable exe, whose folder keeps its own permissions, since
it may hold other things (a Downloads folder on `D:`); the folders above are
held in place, so none can be renamed away. Entries the user gave by hand
stay. A folder another account of the computer owns, or one below it, is
refused in the dialog (`appdir.ErrOthersFolder`), and an exe already in one
runs with a line in the log. The `conpty` folder beside the exe is used only
when no other account put it or its files there. Not kept: exFAT and FAT32,
which have no permissions, a share, and a drive whose top gives everyone
full control of the folders in it. A portable magpie's own folder there isn't
put on PATH either: another account could put a `git.exe` in it, which would
run as the user in every terminal. Its command goes where an install would
(`comDir`, `appdir.OthersMayAdd`), as that of a magpie in Downloads does; a
PATH an older magpie wrote is left as it is. See `TestProgram*` in
[`appdir`](../../internal/appdir/program_windows_test.go),
[`update`](../../internal/update/program_windows_test.go) and
[`tuidrive`](../../internal/tuidrive/term_windows_test.go).

A magpie opened from Downloads runs beside whatever else was downloaded
there. Windows looks for a DLL asked for by its bare name in the program's
own folder first, and the window toolkit asks for `uxtheme.dll`,
`dwmapi.dll` and `winbrand.dll` that way, the first one before `main`: a
page that dropped a file of that name in Downloads had its code run in
magpie. [`internal/dllguard`](../../internal/dllguard/dllguard_windows.go),
the first import of `main.go`, has Windows look in its own folder only. It
imports nothing but `syscall`, so that Go runs it before the toolkit
(`TestImportsOnlySyscall`); `TestPlantedDLLs` in
[`dllguard_windows_test.go`](../../dllguard_windows_test.go) plants the
DLLs beside a program that links the toolkit.

## Verification

The session readers include Cursor CLI chat stores, Cursor editor project
transcripts and older editor `cursorDiskKV` conversations. CLI stores win
when the same session ID has a project transcript. Editor conversations are
read only and cannot be resumed by cursor-agent. A chat the editor still keeps
in `state.vscdb` (its `composerData:<id>`) is never deleted, the delete API
included: Cursor's own delete clears several keys of a database it holds open,
and its in-memory copy, which magpie can't do from outside. A project
transcript whose chat the editor no longer keeps (`fileMore.loose`: the store
was read and has no such chat, or there is no store) is files of its own and
is deleted as a CLI chat's are: `<id>/`, `<id>.jsonl` and `<id>.txt` in its
`agent-transcripts` folder (`cursorEditorPaths`), never the folder. A store
that can't be read says nothing, so no transcript is loose then. Each row of
an agent magpie deletes from has its delete; one it can't delete carries
`undeletable` (`cursor-editor`, `read-only`; `rowDeletable`), and the row's
delete is shown off with that reason as its tooltip, never left out (ysm119 on
Discord). A row without Resume, its terminal, Continue in, and a folder without
its ⋯, keep hidden room for them (`lanes`, `slot` in plugins/sessions/client.js),
so the right-hand columns line up on every row (`TestCursorRowsSayWhetherTheyCanBeDeleted`
in `cursor_editor_delete_test.go`, `sessions-cursor-align.test.cjs`).
Project transcripts contain no message timestamps or billing data; their
existing file modification time supplies the activity date, and tokens and
cost are not inferred. Database bubbles retain their own timestamps.
The editor database is opened as one read-only snapshot per listing, shared
by its chats and removed when the listing ends. Metadata changes invalidate
the cached summary even if the project transcript has not changed. See
[`cursor_editor.go`](../../internal/sessions/cursor_editor.go),
`TestCursorEditorTranscript` and `TestCursorEditorLiveDatabaseAndMetadataRefresh`
in [`cursor_editor_test.go`](../../internal/sessions/cursor_editor_test.go).

Messages without tokens or an active-time estimate still count as sessions
in the overview. Cursor and OpenCode conversations can be opened through
the existing transcript API, including CLI reasoning and tool calls. So can
Kimi Code's main agent, from its `wire.jsonl`: a turn's `turn.prompt` and
loop events from protocol 1.4 on (so a turn still running shows), and the
untimed `context.append_message` records of a session imported from
kimi-cli; Kimi Code's own timed messages repeat those and are skipped
([`transcript_kimi.go`](../../internal/sessions/transcript_kimi.go),
`TestKimiCodeTranscript`). Each reply in the conversation names its model
(#2253), muted after its first part and again where it changes inside a
reply: a part's `model` is what its own line in the agent's file names,
Claude Code's `message.model` (the model that answered; none for its own
`<synthetic>` lines), Codex's `turn_context.model` (the model the turn was
sent to), Pi's and omp's `message.model`, OpenCode's `modelID` or OpenCode
2's `model.id`. Kimi Code (whose model is only on a `usage.record` after
the reply), Cursor and a gateway transcript (which records the model asked
for, not the one that answered) name none, and nothing is guessed in their
place. The Usage page's per-request content doesn't repeat it. See
`TestTranscriptModel*` and `sessions-talk-model.test.cjs`. When the
selected date range is empty but
matching history exists, Usage offers **All sessions**, preserving the agent,
model, folder and search filters. See `sessions-empty-range.test.cjs`.

```sh
go test -tags nogui ./internal/gui
go test -run TestMainWindow ./internal/gui
GOARCH=amd64 CGO_ENABLED=1 go test -run TestMainWindow ./internal/gui  # as for an Intel Mac
go test -run TestWebView2 ./internal/gui   # on Windows: Wails' runtime lookup, missing and present
go test -v ./internal/fonts         # native discovery on each desktop OS
make test-ui                      # every internal/gui/tests/*.test.cjs, Chromium and WebKit
BROWSER=webkit node --test internal/gui/tests/click-scroll.test.cjs
```

`make test-ui` needs Node.js and Playwright (`playwright install chromium
webkit`). Set `NODE_PATH` when Playwright is installed outside the repo. The
Test workflow in CI does not run this suite, so a GUI change must run it
locally and report the result. See [`tests/README.md`](../../internal/gui/tests/README.md).

`TestMainWindowCorners` and `TestMainWindowRightToLeft` run on a Mac with a
desktop session, as CI's macOS job has, and show a few windows for some
seconds. On macOS 26 they check both designs, whatever SDK the toolchain
links against. CI builds them for arm64. Built for amd64 (under Rosetta on
Apple silicon), they check a program that names its SDK in
`LC_VERSION_MIN_MACOSX`, as go test links one for an Intel Mac. Their
presses are sent within the test's own process, and no system setting
changes.

### Agent visibility management

The Agents page's Manage button sits inside the list's footer beside the fold
control, and stays available when nothing is folded. The tray panel keeps its
existing fold control. The Manage agents dialog includes folded and hidden agents.
It also lists the Library's agents that have no row on the page (GitHub Copilot
read only through VS Code or Copilot (JetBrains), #10798), read from
`/api/library?glance=1`, shown hidden as the Library's `libHidden` has it and
left out of Select unconnected agents.
It lists the agents not hidden first, then the hidden ones under a line, each
group in the page's order, the Library's agents after the page's (xMopf7RF on
X). A row's group is the one it had when the dialog opened or when a save in it
last finished: selecting, searching and a state refresh from another window
move no row (a refresh changes the row's Hidden label only), and a save here
puts the saved rows in their groups at once, its selection cleared. See
`agent-manage-hidden-last.test.cjs`.
Search matches names and IDs; select all and invert apply to the search results,
while Select unconnected agents replaces the selection with matching agents not
on magpie (neither wired, added nor drifting). Selection survives search changes.
Hide selected and Unhide selected each save one arrangement through the existing
`POST /api/agents/arrange`, preserving order and agents outside the operation.
Only a successful save changes the list; a failure keeps the selection for retry.
While saving, Done, Escape and the backdrop cannot close the manager and expose
conflicting row actions. Closing is restored on either success or failure.
A completed save invalidates older in-flight state reads for the arrangement
fields only. Fresh reads still accept other windows' visibility changes; bulk
unhide does not add a lasting client-side override. These races are covered by
`agent-visibility-saving.test.cjs`.
While the manager is open, state refreshes update its visibility labels and
action availability in place, preserving the search, selection and keyboard focus.
These operations never connect, disconnect or edit an agent's files. Unhiding
still follows the existing Not set up folding rules. The dialog explains that
restoring visibility does not pin an unconfigured agent into the main list.
See `agent-bulk-visibility.test.cjs` for persistence, partial selection, failed
saves, narrow layouts and all five languages in Chromium and WebKit.

- The Gateway page's card opens DeepSeek's chat page (Chat page, `gw-chat`, `openChatPage` in `plugins/gateway/client.js`) at the address `gwShown` gives: the gateway's on this computer, through `/api/open`; on a page another computer opened (`remotePage`), `MAGPIE_PUBLIC_URL`'s or the address the page was opened at, in that browser's own tab, while magpie is shared. Not shared, such a page opens nothing, since 127.0.0.1 is the viewer's own computer and the page's port answers no client route until magpie is shared (`lanGuard`): the status line says to choose Local network on the switch below (GeorgeGogoC on X). It shows while the gateway runs and isn't paused, and sits with Restart gateway in one `.gw-acts`, so a narrow card wraps the two together. See [gateway routing](gateway-routing.md#deepseeks-chat-page), `gateway-chat-page.test.cjs` and `chat-page-remote.test.cjs`; a remote viewer's model picker shows once the gateway key is confirmed (`chat-page-key.test.cjs`).
- A gateway port another program holds names that program (pluoki on X). `gateway.NoteHeld` reads the holder with `proc.PortHolder` (lsof on the Mac, /proc on Linux, Get-NetTCPConnection on Windows) and, when the daemon is root's and unreadable, falls back to `tailscale serve status --json` for the port. Tailscale's line carries `tailscale serve --https=<other> http://127.0.0.1:<port>`. The sentence (`PortHeld.Sentence`) goes to the `magpie serve` standby line and bind error, the app's log, `gatewayHeld` in `/api/state` (Gateway page) and Start's `taken` answer. A holder that can't be read says nothing, and the old wording stands. Nothing is killed or touched. See `TestWhoHolds`, `TestListenErrorNamesTheHolder`, `TestPortHolderNamesTheProgram` and `gateway-port-holder.test.cjs`.
- A port Windows reserves (a Hyper-V, WSL, Docker or winnat excluded range) is said as that, not as another program (Shen Bao on Discord: netstat showed nothing on 3425). bind answers WSAEACCES (10013) with no holder, and `proc.PortReserved` is the one check for it, shared by the gateway's listen (`listenHeld` in `portbusy.go`: `PortHeld.Reserved`, Start's `reserved` answer), Settings' port (`errPortBlocked`), the app's page in a browser (`busySays`, `StartWeb`), the MCP OAuth callback and the sign-in callback (`callbackBlocked`). A program bound with SO_EXCLUSIVEADDRUSE gets the same errno, so the holder is still asked first, once per reserved port while the GUI retries. The line names another port in Settings and `net stop winnat` / `net start winnat` as administrator. magpie never moves to another port by itself: agents, scripts and remote magpies are pointed at the one set. See `TestPortReserved`, `TestListenErrorSaysWindowsReservesThePort`, `TestGatewayStartSaysAReservedPort`, `TestReservedPortsAreNotCalledTaken` and the reserved cases in `gateway-port-holder.test.cjs` and `gateway-port.test.cjs`.

### Agents on other computers

The Agents page's second tab, Other computers (This computer's list is
the first; beside the sidebar they are its rows under Agents, `NAV_SUBS`,
and on a phone they are in More), lists who called this gateway from
another computer in the last 30 days (#8318, phase 1; AGI_on_the_way on X,
wangtx-wtx, sandro1123). It reads `GET /api/agents/remote`
(`remote_agents.go`), which folds the usage log (`usage.RemoteCallers`,
memoized over the log's full blocks as `ProviderLastUsed` is): one row per
device, agent and gateway key, with its key's newest name, when it was last
seen and the model and provider of its newest answered call. A failed call
moves last seen but not the model. The agent is the gateway's own judgement
of each call (`agentOf`: the client's User-Agent and headers); a caller that
is no agent magpie knows (a script, a service) is read-only, with no agent's
icon. A call is another computer's when another magpie passed it on (`Via`),
a proxy here named the client (`ClientFwd`), or its address isn't loopback;
this computer's own LAN addresses are left out (`gateway.ClientName`).
Turned-away, reported, probe and magpie's own calls, and rows kept before
the address was, are not counted; another computer's own calls, brought
here by sync, are kept apart from the log and never reach it. The device is `Via`, else the
proxy's client ("{client} via {proxy}"), else the name the gateway's lookup
found for the address (`clientNames`, as the Routing page's agent nodes),
else the address; #2966's per-computer identity doesn't exist yet. A log
that is there but can't be read says so in one line, never "none". The
section is drawn by `remoteagents.js`, imported once Agents is the page
open in the window or a browser (`remoteAgentsAt`, from `renderAgents`
and `show`; never the panel, never while another page is open), asking
at most every 30s. The tab says how many computers it lists; with none it
says how to pair one (add this magpie as a Remote magpie on the other
computer and tick "List this computer's agents on this remote"), since
AGI_on_the_way on X, after phase 1, didn't find it under a long list and
shown only once a computer had called. The tab picked is kept
(`magpie.agentsTab`), and the finder has it. A gateway that hides the
Agents page (`gatewayHides`) draws it on the Gateway page under Gateway
keys, as a section shown once a computer has called. It is read-only: nothing is asked of or written on the
other computer, and like the rest of `/api` a gateway key never reaches it.
See `TestRemoteCallersByDeviceAgentAndKey`, `TestRemoteAgentsByDevice` and
`remote-agents.test.cjs`.

A computer whose magpie reports its agents (phase 2, `POST
/v1/magpie/agents/report`, [Remote magpie APIs](gateway-routing.md#remote-magpie-apis))
is a card of its own, the one heard from last first, before the cards of
callers only (`devices` in the same answer, `gateway.ReportedDevices`). Its
head is its name, with the account magpie runs as there when two share a
name (and the id's start when those match too), and "Reported {when}".
Each agent it reported is a row with its key, "Set to {model}" (with its
effort) and, when its calls here have a model, "Last used {model}" with
when it was last seen: what it is set to there beside what reached this
gateway, so a model changed on a server can be seen to have taken. A
caller another magpie passed on (`Via`) is folded into that computer's card
(`reported`) when one computer alone reported under its name and key; one
it didn't report is a row there as before. A computer with no agent
connected says "No agents found". A computer whose key was turned off or
removed isn't listed, and the key's name is its name now. A reports file
that can't be read says so in one line, and the callers are still listed.
The switch is in a Remote magpie's editor beside the Library's switches,
in sight, not under Advanced, with "Connect new agents to this remote"
under one Agents heading (`reportAgents`,
`agent.SetReportAgents`; off tells the remote to forget this computer).
These four switches are drawn by `remotemagpie.js` with Model names, off
the core script; `drawEditor` puts their values in the draft before the
editor takes its baseline (a saved one's all four, a new one's two agent
switches), so an editor opened and closed untouched asks no Discard.
`TestRemoteAgentsReported`, `remote-agents.test.cjs` and
`remote-connect-agents.test.cjs`.
