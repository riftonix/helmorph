# Reconcile Rendered Workloads Design

## Context
### Existing Technical Constraints

`renderAndVerifySet` already renders and decodes the full resource set on every verification check. Map-valued inherited fields (`annotations`, `podAnnotations`) merge without duplication in NXS and are already stripped by `optimizer.PrunePass` (which detects inherited values via overlay-only render diff). List-valued additive fields (`volumes`, `imagePullSecrets`, `env`, `envFrom`, `volumeMounts`) duplicate when emitted locally alongside `generic` or `<section>General` base lists, or appear unexpectedly when a base `<section>General` list is unwanted by every workload in that section.

In `nxs-universal-chart:3.2.6` (`nuc-common`), template concatenation order differs by field:

- `helpers.workloads.envs` and `helpers.workloads.envsFrom` (`_workloads.tpl`) render `[general..., local...]` (`prepend`).
- `helpers.volumes.renderVolume` and `helpers.volumes.renderVolumeMounts` (`_volumes.tpl`) render `[local..., general..., generic...]` (`append`), supporting both primary fields (`extraVolumes`, `volumeMounts`) and sibling slice fields (`volumes`, `extraVolumeMounts`).
- `helpers.pod` (`_pod.tpl`) renders `[topLevelMap..., local.imagePullSecrets..., local.extraImagePullSecrets..., generic.extraImagePullSecrets...]` (`append` relative to `generic.extraImagePullSecrets`).

`internal/optimizer` must remain free of Helm SDK, CUE, and `internal/mapping` imports. `optimizer.PrunePass` only recurses into maps (`map[string]any`), not slice elements (`[]any`), so redundant empty slices left inside list-form containers would persist in the final YAML.

## Architecture and Component Boundaries
### Architecture Overview

Reconciliation runs inside `NativeLiftPass.runLiftLoop` using the already-decoded normalized render returned by `Context.VerifyReport`, keeping `internal/optimizer` chart-agnostic while delegating NXS-specific reconciliation to `internal/mapping` driven by declarative CUE metadata.

```mermaid
flowchart TD
    Lift["Ops.Lift (CUE mapping)"] --> Verify["ctx.VerifyReport (render + normalize)"]
    Verify -->|"OK"| Done["Return verified LiftResult"]
    Verify -->|"Mismatch and Reconcile != nil"| Rec["Ops.Reconcile (overlay, decisions, rendered, adoptedKeys)"]
    Rec -->|"unchanged"| NameOrFail["TryNameOverride (iter == 0) / Strict / Fallback"]
    Rec -->|"changed"| ReVerify["ctx.VerifyReport (base + reconciled)"]
    ReVerify -->|"OK"| Commit["Commit reconciled overlay and return"]
    ReVerify -->|"No new mismatched keys (subset)"| Replace["Replace report = recReport"]
    Replace --> NameOrFail
    ReVerify -->|"New mismatched keys or render error"| NameOrFail
    NameOrFail -->|"Non-strict: demote mismatched keys"| Lift
```

## Component Changes
### `internal/manifest`

- Export a non-mutating `CanonicalizeValue(any) any` in `internal/manifest/normalize.go` (returning a canonicalized copy with the same numeric normalization as `NormalizeResource`, without mutating caller maps or slices in place) so overlay list items can be compared safely against normalized `targets` and `rendered` resources.

### `internal/optimizer`

- Update `Context.VerifyReport` to return `(*manifest.VerifyReport, []*unstructured.Unstructured, error)` where the returned slice contains the already-decoded, normalized rendered resources (zero extra renders or decodes).
- Add `Reconcile func(overlay map[string]any, decisions []LiftDecision, rendered []*unstructured.Unstructured, adoptedKeys map[string]map[string]bool) (map[string]any, bool)` to `LiftOps`.
- In `NativeLiftPass.runLiftLoop`: when `mapErr == nil && renderErr == nil && !report.OK()` and `p.Ops.Reconcile != nil`, run reconciliation **before** `TryNameOverride` (on `iter == 0`) and **before** the `p.Strict` failure return:
  1. Invoke `reconciled, changed := p.Ops.Reconcile(result.Overlay, result.Decisions, rendered, adoptedKeys)`.
  2. If `changed`, call `recReport, _, recErr := ctx.VerifyReport(ctx.Merge(ctx.Base, reconciled))`.
  3. If `recErr == nil && recReport.OK()`, commit `result.Overlay = reconciled` and return immediately (succeeding in both normal and `--strict` modes).
  4. If `recErr == nil && !recReport.OK()` and every mismatched key in `recReport` was already mismatched in `report` (no new mismatched keys introduced - subset, including equal key set when a single workload has another residual mismatch), replace `report = recReport` before `Strict` checks and `recordMismatchedFallbacks` so `--strict` and fallback diagnostics report the real residual mismatch and non-strict mode keeps repaired workloads native while only the remaining broken workloads fall back to `extraDeploy`.

### `internal/mapping`

- Add `#workloadGeneralSection` and `#workloadAdditiveLists` (with `#AdditiveListRule`) in `internal/mapping/rules/context.cue` as the single declarative source of truth for NXS workload sections and additive list semantics:

```cue
#AdditiveListRule: {
	manifestField:         string
	overlayField:          string
	target:                "pod" | "container"
	includeInitContainers: bool | *false
	inheritedPosition:     "prepend" | "append"
	baseLocalFields:       [...string] | *[overlayField]
	generalFields:         [...string] | *[]
	genericFields:         [...string] | *[]
}

#workloadAdditiveLists: [string]: #AdditiveListRule
#workloadAdditiveLists: {
	volumes: {
		manifestField:     "volumes"
		overlayField:      "extraVolumes"
		target:            "pod"
		inheritedPosition: "append"
		baseLocalFields:   ["extraVolumes", "volumes"]
		generalFields:     ["extraVolumes", "volumes"]
		genericFields:     ["extraVolumes", "volumes"]
	}
	imagePullSecrets: {
		manifestField:     "imagePullSecrets"
		overlayField:      "extraImagePullSecrets"
		target:            "pod"
		inheritedPosition: "append"
		baseLocalFields:   ["extraImagePullSecrets", "imagePullSecrets"]
		genericFields:     ["extraImagePullSecrets"]
	}
	env: {
		manifestField:     "env"
		overlayField:      "env"
		target:            "container"
		inheritedPosition: "prepend"
		generalFields:     ["env"]
	}
	envFrom: {
		manifestField:     "envFrom"
		overlayField:      "envFrom"
		target:            "container"
		inheritedPosition: "prepend"
		generalFields:     ["envFrom"]
	}
	volumeMounts: {
		manifestField:         "volumeMounts"
		overlayField:          "volumeMounts"
		target:                "container"
		includeInitContainers: true
		inheritedPosition:     "append"
		baseLocalFields:       ["volumeMounts", "extraVolumeMounts"]
		generalFields:         ["volumeMounts", "extraVolumeMounts"]
		genericFields:         ["volumeMounts", "extraVolumeMounts"]
	}
}
```

  Decode both CUE tables once via `compiledRules()` (cached by `sync.OnceValue`) into Go structs so reconciliation incurs zero per-call CUE overhead.
- Delete `internal/mapping/probe.go` (moving `OwningResourceKeys` into `internal/mapping/mapper.go`), delete `internal/mapping/additive.go`, and remove `BaseAdditive` from `MapOptions` and `MapResources`.
- Add `internal/mapping/reconcile.go` with `ReconcileRenderedWorkloads(overlay, base map[string]any, decisions []ResourceDecision, targets map[manifest.ResourceKey]*unstructured.Unstructured, rendered []*unstructured.Unstructured, adoptedKeys map[string]map[string]bool) (map[string]any, bool)`:
  - Works on a deep copy of `overlay`. Accepts already-normalized `targets` (reusing `optCtx.Targets`) and normalized `rendered` (from `VerifyReport`), indexing `rendered` by `manifest.KeyOf` without re-normalizing.
  - Iterates over each natively mapped workload decision present in both `targets` and `rendered`, applying every rule in `#workloadAdditiveLists` (supporting both map-form and list-form container representations emitted by `#MapContainerList`).
  - Computes per-item excess counts (`count(rendered, item) - count(target, item)`) using exact `reflect.DeepEqual` over canonicalized values (`manifest.CanonicalizeValue` applied to overlay items):
    - Removes up to `excess` matching occurrences from the local overlay list in the direction determined by `rule.inheritedPosition`: **left-to-right (from the start)** for `"prepend"` (`env`, `envFrom`), and **right-to-left (from the end)** for `"append"` (`extraVolumes`, `extraImagePullSecrets`, `volumeMounts`), preserving the relative order of remaining items and intentional repetitions.
    - Handles base masking using `rule.baseLocalFields` (only where Helm map merge can unmask `base`: workload-level fields, or container fields where **both** `overlay` and `base` use map-form containers; never emitting dead `[]any{}` inside list-form containers):
      - When `rule.overlayField` becomes empty after removal, sets it to `[]any{}` if `base` defines a non-empty slice at `rule.overlayField`; otherwise deletes `rule.overlayField` from the overlay.
      - When unexplained excess remains, sets any non-empty base slice in `rule.baseLocalFields` at the same workload/container path that the overlay omitted (for example, `extraVolumeMounts`, `volumes`, `imagePullSecrets`, or an omitted `overlayField`) to `[]any{}`.
    - Tracks per-section unexplained excess and matched items.
  - For each workload section with a `<section>General` map in `base` and no adopted base workloads in `adoptedKeys[section]`: for each `field` in `rule.generalFields` where `base[<section>General][field]` is a non-empty slice (ignoring map-form values) and every natively mapped workload in that section had unexplained excess for that rule, emits `overlay[<section>General][field] = []any{}` unless a workload matched an item from `<section>General`:
    - When `base.generic` defines no non-empty slice across `rule.genericFields`, any local match for that rule means `<section>General` matched.
    - When `base.generic` also defines a non-empty slice across `rule.genericFields`, treat a local match as coming from `<section>General` only if the matched item equals a canonicalized entry in `base[<section>General][field]`, so a `generic`-sourced match does not block clearing an unwanted `<section>General` list.

### `internal/helmorph`

- Update `renderAndVerifySet` (or add a companion `renderAndVerifySetWithResources`) so `optCtx.VerifyReport` normalizes and returns the decoded rendered resources alongside `*manifest.VerifyReport`.
- Delete `probeBaseAdditive` and probe caching from `internal/helmorph/convert.go`.
- Wire `mapping.ReconcileRenderedWorkloads` into `newNativeLiftPass` (when `len(opts.BaseValues) > 0`, passing `optCtx.Targets`) and `trySelectorNameOverride` (when `len(base) > 0`).

## Interfaces
### External Interfaces

External CLI commands, flags, exit codes, and `values.yaml` schema do not change. Observable conversion output and `--strict` diagnostics improve for releases with additive base lists (reconciled workloads stay native even when a sibling fails verification, intentional repeated list items preserve exact order, and `extraImagePullSecrets` / `extraVolumeMounts` / typed slice `volumes` are covered).

Example input and output for a release where `web` needs list reconciliation while `broken` has an irreconcilable `deploymentsGeneral.replicas` mismatch:

```yaml
# base.yaml
generic:
  extraVolumes:
    - name: kerberos
      configMap:
        name: kerberos-config
  extraImagePullSecrets:
    - name: regcred
deploymentsGeneral:
  replicas: 2
  envFrom:
    - configMapRef:
        name: shared-tracing
```

```yaml
# target.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: app-web
spec:
  replicas: 2
  template:
    spec:
      imagePullSecrets:
        - name: regcred
      containers:
        - name: app
          image: nginx:1.27
          envFrom:
            - configMapRef:
                name: shared-tracing
      volumes:
        - name: kerberos
          configMap:
            name: kerberos-config
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: app-broken
spec:
  template:
    spec:
      containers:
        - name: app
          image: nginx:1.27
```

```yaml
# output values.yaml (web stays native without duplicated lists; broken falls back)
deployments:
  web:
    containers:
      app:
        image: nginx
        imageTag: "1.27"
extraDeploy:
  deployment-app-broken: |
    apiVersion: apps/v1
    kind: Deployment
    metadata:
      name: app-broken
    ...
```

Order-preserving removal example for `append` fields (`extraVolumes`, `extraImagePullSecrets`, `volumeMounts`):

```yaml
# Input: generic.extraVolumes = [shared], target volumes = [shared, local, shared]
# Before reconcile: rendered = [shared, local, shared, shared] (excess shared = 1)
# Right-to-left removal on local [shared, local, shared] -> overlay extraVolumes = [shared, local]
# Re-rendered ([local..., generic...]): [shared, local, shared] == target
```

### Internal Interfaces

- `manifest.CanonicalizeValue(v any) any` - returns a deep-copied, numerically canonicalized value without mutating `v`.
- `optimizer.Context.VerifyReport func(map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error)` - returns report plus normalized rendered resources.
- `optimizer.LiftOps.Reconcile func(overlay map[string]any, decisions []LiftDecision, rendered []*unstructured.Unstructured, adoptedKeys map[string]map[string]bool) (map[string]any, bool)` - returns reconciled overlay copy and whether it changed.
- `mapping.ReconcileRenderedWorkloads(overlay, base map[string]any, decisions []ResourceDecision, targets map[manifest.ResourceKey]*unstructured.Unstructured, rendered []*unstructured.Unstructured, adoptedKeys map[string]map[string]bool) (map[string]any, bool)`.

## Decisions
### Decision: Reconcile from real rendered lists instead of synthetic probes

Using the real decoded render inside `NativeLiftPass` eliminates synthetic probe construction, avoids probe-only template failures, preserves order and intentional duplicates via exact excess counting, and lets unrelated workloads stay native even when another workload in the same release requires fallback.

### Decision: Declare NXS additive list rules and render order in CUE

Declaring `#workloadAdditiveLists` alongside `#workloadGeneralSection` in `internal/mapping/rules/context.cue` keeps all NXS chart semantics in CUE (matching `#disableableSections` and `#AdoptCandidates`) while keeping the multiset reconciliation algorithm in Go. Decoded once via `compiledRules()`, it adds zero per-call CUE cost and covers sibling slice aliases (`extraVolumeMounts`, typed `volumes`, `extraImagePullSecrets`) declaratively without extra Go branches.

## Risks / Trade-offs

- **Templated or typed `<section>General` entries combined with `generic` lists:** When both `generic` and `<section>General` define non-empty volume/mount lists AND `<section>General` uses Go templates (`{{ tpl ... }}`) or typed NXS `volumes` syntax (`{name, type}`), literal comparison against raw `base[<section>General]` may not recognize a `<section>General` match and attempt clearing `<section>General` to `[]`. Mitigation: `NativeLiftPass` always validates the reconciled overlay via `ctx.VerifyReport` and rejects any candidate that introduces new mismatched keys, preserving correctness.
- **Adopted workloads in a section:** Skipping `<section>General` clearing when `adoptedKeys[section]` is non-empty is conservative (avoids breaking adopted base workloads); narrowing a shared list while keeping adopted workloads intact remains out of scope for this change and belongs in follow-up shared-list narrowing work.
