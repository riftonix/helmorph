# Extract Base Values Logic

## Why

Base-values probing and additive subtraction are spread across the conversion flow and CUE mapping. Separating the existing logic makes later inheritance changes reviewable on their own.

## What Changes
### Scope

- Move existing workload and conditional `extraDeploy` probing, additive subtraction, and family-list clearing into `internal/basevalues`.
- Preserve the overlay, diagnostics, and verified or failed outcome for the same inputs.

### Non-Goals

- Change probe coverage, inheritance rules, candidate selection, or fallback behavior.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

None.

## Impact
### Systems and Components

`internal/basevalues` owns these operations. `internal/helmorph` supplies render context and drives conversion. `internal/mapping` continues to execute CUE rules and build fallback entries.
