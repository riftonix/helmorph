# Extract Base Values Logic Design

## Context
### Existing Technical Constraints

`internal/mapping/probe.go` builds probe overlays using workload metadata and CUE `#DisableBase`. `internal/helmorph/convert.go` renders them. `MapResources` subtracts confirmed base contributions from a normalized copy before invoking CUE and applies existing family-list clears after mapping. Fallback uses the original resource.

## Architecture and Component Boundaries
### Component Responsibilities

- `internal/basevalues` owns current probe construction and interpretation, additive subtraction, and the family-list clear calculation. Give it workload section and kind descriptors and a callback for base disablements. It has no dependency on `internal/mapping` or the Helm SDK.
- `internal/mapping` supplies workload classification and CUE disablements and consumes the additive evidence. Keep the subtraction call before CUE, the existing eligibility checks and aggregation of matches, and `extraDeploy` construction from the original resource.
- `internal/helmorph` connects the packages and supplies rendering for the current release and namespace. Preserve the existing triggers and call sequence on the ordinary attempt, naming retry and failure isolation.

## Decisions
### Decision: Keep the current probe and subtraction behavior

Retain synthetic identity and first-by-kind selection, the existing extraction of environment and mounts, probe error handling, the conditional `extraDeploy` fast path and conservative classification on probe errors, and the current family-list clear rules. Changes to probe identity selection, group coverage, checksum settings or recovery belong to feature changes. Keep CUE evaluation and synchronization inside `mapping` when invoking the disablement callback.

## Risks / Trade-offs

Moving subtraction to a later stage would change what CUE validates and what fallback preserves. Reuse the existing tests and compare observable overlay, diagnostics and error outcomes for native and fallback conversion.
