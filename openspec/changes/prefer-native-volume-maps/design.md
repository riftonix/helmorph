# Prefer Native Volume and Mount Maps Design

## Context
### Existing Technical Constraints

NXS renders retained maps in key order after all lists. For volumes the order of lists is typed first, then raw, each from workload to family to `generic`. For mounts the order is container, family, then `generic`. Map keys are literal. Across scopes a more specific map replaces an entire entry; at the same values path Helm recursively merges maps.

## Goals / Non-Goals
### Goals

Choose the native representation during candidate selection, using the Helm render as the acceptance check for order, inheritance and the rest of the resource set.

### Non-Goals

Add an optimizer pipeline or a second volume and mount map pass after verification.

## Component Changes
### Volume and Mount Candidates

Reuse the CUE-generated raw lists and the original workload targets to build copy-on-write candidates in `internal/mapping`. For maps, use `name` for `extraVolumes` and `mountPath` for `volumeMounts`, omitting that identity field from the entry value. Workload volumes and each main or init container's mounts are independent choices. Check the effective merged layers: a local list can replace a base map at the same path, but does not erase maps at broader scopes.

Keep scoped override rules in `internal/mapping/rules/volumes.cue`, following the `#DisableBase` pattern. Generate `null` at the original field for same-path removals, or at the local workload or container scope for broader maps. For replacement at the same values path, account for stale nested fields left by recursive merge. Prefer whole-entry replacement across scopes when it applies; accept a same-path override only if the merged render matches. Do not use `null` to remove a list item or assume a volume deletion removes mounts.

The `volumes` and `extraVolumes` maps share keys within a scope, including null entries. Maps also cannot collide with rendered lists. If a workload typed volume `cache` must be replaced by a raw one, keep `volumes.cache: null` and use a raw `extraVolumes` list for `cache`. For ordered mounts with deletions, keep `volumeMounts` as a map and use `extraVolumeMounts` for the ordered entries. Treat each pair as one choice. To place an inherited map item inside a list, suppress its map key and restore the full item at the required list position.

### Candidate Selection and Verification

In `internal/helmorph/convert.go`, try map candidates first when eligible. Keep the original list form and the mixed alternatives. A map can be necessary for the first successful render, for example when a local list would precede an inherited entry or evaluate a literal mount path. A native candidate does not need a prior successful list render.

Use a deterministic queue keyed by workload, container group, container and field. On a mismatch, compare affected rendered lists directly; on a render error without field information, isolate the failing resource before retrying its eligible choices. Keep already matching independent fields and reconsider related choices together when they depend on the same overrides. Use the same choices for strict conversion, naming retries and failure isolation. Leave original manifests available for verification and `extraDeploy`.

For a fixed naming context, native resource set and inheritance plan, skip equivalent merged candidates and advance only implicated fields and dependencies to untried choices. Independent choices therefore require no more retries than the sum of their remaining alternatives. Try the list and supported mixed form before fallback when applicable; this is not a search across all chart values.

After the full set verifies, run existing `pruneOverlay` when base values are supplied, then verify again. Pruning must retain required map entries, companion lists and null overrides. Make all representation choices before pruning.

## Decisions
### Decision: Select maps before accepting the overlay

Trying maps during convergence covers cases where only a map renders correctly. A second pass over the verified overlay would repeat candidate selection and add renders.

## Risks / Trade-offs

Unique keys do not guarantee that map order matches the input. Keep the list candidate and verify the complete render, including checksums from retained typed volume references.
