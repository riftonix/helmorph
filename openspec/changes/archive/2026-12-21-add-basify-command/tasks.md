# Helmorph Basify Command Tasks

## 1. Core Extraction, Subtraction, and Self-Verification

- [x] 1.1 Implement `Basify` in `internal/helmorph/basify.go` with strict-presence majority extraction (rule 1A, threshold `N/2 + 1`), recursive map descent, atomic comparison for scalars/lists/`null`/mixed types, overlay subtraction with empty-map collapsing, and pre-write YAML round-trip + Helm `mergeValueMaps`/`CoalesceTables` equivalence self-checks. Verify with `go test ./internal/helmorph/...`.
- [x] 1.2 Add compact table-driven unit tests with inline YAML fixtures in `internal/helmorph/basify_test.go` covering 2/3/4/5 input files, strict majority thresholds (`2/2`, `2/3`, `3/4`, `3/5`), absent keys never extracted, nested maps and empty-map collapsing, explicit `{}` majority, atomic list comparison, explicit `null` and mixed types, empty YAML inputs, non-mapping/invalid YAML rejection, and the lossless Helm merge/coalesce invariant for every case. Verify with `go test -v ./internal/helmorph -run TestBasify`.

## 2. CLI Command and Documentation

- [x] 2.1 Implement `newBasifyCmd` in `internal/cli/basify.go` and register it in `internal/cli/root.go` with `helmorph basify [--rewrite] <values1.yaml> <values2.yaml> [values3.yaml...]`, enforcing `>= 2` file arguments, duplicate detection via `filepath.Clean` and `os.SameFile`, directory rejection, writing base YAML to `stdout` before touching disk, and atomic in-place rewrites via `renameio.WriteFile` preserving file permissions when `--rewrite` is set. Verify with `go test ./internal/cli/...`.
- [x] 2.2 Add compact table-driven CLI tests in `internal/cli/cli_test.go` covering default read-only mode (input files untouched), `--rewrite` mode (pruned overlays, `{}` when fully covered, preserved file mode), rejection of `< 2` arguments, duplicate paths and symlink/relative aliases, invalid YAML, and failing `stdout` write leaving input files unmodified. Verify with `go test -v ./internal/cli -run TestBasify`.
- [x] 2.3 Document `helmorph basify` (usage, rule 1A semantics, `--rewrite` behavior, and caveats) in `docs/reference/README.md` and confirm the documented command signature matches `helmorph basify --help`.

## 3. End-to-End Verification

- [x] 3.1 Run the full test suite (`go test ./...`) and confirm all existing `convert`, `verify`, and new `basify` tests pass with zero regressions.
