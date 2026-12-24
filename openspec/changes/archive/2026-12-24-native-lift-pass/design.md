# Native Lift Pass Design

## Context
### Existing Technical Constraints

`internal/optimizer` must remain free of Helm SDK, CUE, and `internal/mapping` imports. `Convert` must preserve exact fallback diagnostics (`helmorph: fallback to extraDeploy.<key> for <identity>: <reason>`), strict-mode errors (naming prefix errors, field diff paths, render errors), `nameOverride` inference, and render count (1 Helm render on the happy path without `--base-values`).

## Component Changes
### `internal/optimizer`

Extend `State` and `Context` in `internal/optimizer/pipeline.go`:
- Add `Fallback` struct (`Key manifest.ResourceKey`, `Identity`, `Section`, `EntryKey`, `Reason string`) and `Fallbacks []Fallback` on `State`.
- Add `VerifyReport func(map[string]any) (*manifest.VerifyReport, error)` on `Context` (keeping `Verify` as a boolean convenience wrapper or backed by `VerifyReport`).

Add `NativeLiftPass` in `internal/optimizer/lift.go` (and rename `adopt_base.go`/`adopt_base_test.go` to `adopt.go`/`adopt_test.go` for idiomatic Go filenames):
- Define callback-based `LiftRequest`, `LiftDecision`, `LiftResult`, and `LiftOps` (`Lift`, `TryNameOverride`, `IsolateRenderFailure`, `OwningKeys`) so `internal/optimizer` drives the lifting loop without importing `internal/mapping` or Helm.
- `NativeLiftPass.Apply(ctx, state)`:
  1. If `len(state.ExtraDeploy) == 0`, return `state, nil` (all targets already adopted from base).
  2. Run the batch lift loop over the targets still in `state.ExtraDeploy`, passing `state.AdoptedKeys`, `state.AdoptedSubchartKeys`, `state.AdoptedTopSections`, and current `forcedExtraDeploy` reasons.
  3. Verify each candidate with `ctx.VerifyReport(ctx.Merge(ctx.Base, res.Overlay))`. On `report.OK()`, update `state.Overlay`, `state.ExtraDeploy` (only remaining fallback keys), and `state.Fallbacks`, and return.
  4. On initial failure (`iter == 0`), invoke `Ops.TryNameOverride` once over the full target set; if it verifies, commit its overlay, clear adopted tracking (since all targets were mapped natively), and return.
  5. On mapping error, return it immediately (preserving `convert: ...` wrapping).
  6. On render error, return immediately if `Strict`; otherwise invoke `Ops.IsolateRenderFailure` to demote failing native resources back to `forcedExtraDeploy` and continue.
  7. On `VerifyReport` mismatches, return `report.Err()` if `Strict`; otherwise record mismatched native keys and `Ops.OwningKeys` for unexpected resources in `forcedExtraDeploy` and continue.
  8. If partial adoption was active and the loop fails, retry once over the full target set (clearing `Adopted*` tracking); accept the retry only on success, otherwise return the original error.

### `internal/helmorph`

Simplify `Convert` in `internal/helmorph/convert.go`:
- Always build `initialState` from `mapping.BuildExtraDeployBaseline(parsed.Resources, ...)` (zero Helm renders when `base` is empty).
- Build `optCtx` with `VerifyReport` and `Verify`.
- Assemble passes: `AdoptBasePass{}`, `newNativeLiftPass(...)`, and (when `len(opts.BaseValues) > 0`) `PrunePass{}`.
- Execute `optimizer.Run(optCtx, initialState, passes...)`, perform final `renderAndVerifySet`, emit diagnostics from `finalState.Fallbacks`, and marshal `finalState.Overlay`.
- Delete `runMappingLoop`, `recordMismatchedFallbacks`, and `isolateRenderFailures` from `internal/helmorph/convert.go` (moving single-resource render isolation into the `IsolateRenderFailure` callback adapter).

## Decisions
### Decision: Keep `internal/optimizer` decoupled via `LiftOps` callbacks

Injecting CUE mapping and single-resource probe rendering through `LiftOps` keeps `internal/optimizer` strictly Helm/CUE-free while letting `NativeLiftPass` own the entire lift-verify-demote state machine and unit-test every failure/demotion/strict/partial-adoption path without Helm renders.
