# Remove ExtraDeploy Probes

## Why

`Convert` currently runs per-key synthetic isolation renders (`probeActiveBaseExtraDeploy`) before mapping to avoid nullifying inactive conditional `base.extraDeploy` entries. With `internal/optimizer.PrunePass` in place, blanket-nullifying all non-null `base.extraDeploy` entries in `#DisableBase` and letting `PrunePass` drop unnecessary nulls produces the same verified overlay while eliminating a whole class of upfront synthetic probes.

## What Changes
### Scope

- Remove `probeActiveBaseExtraDeploy` from `internal/helmorph` and `ExtraDeployProbeSpec`, `BaseExtraDeployKeys`, and `ExtraDeployProbeSpecs` from `internal/mapping`.
- Simplify `#DisableBase` in `internal/mapping/rules/disable.cue` and `evaluateDisableBase` / `MapOptions` in `internal/mapping/mapper.go` by removing `filterExtraDeploy` and `activeExtraDeploy`.
- Rely on `optimizer.PrunePass` to remove unnecessary `extraDeploy.<key>: null` entries for inactive conditional base templates while preserving required nulls for active ones.
- Keep observable `Convert` output, diagnostics, and verification semantics unchanged.

### Non-Goals

- Remove `probeBaseAdditive` or workload additive subtraction (handled in a later stage).
- Switch `Convert` to start from `BuildExtraDeployBaseline` or add `AdoptBasePass` (handled in the next stage).

## Capabilities
### New Capabilities

None.

### Modified Capabilities

None.

## Impact
### Systems and Components

`internal/helmorph`, `internal/mapping`, and `internal/mapping/rules/disable.cue` are simplified with a net reduction in code and probe logic.
