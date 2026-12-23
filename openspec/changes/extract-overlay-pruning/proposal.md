# Extract Overlay Pruning

## Why

Overlay pruning is implemented alongside YAML parsing and user-layer merging. Moving the existing operation into its own package gives it a clear boundary before separate changes extend conversion.

## What Changes
### Scope

- Move existing verified-overlay pruning to `internal/optimizer` and keep its current behavior through `convert`.

### Non-Goals

- Add optimizer passes, a pass framework, or representation selection.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

None.

## Impact
### Systems and Components

`internal/optimizer` owns pruning; `internal/helmorph` owns the render context and the conversion flow.
