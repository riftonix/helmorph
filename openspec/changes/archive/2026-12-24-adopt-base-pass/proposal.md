# Adopt Base Pass

## Why

When `--base-values` is provided, `Convert` currently probes and maps every input resource through CUE before pruning base-covered fields. Resources already reproduced identically by `--base-values`—including CRDs, `extraDeploy` entries, or workloads with fields outside the CUE rules—still go through CUE mapping and can fail `--strict` or emit unnecessary `extraDeploy` fallbacks. Running a verified `AdoptBasePass` as the first optimizer over `BuildExtraDeployBaseline` lets `Convert` adopt exact base-rendered resources directly before native mapping runs on the remainder.

## What Changes
### Scope

- Extend `internal/optimizer` `State` and `Context` to track remaining `extraDeploy` targets, adopted base resource keys/subcharts/top-sections, and normalized resource rendering.
- Add `optimizer.AdoptBasePass` to:
  - return `{}` immediately when `mergedBase` alone reproduces the full target set;
  - adopt individual targets rendered identically by `mergedBase` (from standard NXS sections, `extraDeploy`, `envs`/`secretEnvs`, `imagePullSecrets`, and `nuc-native-gateway` / `nuc-victoria-metrics` subcharts) by transactionally removing their `extraDeploy` baseline copy and corresponding base disablement.
- Extend `mapping.MapOptions` with preserved base keys/subcharts/top-sections and external workload checksum awareness so `MapResources` maps only non-adopted resources without re-disabling adopted base entries.
- Wire `BuildExtraDeployBaseline` + `AdoptBasePass` into `Convert` when `--base-values` is supplied, returning early through `PrunePass` when all targets are adopted (including in `--strict` mode).
- Remove the obsolete `openspec/changes/extract-basevalues` change directory.

### Non-Goals

- Replace the remaining top-down `MapResources` convergence loop with `NativeLiftPass` (Stage 4).
- Remove `probeBaseAdditive` or workload additive subtraction (Stage 5).

## Capabilities
### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Adopt input resources already reproduced identically by `--base-values` directly from the base layer before native CUE mapping, including in `--strict` mode.

## Impact
### Systems and Components

`internal/optimizer` gains `AdoptBasePass` and target/adoption tracking on `State`; `internal/mapping` preserves adopted base entries in `#DisableBase`; `internal/helmorph` runs `BuildExtraDeployBaseline` → `AdoptBasePass` before mapping remaining resources.
