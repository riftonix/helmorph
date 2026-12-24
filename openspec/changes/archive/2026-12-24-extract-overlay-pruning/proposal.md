# Extract Overlay Pruning

## Why

Overlay pruning is implemented alongside YAML parsing and user-layer merging. Moving it into `internal/optimizer` behind a minimal verified-pass pipeline establishes the package boundary and pass contract needed for subsequent incremental refactoring toward bottom-up optimization (starting from an `extraDeploy` baseline and applying base-adoption, native-lifting, representation, and pruning passes).

## What Changes
### Scope

- Introduce `internal/optimizer` with a minimal pass interface (`Pass`), conversion state (`State`), render/verify operations (`Context`), and sequential runner (`Run`).
- Move existing verified-overlay pruning into `internal/optimizer` as `PrunePass` and wire `Convert` to invoke it through the pipeline.
- Add `mapping.BuildExtraDeployBaseline` to construct a guaranteed-valid `extraDeploy` baseline overlay (all target resources placed in `extraDeploy`, all non-null base resources disabled via `#DisableBase` without synthetic probes) and verify its `render(base + baseline) == targets` invariant in tests, including `PrunePass` cleanup of inactive base `extraDeploy` nulls.
- Keep current `Convert` output, diagnostics, error behavior, and verification semantics unchanged.

### Non-Goals

- Switch `Convert` to start from the `extraDeploy` baseline yet, or add `AdoptBasePass`, `NativeLiftPass`, or representation-selection passes (those belong to follow-up stages).
- Remove `probeBase` or change existing `base-values` probing and fallback behavior yet.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

None.

## Impact
### Systems and Components

`internal/optimizer` owns the pass pipeline and pruning; `internal/mapping` provides `BuildExtraDeployBaseline`; `internal/helmorph` owns the render context and current conversion flow.
