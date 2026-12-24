# Reconcile Rendered Workloads

## Why

`Convert` still runs upfront synthetic workload probes (`probeBaseAdditive` in `internal/helmorph/convert.go`, `BaseProbeSpecs` / `ExtractWorkloadAdditive` in `internal/mapping/probe.go`) and pre-CUE subtraction (`subtractWorkloadAdditive` / `applyGeneralClearOverrides` in `internal/mapping/additive.go`) to guess additive `generic` and `<section>General` contributions from `--base-values`. Replacing those synthetic probes with diff-driven reconciliation against the real rendered output inside `NativeLiftPass` eliminates synthetic probing completely, uses the real Helm render as the sole oracle, and relies on `PrunePass` for map-merged annotations.

## What Changes
### Scope

- Export a non-mutating `manifest.CanonicalizeValue` in `internal/manifest/normalize.go` for type-consistent comparison between overlay items and normalized Kubernetes manifests.
- Extend `optimizer.Context.VerifyReport` to return the decoded normalized rendered resources alongside `*manifest.VerifyReport` (zero extra renders or decodes) and add an optional `Reconcile` callback to `optimizer.LiftOps`.
- Run `Ops.Reconcile` inside `NativeLiftPass` before `TryNameOverride` and `--strict` failure handling when a lift candidate renders cleanly with mismatches: accept the reconciled overlay immediately if it verifies, or replace the working `VerifyReport` (for both `--strict` diagnostics and fallback attribution) when reconciliation introduces no new mismatched keys outside the original report.
- Replace `internal/mapping/probe.go` and `internal/mapping/additive.go` with CUE-backed `#workloadGeneralSection` and `#workloadAdditiveLists` (in `internal/mapping/rules/context.cue`, declaring field mappings, `initContainers` applicability, NXS `prepend`/`append` concatenation order, `baseLocalFields`, `generalFields`, and `genericFields`) and `mapping.ReconcileRenderedWorkloads` (in `internal/mapping/reconcile.go`), handling:
  - duplicate inherited `volumes` (`extraVolumes` / typed `volumes`), `imagePullSecrets` (`extraImagePullSecrets` / `imagePullSecrets`), main container `env` and `envFrom`, and main/init container `volumeMounts` (`volumeMounts` / `extraVolumeMounts`), supporting both map-form and list-form containers in overlays and removing excess items in the direction matching NXS concatenation order;
  - empty-list (`[]any{}`) overrides vs key deletion when `base` defines a non-empty list at the same workload or map-form container path (`baseLocalFields`, including when the overlay omitted the field and unexplained excess exists);
  - `<section>General` empty-list overrides (`generalFields`: `env`, `envFrom`, `extraVolumes`, `volumes`, `volumeMounts`, `extraVolumeMounts`) when a non-empty base family slice causes unexplained excess across all native workloads in that section without breaking adopted base workloads or conflicting with `generic`-sourced matches.
- Delete `probeBaseAdditive`, `internal/mapping/probe.go`, `internal/mapping/additive.go`, and `MapOptions.BaseAdditive` (moving `OwningResourceKeys` to `internal/mapping/mapper.go`).
- Wire `ReconcileRenderedWorkloads` into `newNativeLiftPass` and `trySelectorNameOverride` in `internal/helmorph/convert.go`.

### Non-Goals

- Narrowing shared family/generic lists to subsequences or rewriting `sharedEnvironment` / `inheritSharedEnvironment` (those remain in dedicated follow-up changes).
- Selecting native map representations for `volumes` and `volumeMounts` (handled by `prefer-native-volume-maps`).
- Reconciling top-level `imagePullSecrets` map entries or non-list base constructs (`envsFromConfigmap`, `envsFromSecret`, `envConfigmaps`, `envSecrets`).

## Capabilities
### New Capabilities

None.

### Modified Capabilities

None.

## Impact
### Systems and Components

- Synthetic base probing is completely removed (`internal/mapping/probe.go`, `internal/mapping/additive.go`, and `probeBaseAdditive` deleted); `internal/mapping/reconcile.go`, `internal/mapping/rules/context.cue`, and `NativeLiftPass` reconcile additive workload lists directly from real rendered output.
- External CLI flags and output `values.yaml` schema do not change.
- Sibling open OpenSpec changes that assume synthetic workload probes (`reconcile-shared-environment`, `recover-conversion-from-rendered-mismatches`, and `preserve-statefulset-governing-services`) are left untouched for now and will be revisited in a separate pass after this change lands.

### Operational Impact

Estimated change volume (excluding `openspec/` planning files and lockfiles):

| Category | Estimated Added / Removed |
| --- | --- |
| Code | ~+435 / -625 |
| Tests | ~+390 / -125 |
| Documentation | ~+0 / -0 |
