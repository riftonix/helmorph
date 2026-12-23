# Recover Conversion from Rendered Mismatches

## Why

A synthetic workload probe can miss inherited entries that appear in a real render. The resulting mismatch can send a reproducible workload to fallback, including when another workload has a separate unsupported field.

## What Changes
### Scope

- Use a decoded candidate render to propose a scoped correction for excess entries. Keep recoverable workloads native when a rebuilt overlay verifies with fallback only for the remaining failures.
- Reuse the outputs of [Reconcile Shared Environment](../reconcile-shared-environment/proposal.md), [Prefer Native Volume and Mount Maps](../prefer-native-volume-maps/proposal.md), and [Reconcile Inherited Volume and Mount Lists](../reconcile-inherited-volume-lists/proposal.md).

### Non-Goals

- Add another probe retry, edit shared sources as part of the correction, or accept a partially verified overlay.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Recover reproducible workloads using evidence from the real render.

## Impact
### Systems and Components

Base-values correction and conversion retry and fallback decisions change.
