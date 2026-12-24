# Native Lift Pass

## Why

After `adopt-base-pass`, `Convert` runs `BuildExtraDeployBaseline` and `AdoptBasePass` only when `--base-values` is supplied, then falls back to an ad-hoc top-down mapping and fallback loop (`runMappingLoop`, `recordMismatchedFallbacks`, `isolateRenderFailures`) inside `internal/helmorph/convert.go`. Moving native resource lifting into `optimizer.NativeLiftPass` unifies `Convert` onto a single linear pipeline (`BuildExtraDeployBaseline → AdoptBasePass → NativeLiftPass → PrunePass`) for all inputs, keeps `Convert` minimal, and establishes the exact pass boundary needed for Stage 5 (diff-driven base reconciliation) and future representation passes.

## What Changes
### Scope

- Extend `internal/optimizer` `State` with `Fallbacks` (structured fallback diagnostics for resources remaining in `extraDeploy`) and `Context` with `VerifyReport` (`func(map[string]any) (*manifest.VerifyReport, error)`).
- Implement `optimizer.NativeLiftPass` in `internal/optimizer/lift.go` with Helm/CUE-agnostic callbacks (`LiftOps`) handling:
  - instant no-op when `state.ExtraDeploy` is already empty (all targets adopted from base);
  - optimistic batch lifting of remaining `extraDeploy` targets while preserving `AdoptedKeys` / `AdoptedSubchartKeys` / `AdoptedTopSections`;
  - selector `nameOverride` retry on the first failed attempt;
  - render-error isolation and mismatch-driven demotion (including unexpected-resource owner attribution) keeping incompatible resources in `extraDeploy` with exact reasons;
  - strict-mode rejection when any non-adopted resource cannot be lifted natively;
  - defensive full-set retry when partial adoption conflicts with global naming settings for remaining resources.
- Refactor `internal/helmorph/convert.go` so `Convert` always starts from `BuildExtraDeployBaseline` and runs `optimizer.Run` over `[AdoptBasePass, NativeLiftPass, PrunePass]`, removing `runMappingLoop`, `recordMismatchedFallbacks`, and `isolateRenderFailures` from `internal/helmorph`.
- Preserve identical observable overlays, `--strict` errors, diagnostics, and render performance.

### Non-Goals

- Remove `probeBaseAdditive` or workload additive subtraction (Stage 5).
- Add volume/mount map representation selection or StatefulSet governing-Service suppression (separate follow-up passes).

## Capabilities
### New Capabilities

None.

### Modified Capabilities

None.

## Impact
### Systems and Components

`internal/optimizer` owns the complete multi-pass optimization pipeline (`AdoptBasePass`, `NativeLiftPass`, `PrunePass`); `internal/helmorph/convert.go` becomes a thin orchestrator wiring chart loading, baseline construction, optimizer callbacks, final verification, and diagnostics.
