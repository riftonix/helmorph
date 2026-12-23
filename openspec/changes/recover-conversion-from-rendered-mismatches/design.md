# Recover Conversion from Rendered Mismatches Design

## Context
### Existing Technical Constraints

The verifier reports one field difference per mismatched resource. A decoded render can contain additional differences in its workload lists. A render or decode error provides no list evidence.

## Component Changes
### Scoped correction

After a decoded mismatch with base values, compare normalized volumes and each main and init container's `env`, `envFrom` and mounts for the affected native workloads. Match workload identity and container group and name. Treat an omitted target list as empty. Detect excess occurrences even when the corresponding entry is absent from the overlay.

`internal/basevalues` proposes one correction on a copy. Remove redundant local entries only when full entries, order and multiplicity identify them. For unwanted inherited maps, reuse existing scoped overrides for unambiguous keys, inspecting the affected base and overlay paths on demand. Keep intentional repetitions and skip ambiguous keys or inherited list entries that cannot be suppressed locally. Gather compatible edits before attempting one full render per distinct original candidate; do not recursively correct the resulting candidate.

### Fallback selection

`internal/helmorph` keeps the original candidate, report and base values available. Commit a correction only on full equality. If it leaves mismatches, discard the overlay and consider its decoded report only after native alternatives have been exhausted. Use the residual report to choose fallback owners only when each remaining mismatch can be attributed to a native resource independently of the corrected workloads, and the correction introduces no unrelated mismatch. Use clean isolation when ownership is ambiguous or the correction fails to render or decode. Rebuild from original targets, recompute inheritance, and verify the entire set before emitting values or fallback diagnostics. Use the strict error path with empty stdout when the full set cannot verify.

## Decisions
### Decision: Reuse the real render as evidence

This correction does not reconstruct a failed probe or change shared sources. An attributable residual report guides fallback without reusing partially corrected values. The accepted result still comes from full-set verification.
