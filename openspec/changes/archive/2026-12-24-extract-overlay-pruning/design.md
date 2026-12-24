# Extract Overlay Pruning Design

## Context
### Existing Technical Constraints

`pruneOverlay` in `internal/helmorph/values.go` starts from a verified overlay. It checks the base alone, walks overlay keys in sorted order, and tests each tentative removal against the full resource set and the base-coverage check. `Convert` verifies the pruned result before publishing diagnostics or serializing it.

## Component Changes
### `internal/optimizer`

Create `internal/optimizer` without dependencies on `internal/mapping`, CUE, or the Helm SDK:

- Define a minimal `State` struct holding the current verified `Overlay map[string]any` (extensible in later stages with resource decisions and remaining `extraDeploy` entries).
- Define `Context` supplying the read-only merged `Base` map and callbacks for copying/merging value maps, rendering candidate values, and checking full-set normalized match against target manifests.
- Define `Pass` (`Name() string` and `Apply(ctx Context, state State) (State, error)`) and `Run(ctx Context, initial State, passes ...Pass) (State, error)` to execute passes sequentially.
- Move `pruneOverlay`, `pruneNode`, and their pruning-only helpers into `internal/optimizer` as `PrunePass`. Preserve exact base-coverage checks, sorted traversal order, explicit nulls, subtree-first rollback, and behavior on render errors.

### `internal/mapping`

Add `BuildExtraDeployBaseline(resources []*unstructured.Unstructured, opts BaselineOptions) (*MapResult, error)` reusing `prepareExtraDeploy`, `extraDeployKey`, and `#DisableBase`:

- Place every non-nil input resource into `overlay.extraDeploy` (cleaning runtime fields, normalizing release-scoped namespaces, escaping Helm template delimiters, and avoiding key collisions with `base.extraDeploy`), recording per-resource `ResourceDecision` entries.
- Compute base disablements via `#DisableBase` with `filterExtraDeploy: false` (blanket nullification of non-null `base.extraDeploy` entries and disablement of all base resource sections and enabled subcharts without running synthetic probes).
- Merge disablements into `overlay` so `mergeValueMaps(base, overlay)` renders the exact target resource set.

### `internal/helmorph`

Keep `mergeValueMaps` shared by `convert` and `verify`. Construct `optimizer.Context` in `Convert`, capturing the release context and existing namespace fallback for base-coverage probes at the call site. Invoke `optimizer.Run` with `PrunePass` at the existing point only when base values are supplied. Keep final `renderAndVerifySet` verification and diagnostic publication in `Convert`. Add integration tests verifying `BuildExtraDeployBaseline` against the pinned NXS chart (with and without layered base values, CRDs, template delimiters, active/inactive base `extraDeploy`, and subcharts) and confirming `PrunePass` removes unnecessary nulls for inactive conditional `base.extraDeploy` entries while preserving full-set verification.

## Decisions
### Decision: Introduce the minimal pass contract and baseline builder now

Establish the `State` / `Context` / `Pass` / `Run` seam and `BuildExtraDeployBaseline` as Stage 1 of the incremental bottom-up refactoring so upcoming stages (removing `probeActiveBaseExtraDeploy`, switching `Convert` to start from baseline + `AdoptBasePass` + `NativeLiftPass`, and replacing `probeBaseAdditive` with diff-driven reconciliation) plug directly into `internal/optimizer` without reshaping package boundaries again. Keep `Convert` behavior identical in this change while proving the baseline + pruning invariant directly against the pinned chart.
