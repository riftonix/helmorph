# Migrate CLI from Kong to Cobra

## Why

### Initial Requirements and Drivers
- The user wants to migrate `cmd/helmorph` from `github.com/alecthomas/kong` to `github.com/spf13/cobra`.
- `github.com/spf13/cobra` and `github.com/spf13/pflag` are standard in the Go and Kubernetes/Helm CLI ecosystem and do not require panic/recover exit hooks for in-process CLI testing.

### Current Solution
`cmd/helmorph/main.go` defines the `convert` and `verify` subcommands using `github.com/alecthomas/kong`, binding `ocichart.Source` via `UnmarshalText`, overriding `kong.Exit` with a panic sentinel and `recover()` so `run(...)` remains testable in-process, and formatting CLI parse/runtime errors to `stderr`.

### Business Problems
- `cmd/helmorph` relies on a separate CLI library (`github.com/alecthomas/kong`) that requires custom exit-panic recovery in `run(...)` and differs from the Cobra/pflag conventions common across Kubernetes and Helm tooling.

## What Changes

### Goals
- Replace `github.com/alecthomas/kong` with `github.com/spf13/cobra` in `cmd/helmorph`.
- Preserve all observable CLI behavior defined in existing specifications: `convert` and `verify` subcommands, `--chart-source`, `--release-name`, `--values`, `--reference`, positional `manifest.yaml` argument on `convert`, rejection of positional arguments on `verify`, rejection of removed flags (`--namespace`, `--chart`), `--help` on `stdout` with exit code `0`, and nonzero exit codes with diagnostics on `stderr` and empty `stdout` on errors.
- Remove `github.com/alecthomas/kong` from `go.mod` and `go.sum`.

### Scope
- Rewrite `cmd/helmorph/main.go` to construct the root, `convert`, and `verify` commands using `github.com/spf13/cobra`.
- Adapt `--chart-source` flag parsing to `pflag.Value` so invalid or explicitly empty `--chart-source` values fail during CLI parsing without chart retrieval.
- Update `cmd/helmorph/main_test.go` assertions that depend on Kong-specific error phrasing (such as `"unknown flag "` vs pflag's `"unknown flag: "` and missing required flag wording).
- Update `go.mod` and `go.sum` via `go mod tidy` to add `github.com/spf13/cobra` and drop `github.com/alecthomas/kong`.

### Non-Goals
- Changing command names, flag names, positional argument rules, exit code contracts, or chart resolution/conversion/verification behavior.
- Adding shell completion subcommands or new CLI flags.
- Refactoring `internal/helmorph` or modifying `internal/ocichart` loading/caching logic.

## Capabilities

### New Capabilities
None.

### Modified Capabilities
None. Observable CLI behavior stays within the existing specifications (`native-deployment-conversion`, `deployment-values-verification`, and `oci-chart-resolution`); this change is a CLI framework migration (`skip_specs: true`).

## Impact

### Systems and Components
- `cmd/helmorph/main.go`
- `cmd/helmorph/main_test.go`

### Data and Integrations
- `go.mod` and `go.sum`: add direct dependency on `github.com/spf13/cobra` (and `github.com/spf13/pflag`), remove `github.com/alecthomas/kong`.
- No changes to the OCI chart cache layout, Helm rendering, CUE mapping, or `internal/version/version.go`.
