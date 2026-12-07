# govalidator v0.0.0-20230301143203-a9d515a09cc2, as magpie builds it

github.com/asaskevich/govalidator v0.0.0-20230301143203-a9d515a09cc2 (MIT,
LICENSE here), its non-test files as released, with one startup-latency change:

- Added `lazy.go` (`lazyRegexp`, compiling via `sync.Once` on first
  `MatchString` / `ReplaceAllString`) and changed the 47 unexported package-level
  `regexp.MustCompile(...)` variables in `patterns.go` and `validator.go` to
  `newLazyRegexp(...)` (plus removing the unused `regexp` import in
  `patterns.go`).
- Populated `InterfaceParamTagRegexMap` and `ParamTagRegexMap` in `types.go`
  lazily via `sync.Once` (`ensureInterfaceParamTagRegexMap` /
  `ensureParamTagRegexMap`, called from `validator.go`), keeping the exported
  map variables and preserving caller-registered entries while satisfying
  `TestNoEagerPackageRegexps`.
- Ran `gofmt` on `types.go` and `validator.go` so CI's `gofmt -l` passes.
- Upstream eagerly compiled all 57 regexes at `init()` on every magpie launch
  (only pulled in transitively via `sigstore-go` -> `rekor` for
  `govalidator.IsEmail`), costing ~952 KB and ~6,200 allocations per invocation.

go.mod's replace points here. To take a new upstream version: copy its non-test
files over these and re-apply the `newLazyRegexp` change; upstream's own tests
(`GOWORK=off go test .`) pass with it.
