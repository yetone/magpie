# jsonschema v6.0.3, as magpie builds it

github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 (Apache-2.0, LICENSE here),
its non-test files as released, with two changes. go.mod's replace points
here.

1. The drafts' metaschemas are compiled the first time a schema is
   (`Compiler.Compile` calls `ensureDrafts`), not in `init`. Upstream's
   init cost every magpie launch ~1.7 MB and ~21,000 allocations though
   most compile no schema. Files: draft.go (init -> loadDrafts behind
   sync.Once), compiler.go (Compile ensures the drafts; loadDrafts
   compiles through the unexported compile).

2. The work a schema may take is bounded (room.go): a caller's schema of
   1 KB could take hours to check a value against, and one of 9 KB 400 MB
   to compile. `Compiler.MostWork` bounds Compile, `Schema.ValidateWithin`
   a check, and `ValidationError.Short` the text of a failure. Whatever
   grows faster than the schema and the value pays with `room.spend`
   before it is done: a schema compiled, a reference looked for, a root
   cloned, a pattern compiled or run, a number read, a value compared, an
   error kept, the names an unevaluated keyword holds. Without a bound
   (`Compile`, `Validate`) nothing is refused, as upstream. Also: the
   queue of a Compile finds a schema by its place in a map, not by going
   through it, and a number with an exponent past a million, which
   upstream reads as nil and panics on, is an invalid value. Files:
   compiler.go, root.go, roots.go, objcompiler.go, validator.go, util.go,
   vocab.go, output.go.

To take a new upstream version: copy its non-test files over these and
make the same changes again; upstream's own tests (`go test .` in the
module, GOWORK=off, util_test.go's `equals` and `writeHash` given a nil
room) and the JSON Schema Test Suite pass on it, bounded or not.
