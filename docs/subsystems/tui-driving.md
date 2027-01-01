# TUI driving

`internal/tuidrive` runs an agent's interactive terminal UI in a terminal
of magpie's own and lets a driver read what it draws and type to it, as a
person at a keyboard does. The agent is the real program in its real
interactive mode: nothing is translated or re-implemented, so what the
vendor sees is its own client's requests.

The first driver is Claude Code's (`internal/claudetui`, the
[Claude subscription bridge](claude-subscription-bridge.md)'s interactive
mode). The package holds what is the same for every agent; what an agent's
screens say, how a message gets into its prompt and where its answers are
read from belong to that agent's driver.

## What the package owns

- **The terminal** (`Term`, [`term.go`](../../internal/tuidrive/term.go)).
  `Start(path, args, env)` runs the program in a terminal of `Cols` by
  `Rows` (200 by 50). The environment is the driver's, whole: the package
  adds nothing to it.
  - On macOS and Linux it is a pty from `/dev/ptmx` (`pty_darwin.go`,
    `pty_linux.go`), the agent in a session of its own with the pty as its
    controlling terminal ([`term_unix.go`](../../internal/tuidrive/term_unix.go)).
    `Stop` sends SIGTERM, then SIGKILL to the process group after 3s.
  - On Windows it is a pseudo console
    ([`term_windows.go`](../../internal/tuidrive/term_windows.go)). Before
    Windows 11 24H2 (build 26100, `wholeConPTY` in `conpty.go`) it
    prefers a `conpty` folder beside magpie.exe, then the ConPTY a release
    carries (`internal/conptypair`), over the system's, which loses parts
    of a long paste (#5205, magpie-community/plugins#2080; `OldConsole`
    says when the system's is in use there). `Stop` closes the console, then kills the agent after 3s.
  - `EndSignals` are the signals a driver ends on, its agent with it.
  - `Attach(rw)` reads a terminal a program already runs in. Tests use it.
- **Reading** (`read`). It keeps what the agent draws, answers the
  cursor-position (`ESC[6n`) and device-attributes (`ESC[c`) queries, then
  the driver's own `Replies` (each `Ask` seen is answered with its
  `Answer`; Claude Code's driver sets none), and goes on past EAGAIN from a non-blocking master (#4834). `Ended` records
  the exit only once what the agent wrote before it has been read. On a
  terminal that stays open (Windows) that means until it goes quiet. Either
  way it waits 2s at most (#5283).
- **The screen** has three views:
  - `Plain` is what was drawn since the last `ClearScreen`, escapes taken
    out (`ANSI`).
  - `Now` is the screen as it stands, on a `Grid`
    ([`screen.go`](../../internal/tuidrive/screen.go)). A pseudo console
    sends only the cells that changed, so the stream alone misreads a
    redraw. The grid is made on the first bytes drawn.
  - `Seen` is `Plain`, or `Now` once nothing has been drawn since the clear
    for `redrawWait` (1.5s): the key was turned away, and nothing will be
    drawn for it.

  `LastScreen` is the tail an error quotes. With nothing drawn it says so,
  and adds the driver's `Undrawn` reason.
- **Hooks** run under the screen's lock (`Locked`), so what a driver keeps
  of the screen changes with it. `OnDraw(g)` runs after each piece drawn,
  and `OnClear` runs on `ClearScreen`. Claude Code's driver keeps the
  `/usage` panel this way: it can be drawn only for a moment.
- **Dialogs** (`Dialog`, [`dialog.go`](../../internal/tuidrive/dialog.go)).
  A dialog is matched at the foot of the screen. Its option rows (by their
  words) must have no more than `Foot` characters under them, and its words
  must be within `Body` of them. The same words further up are history (a
  resumed conversation), not the dialog. `Heading` matches a screen by its
  heading. `LastMatchNear`, `LastAt` and `TailAfter` are the pieces.
- **What a silent agent waits on** (`Waiting`,
  [`waiting_unix.go`](../../internal/tuidrive/waiting_unix.go)). It lists
  the agent's descendants with their age, and the agent's RSS. The kernel
  is asked, `sysctl` on macOS and `/proc` on Linux, for at most
  `waitingLongest` (2s): the answer is part of an error written as the run
  ends, in the 3s its caller kept to read it. `ps -A` was run for this, and
  on a busy computer it answered too late (#11233;
  `TestShimSaysWhatAnUndrawnClaudeWaitsOn` gives the helper a `ps` that
  never answers). There is none on Windows.
- **`Deadline`** reads a caller's deadline given as Unix milliseconds.

## What a driver owns

- the program's arguments and environment (`childEnv` for Claude Code);
- the state machine from start to ready: which dialogs to answer and how
  (trust, onboarding, sign-in);
- how a message is typed or pasted, and how to tell it arrived whole (paste
  marks, `imagePad`, `cutHint` on top of `OldConsole`);
- where its answers come from. Claude Code's driver reads its transcript and
  the tap, never the screen;
- the words of its errors, and `Undrawn` (Claude Code names a Keychain wait);
- any terminal query its agent waits on beyond the two the package answers
  (`Replies`). agy 1.5.17 asks for the secondary device attributes
  (`ESC[>c`) and draws nothing until it has them.

## Another agent: agy

`TestDrivesAgy` ([`agy_test.go`](../../internal/tuidrive/agy_test.go))
drives a real agy (Antigravity's CLI) with the package and nothing of
Claude Code's. It runs when `MAGPIE_TEST_AGY_BIN` names an agy. agy starts
in a sandbox HOME, on an API key, against a fake Gemini on loopback. Every
other host goes to a proxy that isn't there, and `SSH_CONNECTION` keeps
agy's sign-in out of the system keyring. The test:

1. waits for agy's prompt (`? for shortcuts` in the footer, no
   `esc to cancel`);
2. pastes a message with paste marks, then Enter;
3. reads the answer from agy's transcript
   (`~/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/transcript_full.jsonl`,
   the `PLANNER_RESPONSE` row);
4. checks the answer on `Now`.

agy draws in place with relative cursor moves, not on the alternate
screen, so `Plain` and `Seen` have its answer in pieces; the grid has it as
shown.

Magpie serves Antigravity through the agy-cli plugin, which runs the real
agy over ACP (`agy acp`). On an API key, the TUI, `-p` and ACP send the same
main request, headers included, and the TUI and ACP both send the title
request first. `-p` is the one that can be told apart. The Google sign-in
path was not compared, as that needs a real account. magpie itself has no
agy driver; the agy-tui plugin drives agy's TUI through `magpie tui-helper`
(below).

## A plugin's terminal: `magpie tui-helper`

A plugin is JavaScript in the plugin host, with no terminal of its own.
`magpie tui-helper` ([`internal/tuihelper`](../../internal/tuihelper/tuihelper.go))
is this package's `Term` for it: the plugin spawns the helper and speaks JSON
lines with it. The host gives every plugin `MAGPIE_EXE`, this magpie's own
path (`hostEnv` in [`host.go`](../../internal/plugin/host.go)), so a plugin
starts the helper that came with the magpie it runs in. On macOS and Linux a
release also carries the two helpers, and magpie's own MCP servers
([library.md](library.md)), built alone as a small program
([`internal/helperexe`](../../internal/helperexe/helperexe.go), `-tags
packedhelper`, built by the Makefile from `./internal/helperexe/cmd`). The
host writes it once under the temporary folder, in a folder of the user's own
(0700, checked for owner and mode, the file reused when its size matches), and
gives plugins its path as `MAGPIE_HELPER_EXE`. agy-tui starts `tui-helper` as
that program while the file is there and as `MAGPIE_EXE` otherwise; the tool
server the helper names is then the small program too (`os.Executable`). Each
helper takes ~3 MB less footprint and less than half the instructions to start
than the whole magpie, whose 400-odd inits it never used. It is also what
`magpie mcp image` and `magpie fast-tools mcp` wait as between messages
([`internal/mcpnap`](../../internal/mcpnap/mcpnap.go)). It links 15 of
magpie's packages: tuidrive starts the agent and reads its memory through
[`internal/proc/bare`](../../internal/proc/bare/ask.go), the part of proc that
reads no settings (on Unix a command needs no window hidden, no batch wrapped
and no WSL switch read), so proc's settings, catalog, redact and edit stay out.
Nor does it link net/http: the tool server's callback and the Bridge speak
HTTP/1.1 by hand, one request a connection, plain HTTP to this computer
([`internal/tuitools/wire.go`](../../internal/tuitools/wire.go)), which keeps
TLS, x509 and HTTP/2 out (38 inits, ~17M instructions to start). Its
random token and call ids come from /dev/urandom
([`random.go`](../../internal/tuitools/random.go)), not crypto/rand, whose
FIPS generator and math/big were 14 more inits.
When a new version's copy is written, those of others older than a day are
dropped.

- stdin: `{"start": {"path", "args", "env", "dir", "replies"}}` once
  (after `tools`, when the agent is to have the caller's tools), then
  `{"write": "…"}` (typed to the program), `{"result": …}` (below) and
  `{"stop": true}`.
- stdout: `{"started": true}`, `{"screen": "…"}` (`Now`, each time it
  changed, at most every 50ms), and last `{"exit": {"code", "error"}}` or
  `{"error": "…"}` when it couldn't start. Before the end, `{"error": …}`
  is a line that couldn't be done (a write, a result) and nothing more.
- The environment is the one given, whole. With no `env` it is the
  helper's own, as the plugin spawned it, so the proxies the host adds to a
  plugin's programs (`proxied` in host.js) reach the agent.
- `replies` are `Term.Replies`: what the agent asks the terminal beyond the
  two the package answers.
- The program ends with the helper: stdin closing (the plugin gone),
  `stop`, or a signal in `EndSignals`.

### The caller's tools

An agent in its terminal runs its own tools unless it is given others. The
helper gives it the caller's, the way Claude Code's runs have had them:
an MCP server of magpie's that hands each call back and holds it until the
caller answers ([`internal/tuitools`](../../internal/tuitools/)).

- The first line is `{"tools": [{"name", "description", "inputSchema"}]}`
  (MCP's shape). The helper answers `{"mcp": {"command", "args"}}`: magpie's
  own path and `mcp-helper <callback file> <tools file> <listed file>`. The
  plugin writes that server into the agent's own MCP configuration (an
  account's own, never the user's), then sends `start`.
- The helper listens on 127.0.0.1 for the server's calls
  (`tuitools.Bridge`), under a 24-byte random token. The address is in a
  0600 file in a 0700 folder of the run's own, so the token is on no
  command line; the folder goes when the helper ends.
- `{"listed": true}` says the agent has listed the tools. A first message
  sent before it may find none, as Claude Code's did (`claudetui`'s
  `listed`, the same file).
- `{"call": {"id", "name", "arguments"}}` is a call the agent made. The
  agent waits on it until `{"result": {"id", "content", "isError",
  "tools"}}`. A string `content` is one text block, anything else goes as
  MCP content blocks; `tools`, when set, replace the tools offered and are
  listed to the agent before it has the result (a ToolSearch).
- `{"dropped": "id"}`: the agent stopped waiting (its tool server ended).
  Calls still held when the program ends are refused.

What stays the plugin's, as it differs by agent: where the agent reads its
MCP servers, the name it gives the tools (a prefix), turning its own tools
off (agy's PreToolUse hook), and how a call held across two HTTP requests
is found again. `mcp-helper` is `claude-mcp-helper` by a name that isn't
Claude Code's; Claude Code's runs keep the old name, and the gateway is
their callback, not a Bridge.

The helper and `mcp-helper` run in `Main` before anything of magpie's
starts (`CheckEnv`, the app folders): the plugin starts the helper with the
agent's HOME, the agent starts the tool server with it, and magpie must
create nothing there. On Windows it runs the program in ConPTY, as
`Term` does for Claude Code there; the helper's tests are Unix only, and
it hasn't been tried on Windows.

The agy-tui plugin (magpie-community/plugins `packages/agy-tui`) is its
first user. It drives agy's TUI as `TestDrivesAgy` does, one agy a request
in a folder of its own, and reads the answer from agy's transcript.

## Contracts

- The package changes no driver's behaviour. It was taken out of
  `internal/claudetui` with the same sizes, timings, escape answers and
  ordering. `Feed` is the one way bytes reach the screen; `read` uses it,
  and tests feed recorded screens through it.
- Hooks are called under the lock: they must not call `Locked`, `Now`,
  `Plain` or anything else that takes it. Inside a hook, use `NowLocked`
  or the grid it is given.
- `Changed`, `Exited`, `Exit`, `Plain` and `LastScreen` are safe on a nil
  `*Term`, as a driver's zero value is in its tests.

## Verification

```sh
go test ./internal/tuidrive/ ./internal/claudetui/ -count=1
go test ./internal/tuihelper/ ./internal/tuitools/ -count=1
go test ./internal/plugin/ -run TestHostToldMagpieExe -count=1
GOOS=windows go vet ./internal/tuidrive/ ./internal/claudetui/ ./internal/tuihelper/ ./internal/tuitools/
```

`TestEndedAfterLastWordsRead` and `TestReadPastEAGAIN` cover reading.
`TestDrivesAgy` (with `MAGPIE_TEST_AGY_BIN`) drives a real agy.
`TestGridDrawsInPlace` covers the grid. `internal/tuihelper`'s tests run
the helper on pipes (typed and drawn, replies, the caller gone, no env,
and the tools: `TestToolsCalledAndAnswered` with a fake agent that starts
the named server and calls through it, `TestToolsGoneWithTheProgram`);
`internal/tuitools`' `TestBridge*` run the tool server as its own process
against a Bridge,
`TestHostToldMagpieExe` and `TestHostToldHelperExe` the host's `MAGPIE_EXE`
and `MAGPIE_HELPER_EXE`, and `internal/helperexe`'s tests the folder checks,
the stale copies and what the small program links. `TestDescendants` and `TestEtime`
cover `Waiting`. The Claude Code driver's own suite (`internal/claudetui`
and the gateway's `claude_tui_*` tests) runs the whole path against a fake
Claude Code in the pty.
