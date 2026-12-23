# Prefer Native Volume and Mount Maps

## Why

Helmorph emits lists for workload volumes and container mounts. NXS `3.2.6` also accepts keyed maps, which merge across values files and allow scoped overrides. An ordered list is still needed when map rendering would change the manifest.

## What Changes

### Goals

- Prefer maps for generated volumes and mounts while preserving the exact normalized render, including order and literal keys.
- Use lists or combine scoped map overrides with ordered lists when a map alone is insufficient.

### Scope

Implement after `upgrade-nxs-chart-3-2-6`. Handle local representation choices and scoped map overrides over base values. Verify choices during conversion before deciding on fallback.

### Non-Goals

- Run a separate map optimization after a candidate has verified.
- Add new reconciliation of shared volume or mount lists across consumers. Existing family-list clears remain available; new shared-list adjustments belong to [Reconcile Inherited Volume and Mount Lists](../reconcile-inherited-volume-lists/proposal.md).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Select verified native representations for volumes and mounts.

## Impact

### Users and Business Processes

Generated overlays can contain maps, lists, or both. Existing list-form values remain valid. The merged render still has to match the input set before conversion emits values.

### Systems and Components

The change affects workload candidate preparation, scoped volume and mount overrides, and conversion retries.
