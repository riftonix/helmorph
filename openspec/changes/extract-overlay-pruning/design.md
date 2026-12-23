# Extract Overlay Pruning Design

## Context
### Existing Technical Constraints

`pruneOverlay` in `internal/helmorph/values.go` starts from a verified overlay. It checks the base alone, walks overlay keys in sorted order, and tests each tentative removal against the full resource set and the base-coverage check. `Convert` verifies the pruned result before publishing diagnostics or serializing it.

## Component Changes
### `internal/optimizer`

Move `pruneOverlay`, `pruneNode`, and their pruning-only helpers to `internal/optimizer`. Retain a single pruning entry point. Pass the existing operations for copying and merging values, rendering candidate values, and checking the normalized match from `internal/helmorph`. Capture release context at the call site, including the existing namespace handling for base-coverage probes. Keep required nulls, the order and conditions of checks, and the behavior on render errors unchanged.

### `internal/helmorph`

Keep `mergeValueMaps` shared by `convert` and `verify`. Invoke pruning at the existing point only when base values are supplied. Keep final verification and diagnostic publication in `Convert`.

## Decisions
### Decision: Extract one operation

Use one function for the current pruning pass. A generic pipeline would introduce an extension point with no second caller or pass. Volume and mount representation selection belongs to conversion candidate verification.
