# Preserve StatefulSet Governing Services

## Why

Converting a StatefulSet without its governing Service can fail: the chart tries to synthesize the Service, which either adds an unexpected object or fails when the workload has no container ports. A reference to an external Service can also prevent native mapping when its name lacks the release prefix.

## What Changes

### Goals

- Preserve `spec.serviceName` and the input Service set when converting StatefulSets, including portless workloads and Services managed outside the input set.
- Try an unprefixed naming context when necessary and verify it against the full input before accepting it.

### Scope

Implement after `upgrade-nxs-chart-3-2-6`. The change covers `convert` in both normal and strict modes, including layered base values and synthetic StatefulSet probes.

### Non-Goals

Change the rendering of values supplied to `verify`.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Keep StatefulSets native when their governing Service is absent or represented separately.

## Impact

### Users and Business Processes

Users can convert a StatefulSet without including or creating an externally managed Service. An accepted naming retry can change keys in the generated overlay while preserving rendered names and selectors.

### Systems and Components

The change affects native mapping, naming retries, base probing, and failure isolation.
