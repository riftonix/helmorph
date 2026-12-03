# Fetch and Cache the Helmorph Chart from OCI

## Why

Both Helmorph commands require callers to prepare and pass a local NXS chart archive. Tests that need the archive can skip rendering when it is missing, so a clean checkout can pass tests without exercising the chart.

## What Changes

### Scope

- **BREAKING**: Remove `--chart` from `convert` and `verify`, including support for local archive arguments.
- Use one pinned `nxs-universal-chart` release for both commands. Allow an optional `--chart-source` OCI mirror, with or without the explicit supported version tag.
- Fetch the chart automatically on first use and reuse the verified local archive offline. Run chart-dependent tests through ordinary `go test ./...` without preparing a fixture archive.

### Non-Goals

- Registry credentials, arbitrary chart versions, and alternate chart families.
- Embedding the archive, fetching it at build time, or requiring an external Helm executable.

## Capabilities

### New Capabilities

- `oci-chart-resolution`: Resolve the supported chart from anonymous OCI sources and cache the verified archive for offline rendering.

### Modified Capabilities

- `native-deployment-conversion`: Convert without a local chart argument and use the shared OCI chart resolution behavior.
- `deployment-values-verification`: Verify without a local chart argument and use the same chart resolution behavior as conversion.

## Impact

- Existing CLI invocations must drop `--chart`. Users of the default registry need no replacement flag.
- A first render with an empty cache requires registry access and a writable cache. Once populated, the cache supports offline rendering and tests.
- The baseline Deployment must be checked against the new chart release because verification compares chart-generated metadata.
