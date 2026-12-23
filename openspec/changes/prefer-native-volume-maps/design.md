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

Reuse the CUE-generated raw lists and the original workload targets to build copy-on-write candidates in `internal/mapping`. For maps, use `name` for `extraVolumes` and `mountPath` for `volumeMounts`, omitting that identity field from the entry value. Build separate choices for workload volumes and for each main or init container's mounts. Check the effective merged layers: a local list can replace a base map at the same path, but does not erase maps at broader scopes.

Keep scoped override rules in `internal/mapping/rules/volumes.cue`, following the `#DisableBase` pattern. Generate `null` at the original field for same-path removals, or at the local workload or container scope for broader maps. For replacement at the same values path, account for stale nested fields left by recursive merge. Prefer whole-entry replacement across scopes when it applies; accept a same-path override only if the merged render matches. Do not use `null` to remove a list item or assume a volume deletion removes mounts.

The `volumes` and `extraVolumes` maps share keys within a scope, including null entries. Retained map entries cannot collide with rendered list entries. If a workload typed volume `cache` must be replaced by a raw one, keep `volumes.cache: null` and use a raw `extraVolumes` list for `cache`.

For mounts, treat the `volumeMounts` map and the `extraVolumeMounts` list as a single choice. Local list entries render before inherited lists, and retained map entries render after them. When the target order requires local entries on both sides of an inherited list, put the leading local entries in `extraVolumeMounts` and the trailing entries in `volumeMounts`. Add nulls only for inherited map keys that must be removed or moved into a list.

When moving an inherited map entry into a list, suppress its map key and restore the full item from the target manifest at the required list position. A map key is literal, but the chart evaluates list entries through `tpl`. Escape template delimiters in a literal `mountPath` when writing it into the list, using the existing Helm template escaping in `internal/mapping`. Keep the map key, including the suppression key, literal.

### Candidate Selection and Verification

In `internal/helmorph/convert.go`, try map candidates first when eligible. Keep the original list form and the mixed alternatives. A map can be necessary for the first successful render, for example when a local list would precede an inherited entry or evaluate a literal mount path. A native candidate does not need a prior successful list render.

Use a deterministic queue keyed by workload, container group, container and field. Compare the rendered lists directly to prioritize choices on a mismatch. On a render error without field information, isolate the failing resource before retrying its eligible choices. Reconsider related choices together when they depend on the same overrides.

A matching list can still affect another field through a template that reads values. On a mismatch outside the lists, try restoring the original representation for one changed field at a time, keeping the other choices in place. Include the original list and any supported mixed alternatives before giving up on an implicated field. If individual retries do not resolve the mismatch, try untested combinations of related choices. When the mismatch cannot be attributed to a particular choice, include the changed fields even if their lists match. Verify the complete resource set on each attempt before accepting a candidate or deciding on fallback.

For a fixed naming context, native resource set and inheritance plan, skip equivalent merged candidates. The sum of remaining alternatives bounds retries only for independent choices; related choices can require combinations of the supported representations. Use the same selection for strict conversion, naming retries and failure isolation. Leave original manifests available for verification and `extraDeploy`.

After the full set verifies, run existing `pruneOverlay` when base values are supplied, then verify again. Pruning must retain required map entries, companion lists and null overrides. Make all representation choices before pruning.

## Decisions
### Decision: Select maps before accepting the overlay

Trying maps during convergence covers cases where only a map renders correctly. A second pass over the verified overlay would repeat candidate selection and add renders.

## Risks / Trade-offs

Unique keys do not guarantee that map order matches the input. Keep the list candidate and verify the complete render, including checksums from retained typed volume references.
