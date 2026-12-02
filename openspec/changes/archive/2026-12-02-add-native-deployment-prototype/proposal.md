# Native Deployment Conversion Prototype

## Why

Helmorph describes how to convert Kubernetes manifests into verified Helm values, but the repository does not yet have an implementation that demonstrates this approach with a real chart. One end-to-end scenario will show whether a native mapping can reproduce a `Deployment` and whether the converter rejects mismatches.

## What Changes

### Scope

- Add `helmorph convert` for a single `apps/v1 Deployment` manifest with one container and one pinned version of `nxs-universal-chart`.
- Remove `--namespace` from `helmorph convert` and use the namespace declared in the input Deployment, defaulting to `default`.
- Emit native values only after a successful render and comparison of the full resource set against the input.

### Non-Goals

- Other resource kinds and Deployment variants beyond the verified scenario, `extraDeploy`, base values, and support for multiple chart versions.
- Values optimization and minimization, mapping discovery, CUE AST analysis, schema import into CUE, and general handling of Kubernetes defaults.

## Capabilities

### New Capabilities

- `native-deployment-conversion`: verified conversion of a Deployment into native values for the target chart.

### Modified Capabilities

None

## Impact

- Adds the `helmorph` Go binary, Helm SDK and CUE dependencies, and local test fixtures for end-to-end verification.
- Running the command requires an input YAML file and a local archive of the supported chart version. Kubernetes access is not required.
