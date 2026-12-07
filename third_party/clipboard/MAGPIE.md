# clipboard v0.1.4, as magpie builds it

github.com/atotto/clipboard v0.1.4 (BSD-3-Clause, LICENSE here), its non-test
files as released, with two startup-latency changes:

1. clipboard_unix.go: `init()` moved behind `sync.Once` (`ensureCommands`), run on
   the first `ReadAll` or `WriteAll`. Upstream's `init` ran up to eight
   `exec.LookPath` walks across `PATH` on every magpie launch (including
   `magpie statusline` on every agent turn and `magpie version`), costing
   ~130–160 ms per invocation under WSL2 where `PATH` includes 9P Windows mounts.
2. clipboard_windows.go: `user32` uses `syscall.NewLazyDLL` and `NewProc`
   instead of eager `MustLoadDLL` / `MustFindProc` at package init.

go.mod's replace points here. To take a new upstream version, copy its non-test
files over these and re-apply those two changes.
