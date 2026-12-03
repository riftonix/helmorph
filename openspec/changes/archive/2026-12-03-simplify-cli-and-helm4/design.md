# Simplify CLI, Package Layout, and Migrate to Helm v4 Design

## Glossary and References

### Glossary
- **Chart source**: An `oci://` repository reference with an optional `:3.2.5` tag, defaulting to `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5`.
- **Native values**: Chart values generated under `deployments.<name>` without `extraDeploy`.

### References
- [Native Deployment Conversion Specification](specs/native-deployment-conversion/spec.md)
- [Deployment Values Verification Specification](specs/deployment-values-verification/spec.md)
- [OCI Chart Resolution Specification](specs/oci-chart-resolution/spec.md)
- Helm v4 packages (`helm.sh/helm/v4 v4.3.2`): `pkg/chart/v2`, `pkg/chart/v2/loader`, `pkg/chart/common`, `pkg/chart/common/util`, `pkg/engine`, `pkg/registry`.

## Context

### Problem Context
See `proposal.md` for motivation and scope.

### Existing Technical Constraints
- `go.mod` already pins `helm.sh/helm/v4 v4.3.2` alongside `helm.sh/helm/v3 v3.22.1`, while production code still imports Helm v3.
- `.github/workflows/publish.yaml` passes `--version-file=internal/version/version.go` to the release action, so `internal/version/version.go` must remain in place.
- `cuelang.org/go` must remain the mapping engine for Kubernetes manifests to native values.
- Cache layout (`os.UserCacheDir()/helmorph/charts/<sha256>.tgz`) and pinned chart verification (`nxs-universal-chart`, `3.2.5`, SHA-256 `c0ea105705902ee1e059cbc0dcb6144096928bf436412d401b8c23a883f8e3d5`) are preserved.

## Goals / Non-Goals

### Goals
- Split the monolithic `internal/convert` package into `internal/ocichart` and `internal/helmorph`, keeping `cmd/helmorph` and `internal/version`.
- Replace global mutable test hooks with an explicit `ocichart.Loader` struct and propagate `context.Context` from `signal.NotifyContext` through chart resolution and OCI pulls.
- Replace manual CLI flag parsing, recursive diffing, and temp-file cache publishing with `github.com/alecthomas/kong`, `github.com/google/go-cmp/cmp`, and `github.com/google/renameio/v2`.
- Migrate all Helm SDK usage from `helm.sh/helm/v3` to `helm.sh/helm/v4` and remove `helm.sh/helm/v3` from `go.mod`.
- Eliminate redundant work: double SHA-256/archive unpacking on cache hits, `map -> YAML -> map` serialization round-trips in `Convert`, repeated CUE rule compilation per call, and duplicated Go/CUE structural checks.

### Non-Goals
- Further splitting `internal/helmorph` into separate mapping, rendering, and verification packages.
- Adding new resource kinds, optimizers, or multi-version chart rules.
- Supporting single-dash long flags (`-release-name`, `-values`, `-reference`, `-chart-source`).

## Architecture and Component Boundaries

### Architecture Overview
```text
cmd/helmorph (main.go)
  ├── internal/ocichart  (Source parsing, anonymous OCI pull, SHA-256 + metadata validation, renameio cache)
  ├── internal/helmorph  (Deployment read, CUE mapping, Helm v4 render, go-cmp verification)
  └── internal/version   (Current version string for CI release publishing)
```

### Component Responsibilities
- **`cmd/helmorph`**: Declares `convert` and `verify` subcommands via `kong`, binds `signal.NotifyContext`, wires `ocichart.Loader` and `helmorph`, and returns `0` on success or `--help` and a nonzero exit code on any error while keeping `stdout` empty on failure.
- **`internal/ocichart`**: Owns `Source` parsing/normalization (reusing `oras.land/oras-go/v2/registry.ParseReference` after scheme/syntax checks), `Loader` configuration (`CacheDir`, `HTTPClient`, `DigestCheck`, `Timeout`), anonymous OCI chart pull via Helm v4 `pkg/registry`, single-pass SHA-256 + `loader.LoadArchive` + metadata validation, and atomic cache writes via `renameio/v2`.
- **`internal/helmorph`**: Owns single-Deployment decoding (`ReadSingleDeployment`), precompiled CUE evaluation (`rules/deployment.cue`), Helm v4 rendering (`pkg/chart/common/util.ToRenderValues` + `pkg/engine.Render`), and structural comparison (`go-cmp` with a minimal path-tracking `cmp.Reporter`).
- **`internal/version`**: Kept unchanged for CI publishing.

### Dependencies and Data Flows
1. `cmd/helmorph` parses CLI flags with `kong`, including decoding `--chart-source` into `ocichart.Source` (only invoked when the flag is supplied; zero value selects the default source).
2. `helmorph.Convert(ctx, loader, source, manifest, releaseName)` or `helmorph.VerifyValues(ctx, loader, source, valuesYAML, referenceYAML, releaseName)` resolves `*chart.Chart` once via `loader.Load(ctx, source)`.
3. On a cache hit, `ocichart.Loader` reads the `.tgz` once, verifies SHA-256, and loads `*chart.Chart` once without re-hashing or unpacking twice. On a cache miss or integrity failure, it pulls anonymously over HTTPS (bounded by `ctx` and client timeout), validates checksum and chart metadata, and atomically writes the cache file with `renameio.WriteFile`.
4. `Convert` evaluates the precompiled CUE program to produce `map[string]any`, passes that map directly to the internal Helm v4 renderer (avoiding `map -> YAML -> map`), decodes rendered manifests, verifies equality via `go-cmp`, and marshals the `values` map to YAML only after verification succeeds.

## Component Changes

### `cmd/helmorph`
- Replace two `flag.NewFlagSet` builders, `printRootUsage`, `run`, and `validateChartSourceFlag` with a declarative `kong` CLI struct (`Convert` and `Verify` subcommands sharing `--chart-source` and `--release-name`).
- Configure `kong.New` with explicit `stdout`/`stderr` writers and a non-exiting `kong.Exit` handler so `run(args, stdout, stderr) int` remains testable in-process.
- Map any `*kong.ParseError` (other than help) or runtime error to a nonzero exit code with diagnostics on `stderr`.

### `internal/ocichart`
- Move `chart.go` out of `internal/convert` into `internal/ocichart` with an exported `Loader` struct and `DefaultLoader()` constructor instead of package-level mutable variables (`chartCacheDir`, `pullChart`, `verifyChartChecksum`).
- Replace `os.IsNotExist` with `errors.Is(err, fs.ErrNotExist)`.
- Replace manual temp-file create/write/close/rename/cleanup with `renameio.WriteFile` (`github.com/google/renameio/v2`).
- Use `helm.sh/helm/v4/pkg/registry`, `helm.sh/helm/v4/pkg/chart/v2`, and `helm.sh/helm/v4/pkg/chart/v2/loader`.
- Bound HTTP transport and `registry.Client` calls with the caller's `context.Context` (using an `http.RoundTripper` or request context wrapper if `registry.Client.Pull` does not accept `ctx` directly).

### `internal/helmorph`
- Consolidate `manifest.go`, `mapping.go`, `render.go`, `verify.go`, and `rules/deployment.cue` from `internal/convert` into `internal/helmorph` (removing `internal/convert`).
- Precompile the embedded CUE rule once at package initialization (`cuecontext.New().CompileString(deploymentRule)`) instead of compiling on every `Convert` call; rename local `context` variable to `cueCtx` to avoid shadowing stdlib `context`.
- Remove Go checks in `manifest.go` that duplicate CUE schema constraints (`spec.replicas` presence, single-container structure, container `name` and `image`), keeping `ReadSingleDeployment` focused on single-document `apps/v1 Deployment` identity and keeping explicit image-tag validation cleanly in one place (`splitImageTag` or CUE constraint).
- Migrate rendering to Helm v4: `helm.sh/helm/v4/pkg/chart/common` (`ReleaseOptions`, `Capabilities`, `KubeVersion`, `DefaultCapabilities`), `helm.sh/helm/v4/pkg/chart/common/util` (`ToRenderValues`), and `helm.sh/helm/v4/pkg/engine` (`Render`). Use `slices.Sorted(maps.Keys(rendered))` for deterministic manifest assembly and `errors.Is(err, io.EOF)` in `DecodeResources`.
- Simplify `resourceIdentity` using `cmp.Or`.
- Replace `firstDifference` with a small `cmp.Reporter` passed to `cmp.Equal(expectedObject, actualObject, cmp.Reporter(&diffReporter))` to extract the first dotted/indexed path (`spec.selector.matchLabels.app.kubernetes.io/name`, `spec.template.spec.containers[0].args[0]`, `spec.replicas`) and shallow-clone top-level maps with `maps.Clone` instead of `DeepCopy()`.

### `internal/version`
- Keep `internal/version/version.go` untouched.

## Interfaces

### Command-Line Interface
- Commands and flags remain `helmorph convert [--chart-source SOURCE] --release-name NAME MANIFEST` and `helmorph verify [--chart-source SOURCE] --release-name NAME --values VALUES --reference REFERENCE`.
- `--help` is printed to `stdout` by `kong` (exit `0`).
- Invalid flags, missing required flags, unexpected positional arguments, and runtime/verification errors exit with a nonzero code, write diagnostics to `stderr`, and keep `stdout` empty.

### Internal Interfaces
- `ocichart.Source`: custom value type implementing `TextUnmarshaler` / `kong.MapperValue` so `kong` parses and rejects invalid `--chart-source` values during CLI parsing.
- `ocichart.Loader`: `Load(ctx context.Context, src Source) (*chart.Chart, error)` with configurable `CacheDir`, `HTTPClient`, and `VerifyChecksum` fields for isolated testing.
- `helmorph.Convert(ctx context.Context, loader *ocichart.Loader, src ocichart.Source, manifest []byte, releaseName string) ([]byte, error)`
- `helmorph.VerifyValues(ctx context.Context, loader *ocichart.Loader, src ocichart.Source, valuesYAML, referenceYAML []byte, releaseName string) error`

## Error Handling

### Error Categories
- CLI/argument parse errors (`*kong.ParseError`): printed to `stderr`, nonzero exit.
- Chart resolution/integrity errors (`ocichart.ErrChartIntegrity`, `ocichart.ErrInvalidSource`): wrapped with operation and source context, nonzero exit.
- Input validation, CUE evaluation, Helm rendering, and structural verification errors: wrapped with field path or resource identity, nonzero exit.

### Error Propagation and Mapping
- Define sentinel errors (`ErrInvalidSource`, `ErrChartIntegrity`, etc.) where callers or tests inspect failure categories via `errors.Is` instead of fragile substring assertions.

### Retry and Recovery
- Corrupt or truncated cache entries are treated as cache misses; `ocichart.Loader` re-fetches from the selected OCI source and only publishes the replacement after SHA-256 and `loader.LoadArchive` succeed.

## Decisions

### Decision: Use `github.com/alecthomas/kong` for CLI parsing
- **Rationale**: Eliminates ~65-80 lines of manual `FlagSet` wiring, usage formatting, and `flags.Visit` empty-flag detection; handles `--chart-source ""` naturally through custom type decoding; has zero third-party runtime dependencies.
- **Alternatives considered**: Keeping stdlib `flag` with a shared helper (~45-50 lines saved, preserves exact `flag` error text, but requires `flags.Visit` workarounds and manual positional arg checks). `cobra` was rejected as heavier and more verbose for two subcommands.

### Decision: Migrate directly from `helm.sh/helm/v3` to `helm.sh/helm/v4`
- **Rationale**: `helm.sh/helm/v4 v4.3.2` is already in `go.mod`. All needed primitives (`pkg/chart/v2`, `pkg/chart/v2/loader`, `pkg/chart/common`, `pkg/chart/common/util.ToRenderValues`, `pkg/engine.Render`, `pkg/registry.NewClient`) exist in v4 with clean equivalents, allowing `helm.sh/helm/v3` to be removed completely.
- **Alternatives considered**: Deleting `helm.sh/helm/v4` and staying on v3; rejected per user preference to move forward on Helm v4.

### Decision: Keep `cuelang.org/go` and avoid premature sub-packaging inside `internal/helmorph`
- **Rationale**: CUE is required for upcoming manifest-to-values mapping rules. Keeping `internal/ocichart` separate from `internal/helmorph` yields clean boundaries without adding 50-80 lines of boilerplate across 6 tiny packages.

### Decision: Use `github.com/google/go-cmp/cmp` and `github.com/google/renameio/v2`
- **Rationale**: Replaces ~67 lines of manual recursive diffing with a compact `cmp.Reporter` (~15-20 lines) and replaces 28 lines of manual atomic file replacement with a single `renameio.WriteFile` call.

## Risks / Trade-offs

- **Helm v4 rendering parity**: `common.DefaultCapabilities` or Go template behavior in Helm v4 could differ subtly from Helm v3 (for example, `HelmVersion` or default API version sets). **Mitigation**: Verify `testdata/baseline-values.yaml` renders identically to `testdata/baseline-deployment.yaml` and passes `TestRenderBaseline`, `TestConvertBaseline`, and `TestConvertCommandEndToEnd`.
- **`kong` CLI behavior shift**: `--help` moves from `stderr` to `stdout`, error wording changes, and single-dash long flags (`-release-name`) stop working. **Mitigation**: Explicitly documented as breaking in `proposal.md` and `specs/`; update `cmd/helmorph/main_test.go` assertions accordingly.
- **CUE precompilation vs concurrency**: Evaluating a precompiled `cue.Value` concurrently across goroutines can race in `cuelang.org/go` if the shared `*cue.Context` is mutated. **Mitigation**: Compile once only if verified thread-safe for `FillPath` or compile per `Converter` / guard with a `sync.Mutex` (or keep `cuecontext.New()` per call if concurrency is needed in parallel tests).

## Migration Plan

### Backward Compatibility
- Callers must use `--` prefix for long flags (`--release-name`, `--chart-source`, `--values`, `--reference`) and rely on `0` vs nonzero exit codes rather than distinguishing `1` from `2`.
- Existing warm OCI caches remain compatible because the cache directory and SHA-256 key derivation do not change.

### Rollback
- Changes are self-contained in Go packages and `go.mod`; standard `git revert` restores Helm v3 and `flag` behavior without affecting cached chart files.
