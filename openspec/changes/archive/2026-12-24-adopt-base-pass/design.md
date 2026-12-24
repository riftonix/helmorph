# Adopt Base Pass Design

## Context
### Existing Technical Constraints

`mapping.BuildExtraDeployBaseline` constructs a verified overlay placing all targets in `extraDeploy` and disabling all non-null base resources via `#DisableBase` (standard `disabled: true`, `extraDeploy: null`, `imagePullSecrets: null`, top-level `envs`/`secretEnvs`: `null`, and subchart `enabled: false`). `internal/optimizer` must remain free of Helm SDK, CUE, and `internal/mapping` imports.

## Component Changes
### `internal/optimizer`

Extend `State`:
- `Overlay map[string]any`
- `ExtraDeploy map[manifest.ResourceKey]string` — target resources still represented by baseline `extraDeploy` entries (`ResourceKey -> extraDeploy entry key`).
- `AdoptedKeys map[string]map[string]bool` — adopted base keys by section (`deployments`, `services`, `extraDeploy`, `imagePullSecrets`, etc.).
- `AdoptedSubchartKeys map[string]map[string]map[string]bool` — adopted base keys by `subchart -> collection -> entryKey`.
- `AdoptedTopSections map[string]bool` — adopted nullable top-level sections (`envs`, `envsString`, `secretEnvs`, `secretEnvsString`).

Extend `Context`:
- `Targets map[manifest.ResourceKey]*unstructured.Unstructured` — normalized target resources keyed by `ResourceKey`.
- `RenderResources func(map[string]any) ([]*unstructured.Unstructured, error)` — renders and decodes normalized resources for a values map.

Add `AdoptBasePass` in `internal/optimizer/adopt_base.go`:
1. If `len(ctx.Base) == 0` or `len(state.ExtraDeploy) == 0`, return `state` unchanged.
2. Fast path: if `ctx.Verify(ctx.Base)` succeeds, return empty `Overlay: {}` and empty `ExtraDeploy` immediately.
3. Call `ctx.RenderResources(ctx.Base)` once and index normalized rendered base resources by `manifest.ResourceKey`.
4. Collect sorted target keys in `state.ExtraDeploy` whose normalized target object equals `baseResources[key]` (`cmp.Equal`). If none match, return `state` unchanged (no extra renders).
5. For each matching target `key` (and its baseline entry key `eKey`):
   - Generate candidate overlay mutations that remove `overlay.extraDeploy[eKey]` together with one candidate base disablement corresponding to `key.Kind`:
     - standard disableable NXS section entries (`overlay[section][k] = {disabled: true}`),
     - `overlay.extraDeploy[baseKey] == nil`,
     - `overlay.imagePullSecrets[k] == nil` (for `Secret`),
     - top-level `overlay[sec] == nil` (`envs`/`envsString` for `ConfigMap`, `secretEnvs`/`secretEnvsString` for `Secret`),
     - subchart entries (`nuc-native-gateway`, `nuc-victoria-metrics`): if the subchart currently has `enabled: false`, expand it to per-entry `null` disablements for all non-null base collection keys (excluding `__helm_docs_example__`) and test removing one key at a time; if already expanded, test removing one remaining `null` key.
   - Commit the first mutation where `ctx.Verify(ctx.Merge(ctx.Base, candidate))` succeeds, deleting `key` from `state.ExtraDeploy` and recording the adopted base key in `AdoptedKeys` / `AdoptedSubchartKeys` / `AdoptedTopSections`.
   - If no candidate verifies, leave `key` untouched in `state.ExtraDeploy`.

### `internal/mapping`

Extend `MapOptions`:
- `PreservedBaseKeys map[string]map[string]bool`
- `PreservedSubchartKeys map[string]map[string]map[string]bool`
- `PreservedTopSections map[string]bool`
- `HasExternalWorkloadWithoutChecksum bool`

In `MapResources`:
- Seed `mappedKeys` and `mappedSubchartKeys` from `PreservedBaseKeys` / `PreservedSubchartKeys` before evaluating `#DisableBase` (and pass `PreservedTopSections` or omit those keys from `disableMap` so adopted `envs`/`secretEnvs` are not re-nullified).
- Honor `HasExternalWorkloadWithoutChecksum` when deciding whether to emit `generic.autoRolloutChecksums: false` alongside native `ConfigMap`/`Secret` mappings so newly mapped configs do not inject unexpected checksum annotations into adopted base workloads.

### `internal/helmorph`

In `Convert`, when `len(opts.BaseValues) > 0`:
1. Build baseline via `mapping.BuildExtraDeployBaseline(parsed.Resources, ...)`.
2. Run `optimizer.Run(optCtx, baselineState, optimizer.AdoptBasePass{})`.
3. If `len(state.ExtraDeploy) == 0`, run `optimizer.PrunePass{}` on `state.Overlay`, verify with `renderAndVerifySet`, and return the serialized overlay (both normal and `--strict` modes).
4. Otherwise, pass only the targets still in `state.ExtraDeploy` into the existing native mapping loop with `PreservedBaseKeys`, `PreservedSubchartKeys`, `PreservedTopSections`, and `HasExternalWorkloadWithoutChecksum` populated from the adopted targets, while continuing to verify against the full `parsed.Resources` set and running `PrunePass` at the end.
5. Keep `trySelectorNameOverride` operating on the full `parsed.Resources` set if the initial attempt fails to verify.

## Decisions
### Decision: Use real-render verification to match disablements during adoption

Rather than re-implementing NXS naming and template logic in `internal/optimizer` to guess which base key produced a rendered resource, `AdoptBasePass` uses one render of `ctx.Base` to identify exact target matches and verifies each candidate un-disablement through `ctx.Verify`. When no targets match `ctx.Base`, zero extra renders occur; when matches exist, every committed adoption is guaranteed semantics-preserving.
