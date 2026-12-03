# Tasks

## 1. Dependencies and OCI Chart Loader (`internal/ocichart`)

- [x] 1.1 Add `github.com/alecthomas/kong`, `github.com/google/go-cmp`, and `github.com/google/renameio/v2` to `go.mod`, and verify `go list -m` resolves all three modules cleanly.
- [x] 1.2 Create `internal/ocichart` with `Source` parsing (including `TextUnmarshaler` / `kong.MapperValue` and `oras-go/v2/registry.ParseReference`), an explicit `Loader` struct without global mutable hook variables, `context.Context` propagation, Helm v4 `pkg/registry` + `pkg/chart/v2/loader` integration, single-pass cache verification, and `renameio/v2` atomic cache writes. Verify `go test ./internal/ocichart/...` passes all source-parsing, anonymous-pull, cache-hit, cache-isolation, and corrupt-cache recovery tests with `t.Parallel()`.

## 2. Core Pipeline and Helm v4 Migration (`internal/helmorph`)

- [x] 2.1 Migrate `internal/convert` (`manifest.go`, `mapping.go`, `render.go`, `verify.go`, `rules/deployment.cue`) into `internal/helmorph` using Helm v4 (`pkg/chart/common`, `pkg/chart/common/util`, `pkg/chart/v2`, `pkg/engine`), eliminating the `map -> YAML -> map` round-trip in `Convert`, precompiling the embedded CUE rule safely without shadowing `context`, removing duplicate Go/CUE structural checks, and simplifying `resourceIdentity` and map-key sorting with `cmp.Or` and `slices.Sorted(maps.Keys(...))`. Verify `go test ./internal/helmorph/...` renders `testdata/baseline-values.yaml` to match `testdata/baseline-deployment.yaml` and passes conversion and schema-validation tests.
- [x] 2.2 Replace the recursive `firstDifference` walker and `DeepCopy()` in `internal/helmorph` verification with `maps.Clone` and `github.com/google/go-cmp/cmp` using a path-tracking `cmp.Reporter`. Verify `go test ./internal/helmorph/...` reports exact dotted/indexed field paths (`spec.replicas`, `spec.selector.matchLabels.app.kubernetes.io/name`, `spec.template.spec.containers[0].args[0]`, `spec.progressDeadlineSeconds`) and resource mismatches.
- [x] 2.3 Remove `internal/convert` and run `go mod tidy` so `helm.sh/helm/v3` is pruned from `go.mod` and `go.sum`. Verify `go mod why -m helm.sh/helm/v3` reports that the main module does not need `helm.sh/helm/v3`.

## 3. Declarative CLI with `kong` (`cmd/helmorph`)

- [x] 3.1 Rewrite `cmd/helmorph/main.go` using `github.com/alecthomas/kong`, `signal.NotifyContext`, and `ocichart.Loader`, wiring `convert` and `verify` subcommands so success and `--help` exit `0` and any invalid argument, runtime, or verification failure exits nonzero with diagnostics on `stderr` and empty `stdout`. Update `cmd/helmorph/main_test.go` for `kong` help/error output and nonzero exit-code assertions, and verify `go test ./cmd/helmorph/...` passes including `TestConvertCommandEndToEnd`.

## 4. End-to-End Verification

- [x] 4.1 Run `go vet ./...`, `go test ./...`, and `go build ./cmd/helmorph` from a clean build to verify zero vet warnings, passing unit and end-to-end tests, and clean compilation under Helm v4.

## Workflow follow-up

- Archive the change with `openspec archive` once review and implementation checks pass, and sync `docs/` (`docs/reference/README.md` exit codes and CLI flags) as part of the archive pass.
