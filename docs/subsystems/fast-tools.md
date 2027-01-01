# Fast tools

magpie's own Antigravity plugin. It does in one call what an agy session
otherwise spends several turns on, and tells a new conversation where it is.
It is for Antigravity only (the CLI and the app read the same
`~/.gemini/config/plugins`). It holds no third-party code and works on any
model, the gateway's or not.

## Responsibilities and boundaries

- A stdio MCP server, `magpie fast-tools mcp` (server `fast`), with four tools
  ([`internal/fasttools`](../../internal/fasttools)):
  - `batch_search`: up to 20 text, regex or glob queries and read-only git
    commands in one call ([`search.go`](../../internal/fasttools/search.go)).
    Regexes are multi-line (`^`/`$` per line) and CRLF files match like LF
    ones. Git takes an allow-list of read-only subcommands, and `gitNever`
    refuses the options that would have one write, run or page, read the way
    git reads them (`neverIn`): cut short (`--open-f=`), behind other letters
    (`-nO…`), and after a `--` too, which can be another option's value.
    `branch` and `tag` always get `--list`, `reflog` always `show` (`listed`),
    and what shows a file runs no text conversion of the project's
    (`--no-textconv`).
    Every git the tools and the hook start goes through
    [`internal/gitrun`](../../internal/gitrun/gitrun.go), which has it run no
    program that the project's own git config names: a folder unpacked from an
    archive brings its `.git/config`, and an agent can write one. git's own
    settings stand in for the file monitor, hooks (in the config too, git
    2.54), filters, merge drivers and signature programs named there; the
    user's own stay, and so do `git lfs` and git-crypt as they write
    themselves. The answer says which were left out, since a filtered file
    can then read as changed. Submodules aren't looked into, and the options
    that would (`Inside`) are refused. A repository whose config leads to
    another computer on Windows isn't opened
    (`TestGitRunsNoProgramOfTheProjects`, `TestNothingOfTheFoldersIsRun`,
    `TestTheUsersOwnIsRun`, `TestWithout`,
    `TestConfigDoesNotLeadToAStrangersComputer`).
  - `read_slices`: up to 20 files' line ranges. A file over 250 lines comes
    as an outline first ([`slices.go`](../../internal/fasttools/slices.go),
    `outliners`: line patterns per extension, not a parse). An image
    (`isImage`, by its bytes or its name; an SVG is text) answers only that
    the built-in file viewer shows it, so the model looks at screenshots and
    mockups itself.
  - `apply_edits`: up to 100 edits across files, made in memory and written
    only when every one applies (`bestEffort` writes what applies). Each file
    goes through temp-and-rename, keeping its mode, its CRLF line ends and a
    symlink's target. `dryRun` writes nothing; `verify` runs one command
    afterwards ([`edits.go`](../../internal/fasttools/edits.go)). A miss says
    where the text nearly is (`nearest`).
  - `run_checks`: up to 8 commands side by side, in bash when there is one.
    Only failures show their output (the last 40 lines / 2400 bytes). A
    timeout ends the command's whole process group (`ownGroup`)
    ([`checks.go`](../../internal/fasttools/checks.go)).
  - Every result is capped at 8000 bytes (`outCap`). Antigravity puts a longer
    MCP result in a file and the model needs another turn to read it.
  Asked nothing for a while, the server waits as the small helper program and
  is magpie again for the next message, as `magpie mcp image` is
  ([library.md](library.md), [`internal/mcpnap`](../../internal/mcpnap/mcpnap.go)).
- A SessionStart hook, `magpie fast-tools session-start`
  ([`session.go`](../../internal/fasttools/session.go)): the workspace path,
  git branch and changes, the project kind, the top-level entries and a line
  on batching, capped at 1500 bytes. It answers
  `{"injectSteps":[{"systemMessage":{"systemMessage":…}}]}`. With no
  workspace it can read, it answers `{}`, so a failing hook never stops a
  conversation.
- Rules, `rules/AGENTS.md` (`rules` in
  [`plugin.go`](../../internal/fasttools/plugin.go)): when to reach for each
  tool. They go upstream with every turn, so they name neither magpie nor a
  vendor's limits.
- Not covered: other agents, the Library (it does not read agy's plugin
  folders, so `fast` never shows as a found server), and approvals: agy asks
  before an MCP call as it does for any server, except in its always-proceed
  mode.

## Source of truth

The plugin folder, `~/.gemini/config/plugins/fast-tools` (`fasttools.Dir`):

| File | What |
| --- | --- |
| `.magpie.json` | `{"fastTools": N}`, magpie's mark and the `rulesVersion` that wrote it. Written first. |
| `mcp_config.json` | server `fast`: magpie's program, `fast-tools mcp`, every tool `eager` |
| `hooks.json` | `fast-tools.SessionStart`, the hook command, timeout 5s |
| `rules/AGENTS.md`, `assets/logo.svg` | the rules, the icon |
| `plugin.json` | name, displayName, version `1.0.N`, description, logo. Written last. |

The mark lives in its own file because `agy plugin validate --strict` fails on
a plugin.json field it doesn't know. The plugin is on (`fasttools.On`) when
the mark is above 0 and plugin.json is there.

## Runtime paths

- **On / off:** the Antigravity CLI's `fasttools` field
  ([`agyFastTools`](../../internal/agent/agy.go)), on the Agents page or
  `magpie agy fasttools on|off`. It is `Own` and `Quiet`: the user's setting,
  not wiring, so Disconnect leaves it. A distro's agy (WSL) has no field,
  since there is no magpie there to start. `on` calls `fasttools.Write` with
  `update.Program()`; `off` calls `fasttools.Remove`.
- **Kept current:** at gateway start, `keepFastTools`
  ([`gateway/fast_tools.go`](../../internal/gateway/fast_tools.go), started
  from `gateway.go`) calls `fasttools.Keep`. That rewrites a plugin that is on
  when the magpie it starts is gone (the app moved or was reinstalled at
  another path) or when an older `rulesVersion` wrote it. A plugin that
  starts another magpie still there is left alone, so two magpies don't take
  it back from each other on every start. Keep never turns the plugin on.
- **Started by agy:** the MCP server and the hook run with the plugin folder
  as their working directory. So a tool call needs `cwd`, the workspace's
  absolute path: `root` refuses a relative one when the process sits in the
  plugin folder. The hook reads the workspace from its input
  (`workspacePaths`, then `cwd`; paths or `file://` URIs). The hook command
  goes through `sh -c` on unix and `cmd /c` on Windows, quoted for each
  (`hookCommandOn`).

## Constraints and failure behaviour

- magpie touches only a folder with its mark. `Write` and `Remove` return
  `ErrNotOurs` when the user's own `fast-tools` plugin is there. A
  half-written folder (the mark, no plugin.json) is still magpie's, isn't a
  plugin to agy, and is written over or removed.
- Commands run through `proc`. Git always starts from `gitCommand`: with no
  pager, external diff or prompt (`gitEnv`), and with
  `safe.bareRepository=explicit`, since a folder among a project's files that
  is laid out as a repository brings its own config, which names programs.
  The user's own config and the workspace's `.git/config` do count.
- On Windows a path on a stranger's computer (`uncpath`) is refused before
  anything looks at it: a call's `cwd`, a file's path, and any word of a git
  query (`strangersIn`). Git isn't started where the folder's `.git` file or
  commondir leads to one (`uncpath.GitLedAway`,
  `TestGitIsNotLedToAStrangersComputer`).
- Only an ordinary file is opened (`readFile`, and `projectLine`'s own
  look): the open of a named pipe among a project's files never returns
  (`TestSessionOpensNoPipe`, `TestToolsOpenNoPipe`).
- Package-level regexps are `lazyre`, because this package's init runs on
  every magpie launch.
- When `rules` or what `Write` writes changes, raise `rulesVersion` so `Keep`
  brings every user's plugin up to date.
- The rules and the snapshot add a way of working; they never forbid or
  hand off one of agy's own tools. A rule that kept the main model from
  reading images (another Antigravity plugin's, reported on X on 11-28)
  made its frontend work visibly worse, since it designed without seeing.

## Verification

- `go test ./internal/fasttools ./internal/agent -run 'Fast|Agy|Plugin|Session|Batch|Slices|Edits|Checks|Serve|Root|Hook'`
  (through `mote-run`). Each guard was broken by hand and goes red:
  all-or-nothing edits, the git allow-list and its guards
  (`git_guard_test.go`), Keep's checks, `ErrNotOurs`, the plugin-folder
  `root` refusal, and `ownGroup`
  (`TestRunChecksTimeoutEndsTheGroup` checks that the child is gone).
- GUI: `internal/gui/tests/agy-fasttools.test.cjs`.
- A real check: `magpie agy fasttools on` in a sandbox HOME, then
  `agy plugin validate ~/.gemini/config/plugins/fast-tools --strict --json`
  (no findings) and `agy plugin list --json` (rules, MCP `fast`, hook
  `fast-tools`).
