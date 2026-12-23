# Upgrade to NXS Universal Chart 3.2.6

## Why

Helmorph pins NXS Universal Chart `3.2.5`. Version `3.2.6` can reproduce additional workload fields natively and corrects the rendering of replicas, Ingress, tolerations, and batch Pod restart policies.

## What Changes

### Goals

- **BREAKING:** Pin `convert` and `verify` to `3.2.6`, show the supported version in `--chart-source` help, and reject explicit `:3.2.5` sources before retrieval.
- Convert the newly supported workload and container fields natively and verify the render against the pinned chart.

### Non-Goals

- Support more than one chart version in the same Helmorph release.
- Change StatefulSet governing Service handling, prefer volume maps, or reconcile inherited collections as part of the upgrade. Those changes follow separately.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `oci-chart-resolution`: Select, display, and validate the new pinned chart.
- `native-deployment-conversion`: Map the newly supported fields and retain per-resource fallback when inherited scalars cannot be unset.
- `deployment-values-verification`: Verify values using the corrected chart rendering behavior.

## Impact

### Users and Business Processes

Users of OCI mirrors need a byte-identical `3.2.6` archive. Previously ignored base values can change the render. In particular, family `replicas` and inherited `enableServiceLinks` can cause a workload that omits those fields to use `extraDeploy` or fail in strict mode; restoring native conversion in this case requires editing the base values.

### Systems and Components

The upgrade affects the OCI loader, CLI help, shared CUE workload rules, and chart-dependent fixtures. The bundled subcharts are unchanged.
