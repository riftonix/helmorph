# Reconcile Inherited Volume and Mount Lists

## Why

An unwanted entry in a family or `generic` volume or mount list can block native conversion. Local map overrides can suppress inherited map entries, but the chart still renders entries from broader lists.

## What Changes
### Scope

- Reconcile shared lists and restore needed entries across all affected workloads and both container groups.
- Build on [Extract Base Values Logic](../extract-basevalues/proposal.md) and reuse [Prefer Native Volume and Mount Maps](../prefer-native-volume-maps/proposal.md) for local choices.

### Non-Goals

- Change shared environment rules or introduce a second pass for local map selection.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Reconcile conflicting inherited volume and mount lists when local choices are insufficient.

## Impact
### Users and Business Processes

Generated overlays can narrow family or `generic` lists. Verification covers the workloads supplied to conversion.
