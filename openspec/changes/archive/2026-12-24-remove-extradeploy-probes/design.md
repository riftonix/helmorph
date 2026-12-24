# Remove ExtraDeploy Probes Design

## Context
### Existing Technical Constraints

`#DisableBase` accepts `filterExtraDeploy` and `activeExtraDeploy` so `MapResources` can omit `extraDeploy.<key>: null` for conditional entries that `probeActiveBaseExtraDeploy` judged inactive. When `Convert` runs with `--base-values`, `optimizer.PrunePass` already runs after convergence and deletes any `extraDeploy.<key>: null` entry whose removal keeps `render(base + overlay) == targets` (because `baseCoversRemoval` sees the key in `ctx.Base`).

## Component Changes
### `internal/mapping/rules/disable.cue`

Remove `filterExtraDeploy` and `activeExtraDeploy` from `#DisableBase`. Nullify every non-null `base.extraDeploy` entry that is not present in `mappedKeys.extraDeploy`.

### `internal/mapping`

- Delete `ExtraDeployProbeSpec`, `BaseExtraDeployKeys`, and `ExtraDeployProbeSpecs` from `internal/mapping/probe.go`.
- Remove `ActiveBaseExtraDeploy` from `MapOptions` and the `activeExtraDeploy` argument from `evaluateDisableBase`.
- Update `internal/mapping/mapper_test.go` to reflect unconditional `#DisableBase` nullification of non-null `base.extraDeploy` entries at the mapping layer.

### `internal/helmorph`

- Remove `probeActiveBaseExtraDeploy` and its call in `probeBase`.
- Verify via `Convert` tests (including active + inactive conditional `base.extraDeploy` entries in the same base) that `PrunePass` removes unnecessary nulls for inactive entries while keeping required nulls for active entries.

## Decisions
### Decision: Delegate inactive `extraDeploy` cleanup to `PrunePass`

Blanket-nullifying `base.extraDeploy` during mapping guarantees no extraneous base `extraDeploy` manifest can leak during convergence, while `PrunePass` removes any unneeded null using the real render as oracle—removing synthetic isolation probes without changing final overlays.
