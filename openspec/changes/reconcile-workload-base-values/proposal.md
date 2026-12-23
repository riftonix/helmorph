# Reconcile Workload Base Values

## Why

The current workload probe reads environment settings from one main container, and additive subtraction cannot reconcile defaults needed by only some consumers. With NXS `3.2.6`, opted-in `sharedEnvironment` settings and inherited volume or mount lists can cause otherwise representable workloads to fall back, especially when the isolated probe fails but the real workload renders.

## What Changes

### Goals

- Reconcile inherited environment variables, imports, volume and mount lists across the workloads and container groups that consume them.
- Recover inheritance evidence when a synthetic workload fails because it lacks the real containers' overrides, and try scoped corrections for excess entries in successful renders.
- Preserve scoped `null` overrides in layered values and keep recoverable workloads native when another resource needs fallback.

### Scope

Implement after `upgrade-nxs-chart-3-2-6`, `preserve-statefulset-governing-services`, and `prefer-native-volume-maps`. Reuse the naming retries, probe Service suppression, and volume choices from those changes.

### Non-Goals

- Extract new `sharedEnvironment` settings from manifests or add chart-specific behavior to `basify`.
- Search all chart values for a native result. Use the specified adjustments and the existing fallback when they do not converge.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Reconcile defaults and preserve per-resource fallback across retries.
- `deployment-values-verification`: Preserve layered nulls through Helm coalescing and verify serialized overlays against the supplied base layers.

## Impact

### Users and Business Processes

An overlay can narrow a family or generic list and restore entries for particular consumers. Verification covers the supplied resource set. Users reusing an overlay for additional workloads need to review those shared overrides.

### Systems and Components

The change affects base probing, native candidate reconciliation, and verification of layered values.
