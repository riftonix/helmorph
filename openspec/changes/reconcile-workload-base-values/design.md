# Reconcile Workload Base Values Design

## Context
### Existing Technical Constraints

`mergeValueMaps` already preserves explicit `nil`. Helm coalesces the merged layers with chart defaults before validating the schema. Scoped `null` values that survive coalescing can override map inheritance and count toward same-scope key collisions. The current additive probe captures one main container per family and may fail even when the real workload renders.

## Goals / Non-Goals
### Goals

Keep Helm rendering authoritative while separating evidence from probes, proposed overlay edits, and final fallback decisions.

## Architecture and Component Boundaries

Move workload probing and additive reconciliation to `internal/basevalues`. Keep CUE mapping, chart-specific volume override rules and fallback construction in `internal/mapping`. `internal/helmorph` supplies the Helm render function and owns candidate retries, verification and fallback. Preserve original parsed resources; use normalized copies for CUE and rebuild candidate values, never fallback manifests, with inherited contributions removed.

For each naming context and native resource set: map resources, probe effective inheritance, propose local or shared adjustments, and run the volume and mount candidate selection before full verification. Try one scoped correction on an eligible decoded mismatch. Retry untried adjustments before fallback. Apply ordinary `pruneOverlay` only to a verified overlay, then verify the final result again. Keep conditional base `extraDeploy` detection separate from workload probing.

## Component Changes
### Workload Probes

Use the actual release name, render namespace and effective naming context. Select the synthetic workload by rendered identity and use the existing probe-only StatefulSet Service suppression. Probe only container groups present in the family. Capture annotations, volumes, and group-specific mounts, `env` and `envFrom`. Trigger a probe for family shorthand environment sources or a nonempty `sharedEnvironment` opted into by the family even in the absence of other additive settings.

Keep unrelated resources disabled in the synthetic overlay, including base ConfigMaps and Secrets. Shorthand ConfigMap and Secret references render from values independently of whether those objects render. Set `generic.autoRolloutChecksums: false` in the probe overlay so checksum generation neither requires those objects nor contaminates additive annotation results. The final render uses the real checksum setting and the actual resource set. Treat probe results as provisional when custom templates depend on the disabled resources or other probe-only values.

If the synthetic workload fails to render and its family opts into shared environment settings, retry once. For each main and init group, collect distinct sets of `env` names from the native input containers and create one synthetic container per set. Supply those names as literal list entries with placeholder values, leaving family `env` contributions visible. Discard the injected entries by position in the appended local list and use each result only for the matching group and name set. Keep local entries for shared names shadowed by the placeholders; their inheritance was not confirmed. Confirm volume, mount and annotation evidence before subtraction as for the ordinary probe.

If the retry fails or a probe cannot be decoded or identified, keep unconfirmed fields local and retain successful results from other families. Probe failure alone is not an error. If the real render also fails and the family has shared environment opt-ins, try the applicable group adjustments below even without a probe result. Reprobe only after changing values or context, with at most two attempts for a family in a fixed context.

### Environment Reconciliation

Compare effective entries for each workload and container group. Subtract only complete matching occurrences with compatible order and multiplicity. A raw map key can be a template and differ from its rendered variable name; only replace or suppress an entry by raw key when the match is unambiguous. Try local maps for same-key replacements and `null` deletions. Keep lists for order, repeated names and distinct absent, empty and null values.

Try these adjustments when local changes are insufficient:

1. For `envFrom`, `envConfigmaps` and `envSecrets`, a nonempty family list replaces that source for main containers only. An explicit family `[]` suppresses that source in both groups. When an entire group needs no shared settings, remove the group from `inheritSharedEnvironment`; otherwise try the affected family list first and restore imports locally as needed.
2. Clear a conflicting family `env` list with `[]`. Narrow the conflicting resource's selected keys in `envsFromConfigmap` or `envsFromSecret` (`[]` removes the selection). A local `null` cannot remove a shared list item or selected key. If local overrides and family changes are insufficient, remove the affected group from `inheritSharedEnvironment`; use `[]` if no groups remain.
3. If the family `env` map forces the wrong order, set the conflicting raw keys to `null` at family scope and restore entries in local lists. If that is insufficient, replace the family map with `[]`. Re-evaluate any shared entries previously shadowed by the family map.

Leave `sharedEnvironment` and unrelated families alone. After an adjustment, refresh affected evidence and rebuild entries for every consumer, including both container groups, from the original targets. Preserve native `valueFrom` references and check how restoring shorthand references affects the real rollout annotations.

### Inherited Volume and Mount Lists

Reuse the earlier change's local alternatives and scoped map overrides. Track list contributions by scope, field, complete entry and position. Try replacing a list at the same local path first. If a broader list conflicts, narrow each contributing family list (`volumes`, `extraVolumes`, `volumeMounts`, or `extraVolumeMounts`) to the subsequence compatible with every consumer, preserving order. Try clearing it with `[]` if the subsequence is insufficient. Apply the same adjustment to a contributing `generic` list only after narrower choices fail. A family `[]` does not cancel a generic list.

After changing a shared list, refresh evidence and restore all required entries for all affected consumers, including other families and both container groups. Recheck typed references and combined volume and mount effects. Change the shared list and its dependent local entries together in a candidate; discard them together on rejection. Rebuild if the native resource set changes.

### Correcting Excess Rendered Entries

For a decoded full-set mismatch with base values, compare normalized `volumes`, `volumeMounts`, `env`, and `envFrom` for affected native workloads, matching workload identity and container group and name. Inspect every affected list even if the mismatch report shows only the first difference. Treat omitted target lists as empty. Allow one correction per distinct original candidate, in strict and normal modes:

- Remove a redundant local contribution only if the complete entry matches and order and multiplicity can be preserved.
- For an unwanted inherited map entry, inspect the affected base and overlay paths on demand. Try a scoped `null` only for an unambiguous key, using the existing volume and environment rules. This can work even without a local duplicate. Skip ambiguous template names and inherited list items; shared list edits belong to the reconciliation step.

Combine safe edits on one copy and verify it once against the full set. Accept only a full match. Otherwise discard the copy and keep the original diagnostics. A decoded residual report can identify which resources still need fallback after other alternatives are exhausted. Use it only when the corrected and remaining mismatches are attributable to independent resources and no unrelated mismatch appeared. On render or decode failure or ambiguous ownership, isolate the failures from clean inputs. In normal mode rebuild after forcing only the remaining failing owners to `extraDeploy`. In strict mode return an error with empty stdout. Publish fallback diagnostics only for the accepted overlay.

### Layered Values

Keep the shared merge implementation. Preserve a present `nil` through copying, candidate comparison, pruning and serialization; a later user layer can replace it. Leave chart-default coalescing and schema validation to Helm. Round-trip generated YAML through `verify` with the original base layers, rather than relying solely on the in-memory overlay.

## Decisions
### Decision: Use confirmed render evidence for inheritance

An isolated workload can fail on duplicate shared `REGION` values that the real workload shadows. A bounded retry can recover inherited lists and imports that a local map deletion could never remove. The scoped correction handles remaining excess entries without building a separate base model or accepting a partially verified overlay.

## Risks / Trade-offs

- Probe-only settings can change `tpl` results. The original and retried probes inform candidate construction; the full render remains the acceptance test.
- Try only the listed local, family and generic adjustments, and avoid duplicate effective candidates within the same context. Some hand-written native values can still reproduce cases that fall back here.
