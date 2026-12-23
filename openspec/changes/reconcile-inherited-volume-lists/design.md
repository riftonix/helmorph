# Reconcile Inherited Volume and Mount Lists Design

## Context
### Existing Technical Constraints

NXS renders lists from local, family and generic scopes additively. Null map entries can suppress inherited map entries but cannot remove a list item. An explicit `[]` replaces a list only at the same values path.

## Component Changes
### Shared list candidates

Use `internal/basevalues` to track the contributing scope, field, complete entry and position for `volumes`, `extraVolumes`, `volumeMounts` and `extraVolumeMounts`. Subtract only confirmed occurrences compatible with target order and multiplicity. Try same-path local changes and existing local candidates first. If a broader list prevents a match, retain the compatible subsequence in the contributing family list, preserving order. Try `[]` if nothing can stay or the subsequence does not verify. Apply the same choices at `generic` scope only after narrower candidates fail.

For each shared change, refresh affected evidence and rebuild the required local entries from original targets for all recipient workloads and container groups. Use the existing local map/list selection, including typed volume and checksum effects. Recompute from clean inputs when the native workload set changes. Preserve the current family-list clearing behavior for cases already handled.

## Decisions
### Decision: Verify shared edits together with restored entries

Submit a shared edit and all dependent local entries as one candidate to `internal/helmorph`. Accept it only if the full normalized set matches. Discard those edits together on rejection. A family's `[]` does not cancel a generic list.
