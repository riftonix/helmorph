# Add a Helmorph Verify Command

## Why

`helmorph convert` verifies the values it generates. Users who edit those values afterward need a way to check that the edited file still reproduces the reference Deployment.

## What Changes

### Scope

- Add `helmorph verify` for one Helm values file, one reference Deployment, and a local NXS chart archive.
- Derive the rendering namespace from the reference Deployment, defaulting to `default`, without a namespace flag.
- Return the outcome through the exit code and report any mismatch on `stderr`.

### Non-Goals

- Support for multiple input resources, layered values, or additional chart versions.
- Changes to the `helmorph convert` interface or native mapping behavior. The separate `add-native-deployment-prototype` change owns the `convert` namespace contract.

## Capabilities

### New Capabilities

- `deployment-values-verification`: Verify that supplied Helm values reproduce a reference Kubernetes Deployment.

### Modified Capabilities

None.

## Impact

- Adds a CLI subcommand for users who edit or check Helm values.
- Affects the CLI and the existing chart rendering and comparison code. Verification uses local files and does not require access to Kubernetes.
