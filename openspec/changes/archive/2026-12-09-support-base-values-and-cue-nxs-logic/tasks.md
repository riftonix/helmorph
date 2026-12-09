# Tasks

## 1. Vertical Slice: Layered Values Merge and `helmorph verify --base-values`

- [x] 1.1 Create `internal/helmorph/values.go` with `parseValuesYAML` (handling empty/null YAML as `{}` and rejecting non-mapping top-level YAML) and immutable Helm-compatible `mergeValueMaps` (recursive map merge, scalar/slice replacement, preserving explicit `nil` for downstream Helm key deletion). Verify with unit tests in `internal/helmorph/values_test.go` covering multi-layer order precedence, `null` overrides, immutability, and invalid YAML errors.
- [x] 1.2 Introduce `VerifyOptions` (with `BaseValues [][]byte`) in `internal/helmorph/verify.go` and `ConvertOptions` (with `BaseValues [][]byte`) in `internal/helmorph/convert.go`, wiring `VerifyValues` to merge base layers beneath `--values` before `renderAndVerify`. Add repeatable `--base-values` (`StringArrayVar`) to `addChartFlags` in `cmd/helmorph/main.go`, reading base files in flag order for both commands and documenting `--base-values` in `--help`. Verify `helmorph verify` works end-to-end with multiple `--base-values` (including order sensitivity, extra-resource rejection/disablement, and malformed/missing files) via `go test ./internal/helmorph/... ./cmd/helmorph/...`.

## 2. Isolated `internal/mapping` Package (CUE + All NXS Logic)

- [x] 2.1 Create `internal/mapping/rules/` (`context.cue`, `deployment.cue`, `disable.cue`, `package nxs`) covering `#ResourceKey` reverse naming (`releaseName`, `releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`), `deployments.<key>` wrapping, re-enabling a target Deployment disabled in base (`disabled: false`), and disabling extraneous resources across NXS map/string/nullable sections. Create `internal/mapping/mapper.go` embedding `rules/*.cue` via `embed.FS` + `cue/load` overlay and exposing `MapDeployment(input, releaseName, base)` with clear naming-mismatch diagnostics. Verify offline CUE compilation and behavior with unit tests in `internal/mapping/mapper_test.go` (no Helm dependency).

## 3. Switch `convert` to `internal/mapping`, Add Pruning, and Update Baseline Fixtures

- [x] 3.1 Add transactional `pruneOverlay` in `internal/helmorph/values.go` (removing fields satisfied by `mergedBase` or returning `{}` when base already reproduces the target, accepting removals only after render + strict `Verify`). Verify with unit tests in `internal/helmorph/values_test.go`.
- [x] 3.2 Update `internal/helmorph/convert.go` to merge `BaseValues`, call `mapping.MapDeployment`, run `pruneOverlay` when base values are provided, and verify `mergeValueMaps(mergedBase, overlay)`. Remove `internal/helmorph/mapping.go` and `internal/helmorph/rules/` so `internal/helmorph` has zero CUE imports and no hardcoded NXS keys. Update `testdata/baseline-deployment.yaml` (`metadata.name: prototype-web`), `testdata/baseline-values.yaml` (remove `releasePrefix: "-"`), `testdata/README.md`, and tests in `internal/helmorph/` and `cmd/helmorph/main_test.go` (covering multi-file `--base-values`, reversed order, pruning, extraneous-resource disablement, and naming mismatch errors). Verify `go test ./...` passes.

## 4. End-to-End Integration Check

- [x] 4.1 Run `go test ./...` and `go vet ./...`, confirm `internal/helmorph` has no `cuelang.org/go` imports, and verify end-to-end `helmorph convert` output piped into `helmorph verify` with multiple `--base-values` files exits with code `0`.

## Workflow follow-up

- Archive the change with `openspec archive` after implementation and review are complete, and sync repository `docs/` if applicable.
