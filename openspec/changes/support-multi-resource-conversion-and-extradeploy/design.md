# Support Multi-Resource Conversion, `helm get all` Input, Expanded CUE Rules, and `extraDeploy` Fallback — Design

## Glossary and References

### Glossary
- **Helm release dump (`helm get all`)**: Plain-text multi-section output emitted by `helm get all <release> [-n <ns>]` containing header lines (`NAME:`, `NAMESPACE:`, `STATUS:`, `REVISION:`, etc.) and sections (`USER-SUPPLIED VALUES:`, `COMPUTED VALUES:`, `HOOKS:`, `MANIFEST:`, `NOTES:`).
- **Normalized manifest stream**: Parsed slice of `*unstructured.Unstructured` resources extracted either from `helm get all` (`HOOKS:` + `MANIFEST:`) or from plain multi-document YAML (`helm get manifest`, `kubectl get -o yaml`, or files).
- **Resource identity**: Canonical key `(apiVersion, kind, normalizedNamespace, name)` used to match input resources against rendered resources.
- **Native mapping**: Mapping a Kubernetes resource via embedded CUE rules into a first-class `nxs-universal-chart` `3.2.5` section (`deployments`, `statefulSets`, `services`, `ingresses`, `hooks`, etc.).
- **`extraDeploy` fallback**: Placing an entire resource verbatim (after template-delimiter escaping and portable namespace cleanup) under `extraDeploy.<key>` when NXS `3.2.5` does not support the resource kind, lacks a required field, or fails per-resource render verification.

### References
- [Proposal](proposal.md)
- [Helm Release Input Spec](specs/helm-release-input/spec.md)
- [Native Deployment Conversion Delta Spec](specs/native-deployment-conversion/spec.md)
- [Deployment Values Verification Delta Spec](specs/deployment-values-verification/spec.md)
- Existing implementation: `cmd/helmorph/main.go`, `internal/helmorph/{convert,verify,values,render}.go`, `internal/mapping/{mapper.go,rules/*.cue}`
- Pinned chart: `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5` (`templates/_compat.tpl`, `templates/workloads/*`, `templates/batch/*`, `templates/networking/*`, `templates/misc/*`, `templates/observability/*`, `templates/rbac/*`, `templates/security/*`, `templates/storage/*`, `values.schema.json`)

## Context

### Problem Context
See [proposal.md](proposal.md). The prototype currently converts and verifies only one `apps/v1 Deployment` with `replicas` and a single tagged container, requiring explicit `--release-name`, a file argument, and strict equality on chart-managed metadata labels. Real Helm releases (exemplified by CRPT services built on shared `nxs*.yaml` base values and component `values*.yaml` overlays) contain multiple resource kinds, Helm hooks, rich container/pod specs, CRDs (`HTTPRoute`, `VMServiceScrape`, `ServiceMonitor`), and shared `deploymentsGeneral` / `generic` layers.

### Technical Constraints
- **Single pinned chart version**: Only `nxs-universal-chart` `3.2.5` (SHA-256 verified) is supported.
- **Strict package boundary**: `internal/helmorph` MUST NOT import `cuelang.org/go` and MUST NOT hardcode NXS chart value keys (`deployments`, `statefulSets`, `extraDeploy`, `releasePrefix`, `generic`, `disabled`, etc.). All NXS `3.2.5` schema/key knowledge stays inside `internal/mapping`.
- **Offline, self-contained**: No Kubernetes API calls and no shelling out to `helm`, `kubectl`, or `cue`.
- **NXS `3.2.5` template behaviors verified from chart source**:
  - `helpers.pod` (`templates/_compat.tpl`) is shared across `deployments`, `statefulSets`, `daemonSets`, `pods`, `jobs`, `cronJobs`, and `hooks`.
  - `helpers.workloads.containerEntries` accepts both map (sorted alphabetically via `sortAlpha`) and slice (preserving explicit container order).
  - `helpers.workloads.containerImage` always formats `<image>:<imageTag>`; digest-only (`@sha256:...`) and untagged images cannot be natively represented.
  - `helpers.app.labels` unconditionally emits `app.kubernetes.io/name`, `app.kubernetes.io/instance`, `helm.sh/chart`, `app.kubernetes.io/managed-by`, and `app.kubernetes.io/version` on every native resource; `helpers.app.podSelectorLabels` unconditionally emits `app.kubernetes.io/name` and `app.kubernetes.io/instance` on workload pod templates even when `generic.useDefaultSelectorLabels: false`.
  - `templates/networking/svc.yml` auto-generates a headless `Service` (`clusterIP: None`) for every enabled `statefulSet` unless a matching key exists in `services`.
  - `templates/workloads/statefulset.yml` emits `strategy:` instead of `updateStrategy:` and omits `podManagementPolicy`.
  - `templates/misc/configmap.yml` and `templates/security/secret.yml` attach default hook annotations (`pre-install,pre-upgrade`, weight `-999`) unless `generic.hookAnnotations: null`.
  - `templates/misc/extra.yml` renders every `extraDeploy` entry through `helpers.tplvalues.render` (`tpl`), so literal `{{` / `}}` inside raw manifests must be escaped.
  - `deploymentsGeneral` / `*General` / `generic` fields `env`, `envFrom`, `extraVolumes`, and `volumeMounts` are **appended** to container/pod lists during chart rendering.

## Goals / Non-Goals

### Goals
- Support `helm get all <release> -n <ns> | helmorph convert ...` and plain YAML (`stdin`, `-`, or file path) seamlessly in both `convert` and `verify`.
- Infer `--release-name` automatically (`--release-name` -> `helm get all` `NAME:` -> `meta.helm.sh/release-name` -> unambiguous `app.kubernetes.io/instance`) and support optional `--namespace` for internal rendering only (never written to native `values.yaml`).
- Normalize inputs and rendered outputs with a single shared normalization policy across `convert` and `verify`.
- Expand `internal/mapping/rules/*.cue` to cover all fields supported by `nxs-universal-chart` `3.2.5` across all native resource kinds, with automatic `releasePrefix: "-"` fallback and render-verified per-resource `extraDeploy` fallback.
- Subtract additive fields contributed by `--base-values` (`generic`, `*General`) and prune redundant overlay keys across multi-resource overlays.

### Non-Goals
- Generating custom template variables (such as `.Values.imageRepository` or `crptTemplates`).
- Mapping optional umbrella CRD subcharts (`nuc-istio`, `nuc-native-gateway`, `nuc-victoria-metrics`, etc.) — those resources fall back to `extraDeploy`.
- Standalone optimization when `--base-values` is not provided.

## CLI Usage Examples

```sh
# Convert a Helm release via helm get all (infers release name, namespace, MANIFEST, and HOOKS)
helm get all prototype -n prod | helmorph convert > values.yaml

# Convert with layered base values
helm get all prototype -n prod \
  | helmorph convert \
      --base-values nxs.yaml \
      --base-values nxs-jmx.yaml \
      --base-values nxs-kerberos.yaml > values.yaml

# Convert from helm get manifest (inferred or explicit release name / namespace)
helm get manifest prototype -n prod | helmorph convert --base-values nxs.yaml > values.yaml
helm get manifest prototype -n prod | helmorph convert --release-name prototype --namespace prod --base-values nxs.yaml > values.yaml

# Convert live objects from kubectl
kubectl get deploy,svc,ing -n prod -l app.kubernetes.io/instance=prototype -o yaml \
  | helmorph convert --base-values nxs.yaml > values.yaml

# Explicit stdin ("-") or file input
helmorph convert - < release.txt > values.yaml
helmorph convert --base-values nxs.yaml release.yaml > values.yaml

# Strict mode without extraDeploy fallback
helm get all prototype -n prod | helmorph convert --strict --base-values nxs.yaml > values.yaml

# Verify generated or edited values against helm get all via stdin
helm get all prototype -n prod \
  | helmorph verify values.yaml \
      --base-values nxs.yaml \
      --base-values nxs-jmx.yaml

# Verify against a file with explicit parameters
helmorph verify values.yaml \
  --release-name prototype \
  --namespace prod \
  --base-values nxs.yaml \
  --reference release.yaml
```

## Architecture and Component Boundaries

```text
Entrypoint (cmd/helmorph/main.go) -> CLI (internal/cli/)
  reads [file | - | stdin] and --base-values files
  passes raw input bytes + optional --release-name / --namespace
        |
        v
internal/input (no Helm render, no CUE, no OCI)
  1. Auto-detect `helm get all` vs plain multi-doc YAML
  2. Extract NAME / NAMESPACE (if helm get all) + combined HOOKS & MANIFEST YAML
  3. manifest.Decode -> []*unstructured.Unstructured
  4. Resolve effective releaseName & renderNamespace (with precedence rules)
        |
        v
internal/manifest (pure Kubernetes manifests: no Helm, no CUE, no OCI)
  5. decode.go: Decode, Identity, ValidateNamespace
  6. normalize.go: NormalizeResource (strip runtime fields, NXS-forced metadata
     labels, empty collections, K8s/NXS defaults, release-scoped namespace;
     preserve selectors strictly)
  7. diff.go: VerifySet(inputs, rendered, renderNamespace) -> structured mismatches
        |
        v
internal/helmorph (pipeline orchestrator)  <===>  internal/mapping (CUE + NXS 3.2.5)
  8. Parse & merge --base-values -> mergedBase
  9. Render baseline/probe if needed to discover additive base contributions
 10. Loop (bounded):
       a. mapping.MapResources(resources, MapOptions{
            ReleaseName, RenderNamespace, Base, BaseAdditive,
            ForceExtraDeploy, AllowUnprefixedFallback,
          }) -> MapResult{Overlay, Decisions}
       b. Render(loaded, mergeValueMaps(mergedBase, overlay), releaseName, renderNamespace)
       c. manifest.VerifySet(inputs, rendered, renderNamespace) -> per-resource diffs
       d. If any natively mapped resource fails verification (or unexpected
          side-effect resource cannot be reconciled), add its identity to
          ForceExtraDeploy (recording reason) and re-run mapping.
 11. When --base-values present: transactionally pruneOverlay against manifest.VerifySet
 12. Final manifest.VerifySet check -> emit overlay YAML to stdout, concise diagnostics to stderr
```

### Component Responsibilities

1. **`cmd/helmorph/main.go` & `internal/cli/` (`root.go`, `convert.go`, `verify.go`)**:
   - `cmd/helmorph/main.go` stays a thin entrypoint (`signal.NotifyContext` + `os.Exit(cli.Run(...))`).
   - `internal/cli` owns Cobra commands, flags, `stdin`/TTY handling, and stream wiring:
   - `convert [flags] [manifest]`: `Args: cobra.MaximumNArgs(1)`. If 0 args or `args[0] == "-"`, read from `cmd.InOrStdin()` (error if `stdin` is a TTY when 0 args are passed).
   - `verify [flags] <values.yaml>`: `Args: cobra.ExactArgs(1)` taking the values YAML file positionally (removing `--values`). `--reference` is **optional** (accepts a file path or `-`); when omitted, reads reference manifests from `cmd.InOrStdin()` (failing if `stdin` is a TTY).
   - Shared flags (`addChartFlags`):
     - `--chart-source` (unchanged)
     - `--release-name` (now **optional**)
     - `--namespace` (new **optional** string; internal render context only)
     - `--base-values` (repeatable `StringArrayVar`, unchanged)
   - `convert`-only flag:
     - `--strict` (optional bool, default `false`): disables `extraDeploy` fallback so unsupported kinds/fields fail instead of falling back (useful for testing CUE rule coverage).
   - Diagnostics (inferred release name, `extraDeploy` fallbacks with reasons) are written to `cmd.ErrOrStderr()` so `stdout` always contains pure YAML (or stays empty for `verify`).

2. **`internal/input/` (`input.go`, `input_test.go`)**:
   - **`Parse(raw []byte) (*Parsed, error)`**:
     - Detects `helm get all` format before YAML decoding:
       - Trim leading blank lines/UTF-8 BOM.
       - Matches `helm get all` when the document begins with `NAME: <non-empty>` followed by standard Helm header lines (`LAST DEPLOYED:`, `NAMESPACE:`, `STATUS:`, `REVISION:`, `CHART:`, `VERSION:`, `APP_VERSION:`, `DESCRIPTION:`, `TEST SUITE:`) and contains at least one top-level section header `MANIFEST:` or `HOOKS:` at column 0.
       - State-machine line scanner partitions top-level sections (`USER-SUPPLIED VALUES:`, `COMPUTED VALUES:`, `HOOKS:`, `MANIFEST:`, `NOTES:`) at column 0 (note: YAML documents inside `HOOKS:` / `MANIFEST:` never start a line with those exact uppercase Helm section headings; `NOTES:` terminates manifest extraction).
       - Extracts:
         - `ReleaseName` from `NAME:`
         - `Namespace` from `NAMESPACE:`
         - Concatenated YAML documents from `HOOKS:` and `MANIFEST:` (separated by `\n---\n`).
     - Otherwise treats `raw` as plain multi-document YAML (`manifest.Decode`).
     - Rejects empty resource sets (`input contains no resources`).
   - **`ResolveReleaseName(explicit string, parsed *Parsed) (name string, inferred bool, err error)`**:
     1. `explicit != ""` -> `(explicit, false, nil)`
     2. `parsed.ReleaseName != ""` (from `helm get all` `NAME:`) -> `(parsed.ReleaseName, true, nil)`
     3. Collect distinct non-empty `metadata.annotations["meta.helm.sh/release-name"]` across all resources -> if exactly 1 unique value, return `(val, true, nil)`; if >1, return ambiguity error.
     4. Collect distinct non-empty `metadata.labels["app.kubernetes.io/instance"]` across all resources -> if exactly 1 unique value, return `(val, true, nil)`; if >1, return ambiguity error.
     5. Otherwise return error explaining that `--release-name` could not be inferred and must be provided explicitly.
   - **`ResolveRenderNamespace(explicit string, parsed *Parsed) (string, error)`**:
     1. `explicit != ""` -> `explicit`
     2. `parsed.Namespace != ""` (from `helm get all` `NAMESPACE:`) -> `parsed.Namespace`
     3. Distinct non-empty `metadata.annotations["meta.helm.sh/release-namespace"]` across resources (if exactly 1 unique value) -> that value
     4. Distinct non-empty `metadata.namespace` across namespaced resources (if exactly 1 unique value) -> that value
     5. Fallback: `"default"` (used solely for Helm's `ReleaseOptions.Namespace`; never emitted into native `values.yaml`).

3. **`internal/manifest/` (`decode.go`, `normalize.go`, `diff.go`)**:
   - Pure Kubernetes manifest package with zero Helm, CUE, or OCI dependencies (fast unit tests, shared by `internal/input` and `internal/helmorph`).
   - **`decode.go`**: `Decode(data []byte)`, `Identity(resource)`, `ValidateNamespace(resource)`.
   - **`normalize.go`** (shared by both `convert` and `verify`):
     **`NormalizeResource(src *unstructured.Unstructured, renderNamespace string) *unstructured.Unstructured`**:
     Returns a deep-copied normalized resource:
     - **Cluster/runtime fields stripped**:
       - Top-level `status`
       - `metadata.uid`, `metadata.resourceVersion`, `metadata.generation`, `metadata.creationTimestamp`, `metadata.managedFields`, `metadata.selfLink`, `metadata.finalizers` (if empty)
       - Runtime annotations in `metadata.annotations`:
         - `deployment.kubernetes.io/revision`
         - `kubectl.kubernetes.io/last-applied-configuration`
         - `meta.helm.sh/release-name`
         - `meta.helm.sh/release-namespace`
     - **NXS-forced standard metadata labels ignored** (removed from `metadata.labels`, `spec.template.metadata.labels`, and `spec.jobTemplate.spec.template.metadata.labels` ONLY — **NEVER** removed from `spec.selector.matchLabels` or `Service.spec.selector` or `affinity`/`topologySpreadConstraints`/`networkPolicy` selectors):
       - `app.kubernetes.io/name`
       - `app.kubernetes.io/instance`
       - `helm.sh/chart`
       - `app.kubernetes.io/managed-by`
       - `app.kubernetes.io/version`
     - **Namespace normalization**:
       - For cluster-scoped kinds (`PersistentVolume`, `ClusterRole`, `ClusterRoleBinding`, `Namespace`, `StorageClass`, `CustomResourceDefinition`, `IngressClass`, `PriorityClass`): strip empty `metadata.namespace`.
       - For namespaced kinds: if `metadata.namespace` is missing, empty, or equals `renderNamespace`, normalize it to `""` (release-scoped) so manifests without `metadata.namespace` (typical in `helm get manifest` and portable `extraDeploy`) match NXS-rendered manifests that stamp `namespace: {{ .Release.Namespace }}`. If `metadata.namespace` is non-empty and differs from `renderNamespace` (cross-namespace resource), keep it intact!
     - **Empty collections & nil keys**:
       - Delete keys whose value is `nil` or an empty map `{}` on `metadata.annotations`, `metadata.labels`, `spec.template.metadata.annotations`, `spec.template.metadata.labels`, `spec.jobTemplate.spec.template.metadata.*`, `spec.template.spec.volumes` (empty `[]`), and `containers[*].volumeMounts` / `initContainers[*].volumeMounts` (empty `[]`).
     - **NXS-unavoidable Kubernetes defaults**:
       - `apps/v1 Deployment`: remove `spec.progressDeadlineSeconds` when equal to `600`.
       - Any PodSpec container / initContainer: remove `imagePullPolicy` when equal to `"IfNotPresent"`.
       - `v1 Service`: remove `spec.ports[*].protocol` when equal to `"TCP"`.
       - `networking.k8s.io/v1 Ingress`: remove `spec.rules[*].http.paths[*].pathType` when equal to `"Prefix"`.
       - `batch/v1 Job` (hook or job): remove `spec.template.metadata.name` when equal to `metadata.name` (NXS `helm-hooks.yml` sets `template.metadata.name: {{ $fullName }}`).
       - `v1 ConfigMap` / `v1 Secret`: normalize empty `data: {}` / `binaryData: {}`.
     - **Numeric type normalization**: ensure YAML/JSON integer representations (`int`, `int64`, `float64` whole numbers where unstructured YAML decodes `int64`) compare consistently without false type mismatches.
   - **`diff.go`**:
     **`VerifySet(inputs, rendered []*unstructured.Unstructured, renderNamespace string) *VerifyReport`**:
     - Normalizes both slices via `NormalizeResource(..., renderNamespace)`.
     - Indexes by `ResourceIdentity` (`(apiVersion, kind, normalizedNamespace, name)`).
     - Detects:
       - Duplicate identities in rendered set
       - Missing resources (present in input, absent in rendered)
       - Unexpected resources (present in rendered, absent in input)
       - Per-resource field diffs using `cmp.Equal` + `diffReporter`, returning a structured list of `ResourceMismatch{Identity, Kind, Reason}` so `internal/helmorph` knows **exactly which resources** failed verification and why!
     - Formats a concise human-readable error for CLI `stderr` when `len(Mismatches) > 0`.

4. **`internal/helmorph/` (`convert.go`, `verify.go`, `render.go`, `values.go`)**:
   - Pipeline orchestrator tying together `ocichart`, `input`, `manifest`, `mapping`, Helm v4 rendering (`render.go`), and layered values merging/pruning (`values.go`).
   - Zero `cuelang.org/go` imports and zero hardcoded NXS chart keys.

5. **`internal/mapping/` (CUE rules + NXS 3.2.5 logic)**:
   All NXS keys and rules stay isolated inside `internal/mapping`:
   - **Embedded CUE package `nxs` (`internal/mapping/rules/`)**:
     - `context.cue`: `context` (`releaseName`, `renderNamespace`, `base`, `baseAdditive`, `forceExtraDeploy`, `useUnprefixedFallback`), `#EffectivePrefix`, `#ResourceKey`, `#StripManagedLabels`, `#GlobalFlags` (`generic.useDefaultSelectorLabels`, `generic.hookAnnotations`, `generic.autoRolloutChecksums`, `releasePrefix`).
     - `pod.cue`: Reusable `#Container` and `#PodSpec` mappings matching `helpers.pod` (`_compat.tpl`) completely:
       - Handles container ordering: emits map `{ "<name>": ... }` when container names are already alphabetically ordered (cleaner idiomatic NXS YAML), or slice `[ { name: ..., ... } ]` when multiple containers have non-alphabetical order so container order is preserved!
       - Splits `image` into `image` + `imageTag` (rejecting digest `@sha256:` or tagless images so they trigger `extraDeploy` fallback).
       - Maps all supported container fields: `imagePullPolicy`, `stdin`, `tty`, `securityContext`, `command`, `args`, `env`, `envFrom`, `ports`, `lifecycle`, `startupProbe`, `livenessProbe`, `readinessProbe`, `resources`, `volumeMounts`.
       - Maps all supported pod fields: `serviceAccountName`, `automountServiceAccountToken`, `hostAliases`, `affinity`, `topologySpreadConstraints`, `priorityClassName`, `dnsPolicy`, `dnsConfig`, `restartPolicy`, `nodeSelector`, `tolerations`, `securityContext`, `extraImagePullSecrets`, `terminationGracePeriodSeconds`, `initContainers`, `containers`, `extraVolumes`.
       - **Unsupported field guard**: Explicitly checks for PodSpec / Container fields absent from NXS `3.2.5` (e.g. `hostNetwork`, `hostPID`, `hostIPC`, `shareProcessNamespace`, `runtimeClassName`, `schedulerName`, `enableServiceLinks`, `ephemeralContainers`, `workingDir`, `resizePolicy`, etc.) — if present, marks the resource ineligible for native mapping so it routes cleanly to `extraDeploy`.
     - `workloads.cue`:
       - `deployments`: `replicas`, `strategy`, `progressDeadlineSeconds`, `revisionHistoryLimit`, `labels`, `annotations`, `podLabels`, `podAnnotations`, `extraSelectorLabels` + `#PodSpec` (rejects `minReadySeconds`, `paused`, `selector.matchExpressions` -> `extraDeploy`).
       - `statefulSets`: `replicas`, `serviceName`, `minReadySeconds`, `revisionHistoryLimit`, `volumeClaimTemplates`, `labels`, `annotations`, `podLabels`, `podAnnotations`, `extraSelectorLabels` + `#PodSpec` (rejects `updateStrategy`, `podManagementPolicy`, `selector.matchExpressions` -> `extraDeploy`).
       - `daemonSets`: `strategy` (mapped from K8s `updateStrategy`), `minReadySeconds`, `revisionHistoryLimit`, metadata + selectors + `#PodSpec`.
       - `pods`: metadata + `#PodSpec`.
       - `jobs` (non-hook `batch/v1 Job`): `parallelism`, `completions`, `activeDeadlineSeconds`, `backoffLimit`, `ttlSecondsAfterFinished`, `restartPolicy`, metadata + `#PodSpec`.
       - `cronJobs` (`batch/v1 CronJob`): `schedule`, `concurrencyPolicy`, `failedJobsHistoryLimit`, `successfulJobsHistoryLimit`, `startingDeadlineSeconds`, `suspend`, `timeZone`, job-level fields + `#PodSpec`.
       - `hooks` (`batch/v1 Job` with `metadata.annotations["helm.sh/hook"]`): `kind`, `weight` (`helm.sh/hook-weight`), `deletePolicy` (`helm.sh/hook-delete-policy`), job-level fields + `#PodSpec`.
     - `networking.cue`:
       - `services`: `clusterIP`, `type`, `loadBalancerIP`, `loadBalancerClass`, `allocateLoadBalancerNodePorts`, `externalTrafficPolicy`, `loadBalancerSourceRanges`, `healthCheckNodePort`, `externalIPs`, `ports`, `extraSelectorLabels`, `labels`, `annotations`. (Also accounts for NXS auto-generated headless Services for `statefulSets`.)
       - `ingresses`: `ingressClassName`, `labels`, `annotations`, `hosts[].hostname`, `hosts[].paths[]` (`path`, `pathType`, `serviceName`, `servicePort`), `extraTls` (when `spec.tls` present).
       - `networkPolicies`: `podSelector`, `policyTypes`, `ingress`, `egress`, `labels`, `annotations`.
     - `config.cue`:
       - `configMaps`: `data`, `binaryData`, `labels`, `annotations` (guarding against reserved key `envs`).
       - `secrets`: `type`, `data` (decoding base64 or passing via `helpers.secrets.render` as NXS `3.2.5` expects — verified against `templates/security/secret.yml`!), `labels`, `annotations` (guarding against reserved key `secret-envs`).
     - `observability.cue`:
       - `hpas`: `apiVersion`, `scaleTargetRef`, `minReplicas`, `maxReplicas`, `metrics`, `behavior`, `labels`, `annotations`.
       - `pdbs`: `minAvailable`, `maxUnavailable`, `unhealthyPodEvictionPolicy`, `extraSelectorLabels`, `labels`, `annotations`.
     - `rbac.cue`:
       - `serviceAccount`: `automountServiceAccountToken`, `imagePullSecrets`, `labels`, `annotations` (and paired `Role`/`RoleBinding` when matching NXS `serviceaccount.yml` convention, otherwise `Role`/`RoleBinding` fall back cleanly to `extraDeploy`).
     - `storage.cue`:
       - `pvcs`: `accessModes`, `volumeMode`, `volumeName`, `size`, `storageClassName`, `selector`, `labels`, `annotations`.
       - `pvs`: `spec` passthrough, `labels`, `annotations`.
     - `disable.cue`:
       - Updated for multi-resource sets: disables only those resources present in `context.base` that are **not** among the natively mapped target keys across all sections (and avoids emitting redundant `null` for conditional `extraDeploy` entries in `base` that already render empty, verified by render/prune).
     - `extradeploy.cue`:
       - Formats fallback resources under `output.extraDeploy["<deterministic-key>"]` (e.g. `<lower-kind>-<name>`, disambiguated with namespace/index on collision).
   - **Go layer in `internal/mapping/mapper.go`**:
     - `MapResources(resources []*unstructured.Unstructured, opts MapOptions) (*MapResult, error)`:
       - Evaluates per-resource eligibility + naming prefix match:
         - First tries effective prefix from `releaseName` + `base`.
         - If `base` does **not** explicitly set `releasePrefix` and one or more natively mappable resources fail prefix matching, retries with `useUnprefixedFallback: true` (emitting `releasePrefix: "-"` in the overlay) as an automatic fallback before resorting to `extraDeploy`.
       - Prepares `extraDeploy` resource objects with best-practice portability:
         - Strips cluster runtime fields (`status`, `uid`, `resourceVersion`, etc.).
         - **Namespace best practice**: strips `metadata.namespace` when it matches `renderNamespace` or is empty (so `helm upgrade -n <ns>` targets the release namespace cleanly across stands); preserves `metadata.namespace` verbatim when it explicitly targets a *different* namespace (cross-namespace resource).
         - **Template escaping**: recursively escapes any string containing `{{` or `}}` (converting `{{` to `{{ "{{" }}` and `}}` to `{{ "}}" }}`) because NXS `templates/misc/extra.yml` evaluates every `extraDeploy` value through `tpl`.
       - Handles additive base-values subtraction (e.g. CRPT `nxs.yaml` / `nxs-jmx.yaml` / `nxs-kerberos.yaml`):
         - `internal/helmorph` probes the rendered effect of `mergedBase` (or passes rendered `generic` / `*General` contributions via `BaseAdditive`) so `internal/mapping` omits `env`, `envFrom`, `extraVolumes`, `volumeMounts`, `annotations`, and `podAnnotations` already contributed by `base` — and emits empty list overrides (e.g., `hooksGeneral: { envFrom: [] }`) when all resources of a workload kind omit an inherited `*General` list!

6. **Render-Verified Fallback Convergence Loop (`internal/helmorph/convert.go`)**:
   - Step 1: Run `mapping.MapResources` with `ForceExtraDeploy = empty`.
   - Step 2: Render `mergeValueMaps(mergedBase, result.Overlay)` and run `VerifySet`.
   - Step 3: If `VerifySet` passes -> done with mapping!
   - Step 4: If `VerifySet` fails:
     - If `--strict` is set -> fail immediately with the diff diagnostic.
     - Otherwise inspect `VerifyReport.Mismatches`:
       - Every natively mapped resource that has a field diff (or missing resource) is added to `ForceExtraDeploy` with its diff path recorded as the fallback reason.
       - If an unexpected rendered resource is caused by an NXS side-effect (e.g., auto-generated headless `Service` for a `StatefulSet` not present in input), add the owning resource to `ForceExtraDeploy`.
       - If the chart fails schema validation or template rendering for a specific native resource, isolate and move failing resources to `ForceExtraDeploy`.
       - Re-run `mapping.MapResources` (bounded by `len(resources) + 2` iterations so convergence is guaranteed).
   - Step 5: When `--base-values` is non-empty, run `pruneOverlay` (updated to verify against `VerifySet` for the full resource set!).
   - Step 6: Run final `VerifySet` before writing overlay YAML to `stdout`.

## Key Design Decisions & Trade-offs

### Decision 1: Auto-detect `helm get all` by structure, not by a separate CLI flag
- **Choice**: Automatically inspect the input buffer in `ParseInput`: if it begins with `NAME: ` and contains `MANIFEST:` or `HOOKS:` top-level sections, parse it as `helm get all`; otherwise decode as plain YAML.
- **Why**: Users get zero-friction piping (`helm get all my-rel -n my-ns | helmorph convert`) without remembering format flags, and `helm get manifest ... | helmorph convert` / `kubectl get ... -o yaml | helmorph convert` / file arguments all keep working identically.
- **Safety**: Valid Kubernetes YAML manifests always have `apiVersion:` / `kind:` keys and never start with an uppercase `NAME:` header followed by `MANIFEST:` / `HOOKS:` sections, so detection has zero ambiguity.

### Decision 2: `extraDeploy` namespace best practices
- **Choice**: Strip `metadata.namespace` in `extraDeploy` entries when the resource belongs to the release namespace (or has no namespace), and preserve `metadata.namespace` when it explicitly targets a *different* namespace.
- **Why**: Hardcoding a stand-specific namespace (`dev01` / `qa03` / `prod`) inside `extraDeploy` breaks multi-stand promotion of `values.yaml`. Stripping `metadata.namespace` lets `helm upgrade -n <ns>` apply the resource to the target release namespace naturally (standard Helm best practice), while preserving cross-namespace resources (e.g. a Gateway/ConfigMap in `istio-system`) intact.

### Decision 3: Single shared normalization policy in both `convert` and `verify`
- **Choice**: Both `convert` and `verify` call `NormalizeResource` before comparing resource sets.
- **Why**: Guarantees the core invariant: `helmorph convert <input> > values.yaml && helmorph verify values.yaml --reference <input>` (and `helm get all ... | helmorph verify values.yaml`) always exits `0` on the exact same input (whether from `helm get all`, `helm get manifest`, or `kubectl get -o yaml`), without requiring legacy strict-only compatibility flags.
- **Safety rail**: Selectors (`spec.selector.matchLabels`, `Service.spec.selector`) are **never** relaxed during normalization, preventing silent immutable-field drift during live upgrades.

### Decision 4: `releasePrefix: "-"` as automatic fallback when base does not set it
- **Choice**: Keep NXS default prefixed naming (`<release>-<key>`) as the primary behavior (so existing `prototype-web` -> `deployments.web` without `releasePrefix` still works identically), and automatically emit `releasePrefix: "-"` only when `--base-values` does not specify `releasePrefix` and input resource names do not match the default prefix.
- **Why**: Preserves clean idiomatic output when names match the release prefix, while avoiding unnecessary `extraDeploy` fallbacks when converting unprefixed legacy releases standalone without `nxs.yaml`.

### Decision 5: Keep all NXS knowledge inside `internal/mapping`
- **Choice**: `internal/helmorph` passes `ForceExtraDeploy` resource identities and `BaseAdditive` probes to `internal/mapping`; it never constructs `extraDeploy`, `releasePrefix`, `deployments`, or `disabled` maps directly in Go.
- **Why**: Preserves the clean architectural split established in the previous change and keeps all NXS `3.2.5` mapping rules testable offline without Helm.

## Risks and Mitigations

- **Risk**: `helpers.secrets.render` in NXS `3.2.5` base64-encodes `secrets.<name>.data` values (rather than expecting pre-encoded base64).
  - **Mitigation**: Inspect `templates/security/secret.yml` and `_secrets.tpl` during implementation and add dedicated round-trip render tests for `Secret` (both UTF-8 and binary/non-UTF-8 data -> fallback to `extraDeploy` if non-UTF-8 cannot be safely represented in `secrets.<name>.data`).
- **Risk**: `pruneOverlay` runtime on large multi-resource releases (each candidate removal triggers a Helm render).
  - **Mitigation**: Prune top-down (try removing whole resource entries / subtrees first before individual leaves) and skip pruning keys that `mergedBase` cannot possibly cover (using static key presence or fast base-influence check).
- **Risk**: `extraDeploy` entries containing Go template syntax (`{{ ... }}`) breaking `tpl` rendering in NXS `templates/misc/extra.yml`.
  - **Mitigation**: Escape `{{` and `}}` recursively in all string values placed into `extraDeploy` and cover with explicit unit + end-to-end render tests.
- **Risk**: `StatefulSet` auto-generated headless `Service` colliding with input resource set.
  - **Mitigation**: Detect matching headless `Service` in input (suppress redundant explicit `services` entry or map `serviceName` appropriately); if the input has no matching headless `Service` and NXS insists on emitting one, the convergence loop detects the unexpected rendered `Service` and falls back the `StatefulSet` to `extraDeploy`.
