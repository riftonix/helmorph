# Migrate CLI from Kong to Cobra Design

## Glossary and References

### References
- [Native Deployment Conversion Specification](../../specs/native-deployment-conversion/spec.md)
- [Deployment Values Verification Specification](../../specs/deployment-values-verification/spec.md)
- [OCI Chart Resolution Specification](../../specs/oci-chart-resolution/spec.md)
- `cmd/helmorph/main.go`, `cmd/helmorph/main_test.go`, `internal/ocichart/loader.go`

## Context

### Problem Context
See `proposal.md` for motivation and scope.

### Existing Technical Constraints
- `cmd/helmorph/main.go` currently exposes `run(ctx context.Context, args []string, stdout, stderr io.Writer) int` so unit tests in `cmd/helmorph/main_test.go` exercise the full CLI in-process with `t.Parallel()`.
- `ocichart.Source` lives in `internal/ocichart/loader.go` and implements `UnmarshalText([]byte) error` (which rejects empty strings and parses OCI references via `ParseSource`) and `String() string` (returning the default OCI reference for a zero value).
- `go.mod` uses Go `1.26.0` and already contains `github.com/spf13/cobra` and `github.com/spf13/pflag` in `go.sum` via transitive test graphs; `github.com/alecthomas/kong` is only imported by `cmd/helmorph/main.go`.
- Existing specs require:
  - `--help` on `stdout` with exit code `0`.
  - Nonzero exit code, diagnostics on `stderr`, and empty `stdout` on any argument, chart-resolution, input, rendering, or verification error.
  - Rejection of removed flags (`--namespace`, `--chart`), invalid or empty `--chart-source` before chart retrieval, missing required flags, and unexpected positional arguments on `verify`.

## Goals / Non-Goals

### Goals
- Build the root, `convert`, and `verify` commands using `github.com/spf13/cobra` with explicit `SetOut(stdout)`, `SetErr(stderr)`, `SetArgs(args)`, and `ExecuteContext(ctx)`.
- Eliminate the `exitSentinel` panic/recover workaround and `runEnv` wrapper from `cmd/helmorph/main.go`.
- Keep `internal/ocichart` free of CLI framework dependencies by adapting `ocichart.Source` to `pflag.Value` inside `cmd/helmorph/main.go`.
- Keep command usage and error output clean and deterministic (`SilenceUsage: true`, `SilenceErrors: true`, default completion command disabled).

### Non-Goals
- Adding subcommands (such as `completion` or `version`) or new flags.
- Changing `internal/ocichart` or `internal/helmorph` public APIs or behavior.
- Preserving exact Kong-formatted error strings where specs only require reporting the offending flag, missing argument, or error diagnostic on `stderr`.

## Component Changes

### `cmd/helmorph/main.go`
- Replace `cliOptions`, `convertCmd`, `verifyCmd`, `runEnv`, `exitSentinel`, and `kong.New` with Cobra command constructors:
  - `newRootCmd(loader *ocichart.Loader) *cobra.Command`: sets `Use: "helmorph"`, `Short` description, `SilenceUsage: true`, `SilenceErrors: true`, and `CompletionOptions.DisableDefaultCmd = true`, and registers `newConvertCmd(loader)` and `newVerifyCmd(loader)`.
  - `chartSourceValue`: a small `pflag.Value` adapter wrapping `*ocichart.Source` whose `Set(raw string) error` delegates to `UnmarshalText([]byte(raw))`, `String() string` returns the source string when set (or empty string when unset so help output stays clean), and `Type() string` returns `"SOURCE"`.
  - `addChartFlags(cmd *cobra.Command, opts *chartFlags)`: registers `--chart-source` (via `cmd.Flags().Var(...)`) and `--release-name` (`MarkFlagRequired("release-name")`) directly on each subcommand.
  - `newConvertCmd(loader *ocichart.Loader) *cobra.Command`: `Use: "convert [flags] <manifest.yaml>"`, `Args: cobra.ExactArgs(1)`, reads `args[0]`, calls `helmorph.Convert(cmd.Context(), loader, opts.chartSource, manifest, opts.releaseName)`, and writes YAML to `cmd.OutOrStdout()`.
  - `newVerifyCmd(loader *ocichart.Loader) *cobra.Command`: `Use: "verify"`, `Args: cobra.NoArgs`, registers required `--values` and `--reference` flags, reads both files, and calls `helmorph.VerifyValues(cmd.Context(), loader, opts.chartSource, values, reference, opts.releaseName)`.
- Update `run(ctx, args, stdout, stderr) int` to construct the root command with `ocichart.DefaultLoader()`, configure `SetOut(stdout)`, `SetErr(stderr)`, `SetArgs(args)`, and call `cmd.ExecuteContext(ctx)`. On any returned error, print `fmt.Fprintf(stderr, "helmorph: %v\n", err)` and return `1`; otherwise return `0`.

### `cmd/helmorph/main_test.go`
- Keep all behavioral tests intact and update Kong-specific string checks to match Cobra/pflag wording:
  - `TestCommandsRejectRemovedFlags`: check `unknown flag: ` + flag (pflag includes a colon).
  - `TestVerifyArguments`: check missing required flag diagnostics against the flag name (`strings.TrimPrefix(name, "--")`, since Cobra formats `required flag(s) "release-name" not set`) and keep positional-argument rejection checks verifying nonzero exit, empty `stdout`, and a diagnostic on `stderr` (with `cobra.NoArgs`, Cobra reports either `unknown command "extra.yaml"` or `accepts 0 arg(s)`).

### `go.mod` and `go.sum`
- Add `github.com/spf13/cobra` as a direct dependency and run `go mod tidy` to prune `github.com/alecthomas/kong`.

## Interfaces

### Command-Line Interface
- `helmorph convert [--chart-source SOURCE] --release-name NAME <manifest.yaml>`
- `helmorph verify [--chart-source SOURCE] --release-name NAME --values VALUES --reference REFERENCE`
- `--help` writes help text to `stdout` and exits `0`.
- Parse errors, missing required flags, unknown flags, unexpected positional arguments, and execution errors print a single prefixed diagnostic to `stderr`, keep `stdout` empty, and exit `1`.

## Error Handling

### Error Categories
- Flag/argument validation errors from `cobra`/`pflag` (unknown flags, missing required flags, invalid `--chart-source` returned by `chartSourceValue.Set`, wrong positional argument count).
- Runtime errors from file I/O, `ocichart.Loader`, or `helmorph.Convert`/`VerifyValues`.

### Error Propagation and Mapping
- With `SilenceUsage: true` and `SilenceErrors: true`, Cobra prints nothing itself on failure and returns the error from `ExecuteContext`. `run` writes `helmorph: <err>\n` to `stderr` and returns `1`, preserving the invariant that `stdout` stays empty on every error.

## Decisions

### Decision: Adapt `ocichart.Source` to `pflag.Value` inside `cmd/helmorph`
- **Rationale**: Wrapping `*ocichart.Source` with a ~10-line `chartSourceValue` type in `cmd/helmorph/main.go` reuses `ocichart.Source.UnmarshalText` directly, keeps `internal/ocichart` completely untouched and independent of `pflag`, and avoids leaking the default OCI URL into pflag's automatic `(default "...")` suffix when `--chart-source` is unset.
- **Alternatives considered**: Adding `Set(string) error` and `Type() string` methods directly to `*ocichart.Source` in `internal/ocichart/loader.go`. Rejected because `Type() string` is a `pflag`-specific convention that belongs in the CLI layer, and `Source.String()` already returns the resolved default URL for zero values, which would cause `pflag` to duplicate the default description in help text.

### Decision: Register shared chart flags per subcommand via a helper instead of `PersistentFlags` on root
- **Rationale**: Calling `addChartFlags` on `convert` and `verify` keeps `--chart-source` and `--release-name` in each subcommand's `Flags:` section, allows `MarkFlagRequired("release-name")` without affecting `help` or root invocations, and avoids package-level mutable state so parallel tests remain isolated.
- **Alternatives considered**: Using `root.PersistentFlags()` with `MarkPersistentFlagRequired`. Rejected because required persistent flags complicate root/help handling and separate subcommand flags into `Global Flags:`.

### Decision: Disable Cobra's default `completion` subcommand
- **Rationale**: Shell completion is outside scope and keeping `CompletionOptions.DisableDefaultCmd = true` preserves the focused two-command CLI surface (`convert`, `verify`).
- **Alternatives considered**: Leaving the default `completion` command enabled. Rejected because it introduces an unrequested subcommand into root help output.

## Risks / Trade-offs

- **Root command invocation without subcommand**: In Kong, running `helmorph` with no arguments returned a parse error; in Cobra, a root command without `RunE` prints help to `stdout` and exits `0`. **Mitigation**: Existing specs and tests only specify `convert`, `verify`, and `--help`, so Cobra's standard root help behavior is acceptable; if nonzero exit on bare `helmorph` is ever required, it can be added explicitly via `RunE`.
- **Error message phrasing shift**: Cobra/pflag formats unknown flags (`unknown flag: --chart`) and missing required flags (`required flag(s) "values" not set`) differently from Kong. **Mitigation**: Update the two phrasing-sensitive assertions in `cmd/helmorph/main_test.go` while keeping behavioral assertions (nonzero exit, empty `stdout`, offending flag or argument named on `stderr`) strict.
- **Help text formatting**: `TestConvertHelp` checks for `--chart-source`, `--release-name`, `manifest.yaml`, `stdout`, and `cached` in `stdout`. **Mitigation**: Include `<manifest.yaml>` in `convert`'s `Use` line and retain the existing `Short`/`Long` help wording mentioning `stdout` and `cached`.

## Migration Plan

### Rollback
- Changes are confined to `cmd/helmorph/main.go`, `cmd/helmorph/main_test.go`, `go.mod`, and `go.sum`; a standard `git revert` restores Kong with no impact on cached OCI charts or internal packages.
