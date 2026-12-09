# Support Base Values and Migrate NXS Logic to CUE

## Why

### Initial Requirements and Drivers
- Users maintain shared Helm values files (for example, common settings across services or per-environment layers) and want `helmorph convert` to emit only the overlay values needed on top of those shared files, while `helmorph verify` checks that the merged base values and overlay reproduce the reference manifest.
- `helmorph` should keep all NXS-specific mapping and naming logic inside CUE rules targeting the single pinned chart version (`3.2.5`) instead of hardcoding NXS fields such as `releasePrefix: "-"` or the `deployments.<name>` wrapper in Go.

### Current Solution
- `helmorph convert` accepts only a single Deployment manifest, wraps the CUE output in Go with a hardcoded `"releasePrefix": "-"` and `deployments.<name>`, and renders only that generated map.
- `helmorph verify` accepts one `--values` file and compares the full rendered output against `--reference`.
- Neither command supports layered base values, pruning values already satisfied by base files, or disabling extraneous resources defined in base files.

### Business Problems
- Teams cannot generate minimal environment or service overlays on top of shared `nxs-universal-chart` values; converted output duplicates base settings or conflicts with base naming rules.
- Hardcoding `releasePrefix: "-"` in Go breaks compatibility with standard NXS naming conventions (where resource names inherit the release prefix unless overridden in base values) and splits NXS contract knowledge between Go code and `.cue` files.

## What Changes

### Goals
- Add repeatable `--base-values <file>` support to both `helmorph convert` and `helmorph verify`, merged left-to-right using Helm's values merging semantics before applying the overlay.
- **BREAKING:** Stop hardcoding `releasePrefix: "-"` in generated values; require the input Deployment name to match the effective NXS naming prefix derived from `--release-name` and `--base-values` (users who want unprefixed names supply `releasePrefix: "-"` in `--base-values`).
- Migrate all NXS-specific logic (top-level `deployments` wrapping, reverse resource-key resolution from `releaseName` and `base`, and disabling extraneous resources present in `--base-values`) into embedded CUE rules for the pinned NXS chart version.
- Guarantee strict full-render equivalence (`render(base + values) == reference`) in both `convert` and `verify` without introducing an `--exact` flag.
- Prune generated overlay fields that are already satisfied by `--base-values` when render verification confirms equivalence.

### Scope
- Add repeatable `--base-values` flag to `helmorph convert` and `helmorph verify` in `cmd/helmorph/main.go`.
- Implement layered YAML parsing, Helm-compatible layer merging (preserving explicit `null` overrides across user layers), and render-verified pruning of redundant overlay fields against `--base-values` in `internal/helmorph`.
- Extract all CUE execution and NXS-specific mapping logic into a dedicated `internal/mapping` package with embedded CUE files under `internal/mapping/rules/` (supporting only the pinned `nxs-universal-chart` version `3.2.5`, with no multi-version rule catalog), leaving `internal/helmorph` free of CUE and NXS chart knowledge:
  - Resolve the NXS resource key from `input.metadata.name`, `releaseName`, and base naming settings (`releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`).
  - Wrap the mapped Deployment under `deployments.<key>`.
  - Emit disablement entries (`disabled: true` for standard NXS resource maps, `null` for non-`disabled` resource sections such as `extraDeploy`, `imagePullSecrets`, `envs`, `envsString`, `secretEnvs`, `secretEnvsString`) for extraneous resources present in `--base-values` so the combined render strictly matches the target Deployment.
- Update `testdata/` fixtures and tests for the new default naming behavior without hardcoded `releasePrefix: "-"`, plus tests covering multi-file `--base-values`, ordering precedence, pruning, and extraneous-resource disablement.

### Non-Goals
- Multi-resource input manifests or Kinds other than `apps/v1 Deployment`.
- Multi-version NXS rule catalogs or automatic discovery (`discover`).
- Adding an `--exact` flag or a base-only preservation mode (strict equivalence is the only mode).
- Optimizing standalone values without `--base-values` (such as extracting `defaultImage` or `deploymentsGeneral` automatically) or `extraDeploy` fallback.

## Capabilities

### New Capabilities
None.

### Modified Capabilities
- `native-deployment-conversion`: Add repeatable `--base-values` support with left-to-right Helm merge precedence, overlay pruning against base values, CUE-driven disablement of extraneous base resources to maintain strict equivalence, and **BREAKING** removal of automatic `releasePrefix: "-"` injection.
- `deployment-values-verification`: Add repeatable `--base-values` support to `helmorph verify`, merging base layers left-to-right beneath `--values` before schema validation, rendering, and strict full-resource-set comparison against `--reference`.

## Impact

### Users and Business Processes
- **BREAKING:** Running `helmorph convert --release-name prototype deployment.yaml` without `--base-values` now expects NXS's default prefixed naming (`prototype-<key>`). Manifests with unprefixed names (such as `web`) must supply a `--base-values` file containing `releasePrefix: "-"`.
- Users can compose one or more shared base values files in both `convert` and `verify`:
  ```sh
  helmorph convert \
    --release-name <name> \
    --base-values <base1.yaml> \
    --base-values <base2.yaml> \
    <manifest.yaml> > <values.yaml>
  ```
  ```sh
  helmorph verify \
    --release-name <name> \
    --base-values <base1.yaml> \
    --base-values <base2.yaml> \
    --values <values.yaml> \
    --reference <manifest.yaml>
  ```

### Systems and Components
- `cmd/helmorph/main.go`, `cmd/helmorph/main_test.go`
- `internal/helmorph/convert.go`, `internal/helmorph/verify.go`, `internal/helmorph/render.go`, new `internal/helmorph/values.go` (remove `internal/helmorph/mapping.go` and `internal/helmorph/rules/`)
- New `internal/mapping/` package (`mapper.go`, `mapper_test.go`, and `rules/` CUE package for the single pinned NXS version)
- `testdata/baseline-deployment.yaml`, `testdata/baseline-values.yaml`, `testdata/README.md`, and unit/CLI tests

### Data and Integrations
- No new external dependencies; continues using `cuelang.org/go` and `helm.sh/helm/v4` with the pinned `nxs-universal-chart` `3.2.5` OCI archive.
