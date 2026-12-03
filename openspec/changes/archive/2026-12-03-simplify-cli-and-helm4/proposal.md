# Simplify CLI, Package Layout, and Migrate to Helm v4

## Why

### Initial Requirements and Drivers
- The current implementation concentrates OCI chart resolution, manifest parsing, CUE mapping, Helm rendering, and structural comparison inside one `internal/convert` package with global mutable test hooks, hand-rolled CLI flag handling, manual recursive map/slice diffing, and duplicate Go/CUE input validation.
- `go.mod` currently lists both `helm.sh/helm/v3` and an unused `helm.sh/helm/v4` dependency, while production code still imports Helm v3.
- Strict differentiation between nonzero exit codes (`1` vs `2`) forces extra CLI pre-validation logic without practical benefit to callers.

### Current Solution
`cmd/helmorph/main.go` builds two `flag.FlagSet` parsers manually and pre-validates `--chart-source` to return exit code `2` on usage errors and `1` on runtime errors. `internal/convert` contains `chart.go`, `manifest.go`, `mapping.go`, `render.go`, and `verify.go`, using Helm v3, a custom `firstDifference` tree walker, manual temporary-file cache publishing, and global hook variables for testing.

### Business Problems
- Unnecessary boilerplate (~260-295 lines across CLI, diffing, cache publishing, and duplicated validation) makes the codebase harder to maintain before adding new resource mappings and optimizers.
- Global mutable test hooks prevent parallel unit tests and tightly couple tests to `internal/convert` internals.
- Maintaining Helm v3 alongside an unused Helm v4 dependency increases module weight and delays adoption of Helm v4 SDK packages.

## What Changes

### Goals
- Reduce production code volume by replacing custom CLI, diffing, and atomic cache boilerplate with focused libraries (`github.com/alecthomas/kong`, `github.com/google/go-cmp/cmp`, `github.com/google/renameio/v2`) while keeping `cuelang.org/go` for Deployment-to-values mapping.
- Reorganize `internal/` into cohesive packages (`internal/ocichart`, `internal/helmorph`, `internal/version`) with an explicit `Loader` struct instead of global test hooks and with `context.Context` propagation.
- Migrate all Helm chart loading, schema validation, rendering, and OCI registry interactions from `helm.sh/helm/v3` to `helm.sh/helm/v4` and prune `helm.sh/helm/v3` via `go mod tidy`.
- Relax CLI error exit codes across specifications so `0` indicates success and any nonzero exit code indicates failure.

### Scope
- **BREAKING**: Relax exit-code requirements in `native-deployment-conversion`, `deployment-values-verification`, and `oci-chart-resolution` from exact codes (`1`, `2`) to any nonzero exit code on failure.
- **BREAKING**: Adopt GNU-style `--flag` syntax via `kong` (`--release-name`, `--chart-source`, `--values`, `--reference`), dropping undocumented single-dash long flags (`-release-name`, etc.) and changing usage/flag error text and `--help` output stream (`stdout`).
- Restructure packages into `cmd/helmorph`, `internal/ocichart`, `internal/helmorph`, and `internal/version`.
- Replace Helm v3 imports with Helm v4 (`pkg/chart/v2`, `pkg/chart/common`, `pkg/chart/common/util`, `pkg/engine`, `pkg/registry`).
- Eliminate double chart verification/unpacking on cache hits, eliminate the extra `map -> YAML -> map` round-trip in conversion, precompile the embedded CUE rule once, and remove duplicate Go/CUE validation.

### Non-Goals
- Removing CUE or adding support for new Kubernetes resource kinds, `extraDeploy`, base values, or multiple chart versions.
- Splitting `internal/helmorph` into separate mapping/rendering/verification packages in this change.
- Updating `docs/` (documentation sync happens on archive per repository rules, or can be reviewed separately).

## Capabilities

### New Capabilities
None.

### Modified Capabilities
- `native-deployment-conversion`: Relax nonzero exit code requirement for CLI/conversion failures from exact code `2` to any nonzero exit code.
- `deployment-values-verification`: Relax nonzero exit code requirement for argument, schema, and comparison failures from exact codes `1`/`2` to any nonzero exit code.
- `oci-chart-resolution`: Relax nonzero exit code requirement for source, fetch, integrity, and cache failures from exact codes `1`/`2` to any nonzero exit code.

## Impact

### Systems and Components
- `cmd/helmorph/main.go` and `cmd/helmorph/main_test.go`
- `internal/ocichart/` (extracted from `internal/convert/chart.go`)
- `internal/helmorph/` (replacing `internal/convert/{manifest,mapping,render,verify}.go` and retaining `rules/deployment.cue`)
- `internal/version/version.go` (unchanged; retained for CI publishing)

### Data and Integrations
- `go.mod` / `go.sum`: remove `helm.sh/helm/v3`; use `helm.sh/helm/v4` (`v4.3.2`); add `github.com/alecthomas/kong`, `github.com/google/go-cmp`, and `github.com/google/renameio/v2`.
- Persistent chart cache directory (`os.UserCacheDir()/helmorph/charts/`) and pinned `nxs-universal-chart:3.2.5` checksum remain unchanged.
