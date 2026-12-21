# Support Native `VMServiceScrape` Mapping and Workload Template Namespace Normalization — Design

## Glossary and References

### Glossary
- **Redundant workload template namespace**: A `namespace` field on `spec.template.metadata` (or `CronJob.spec.jobTemplate.metadata`) that is empty, `null`, or equal to the render namespace on a release-scoped workload. In Kubernetes, workload controllers always create child objects in the parent workload's namespace, and `nxs-universal-chart` `3.2.5` never renders `namespace` inside pod-template metadata.
- **`nuc-victoria-metrics` subchart**: Optional subchart (`version: 1.0.5`) bundled inside `nxs-universal-chart` `3.2.5` behind `condition: nuc-victoria-metrics.enabled` (`false` by default) that renders VictoriaMetrics Operator CRDs, including `VMServiceScrape`.

### References
- [Proposal](proposal.md)
- [Native Deployment Conversion Delta Spec](specs/native-deployment-conversion/spec.md)
- [Deployment Values Verification Delta Spec](specs/deployment-values-verification/spec.md)
- GitHub Issue: `riftonix/helmorph#39`
- Pinned chart: `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5`:
  - `Chart.yaml` (`condition: nuc-victoria-metrics.enabled`, `name: nuc-victoria-metrics`, `version: 1.0.5`)
  - `values.yaml` (`nuc-victoria-metrics.enabled: false`)
  - `charts/nuc-victoria-metrics/templates/{_helpers.tpl,vmservicescrape.yaml}`
  - `charts/nuc-victoria-metrics/values.yaml` and `values.schema.json`
  - `templates/misc/helm-hooks.yml`, `templates/batch/{job.yml,cronjob.yml}`, `templates/workloads/*.yml`
  - `charts/nuc-common/templates/_pod.tpl` and `values.schema.json` (confirmed: `terminationMessagePolicy` is absent)

## Context

### Verified `nuc-victoria-metrics` `1.0.5` Chart Behavior
Inspected directly from the pinned `nxs-universal-chart` `3.2.5` archive:
- **Enablement**: Controlled by `Chart.yaml` dependency `condition: nuc-victoria-metrics.enabled` (default `false` in root `values.yaml`). `internal/helmorph/render.go` already evaluates `Chart.yaml` conditions via `v2/util.ProcessDependencies`.
- **Naming & Entry Key**: Unlike `nuc-native-gateway` (where the map key *is* `metadata.name`), `nuc-victoria-metrics` treats the map key under `vmServiceScrapes` as a stable entry identifier and requires `item.name` (`metadata.name: {{ required ... $item.name }}`, schema `required: ["name"]`). There is no reserved `__helm_docs_example__` skip key.
- **Namespace**: `metadata.namespace: {{ default $root.Release.Namespace $item.namespace }}`. Cross-namespace `VMServiceScrape` resources are natively supported via `entry.namespace`.
- **API Version**: Defaults to `nuc-victoria-metrics.apiVersions.vmServiceScrape` (`operator.victoriametrics.com/v1beta1`), overridable per resource via `entry.apiVersion`.
- **Labels & Annotations**:
  - `nuc-victoria-metrics.labels` emits `app.kubernetes.io/name`, `app.kubernetes.io/instance`, `app.kubernetes.io/managed-by`, `helm.sh/chart` — all already stripped by `#NXSManagedLabels` and `manifest.NormalizeResource`.
  - Merges `commonLabels` / `commonAnnotations` beneath per-item `labels` / `annotations` via `mustMergeOverwrite` and renders via plain `toYaml`.
- **Spec Rendering**:
  - `spec` is validated in `values.schema.json` as `freeFormObject` (`type: object`, `additionalProperties: true`) and rendered via plain `toYaml . | nindent 2` (guarded by `{{- with $item.spec }}`).
  - Crucially, `nuc-victoria-metrics` does **not** run `tpl` on `spec` (unlike `nuc-native-gateway`). Therefore Go template delimiters (`{{` / `}}`) inside `VMServiceScrape.spec` MUST NOT be escaped.
- **Suppression & Schema**:
  - `values.schema.json` sets `additionalProperties: false` on `resourceItem` (allowed keys: `name`, `namespace`, `labels`, `annotations`, `apiVersion`, `spec`, `status`). `disabled` is not allowed.
  - Suppressing an inherited entry uses `null` (`anyOf: [resourceItem, null]`); disabling the entire subchart uses `nuc-victoria-metrics.enabled: false`.

### Verified Workload Template Metadata Behavior
- `templates/misc/helm-hooks.yml`, `templates/batch/job.yml`, `templates/batch/cronjob.yml`, and `templates/workloads/{deployment,statefulset,daemonset}.yml` never render `namespace` inside `spec.template.metadata` (or `CronJob.spec.jobTemplate.metadata`).
- In `internal/mapping/rules/workloads.cue`, `#PodTemplateMeta` is a closed definition accepting only `name`, `labels`, and `annotations`.
- In `internal/manifest/normalize.go`, `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet`, `Job`, and `CronJob` all flow through `normalizeWorkloadTemplate`. Normalizing redundant release-scoped `namespace` there covers Job hooks and all other workloads uniformly without special-casing hooks.

### Why `terminationMessagePolicy` Is Excluded
- `charts/nuc-common/templates/_pod.tpl` and root `values.schema.json` (`workloadContainer`) in `nxs-universal-chart` `3.2.5` do not support `terminationMessagePolicy` on `containers` or `initContainers`.
- Every default currently stripped in `internal/manifest/normalize.go` (`imagePullPolicy: IfNotPresent`, `progressDeadlineSeconds: 600`, `protocol: TCP`, `pathType: Prefix`) is an NXS-unavoidable default that the chart unconditionally renders. `terminationMessagePolicy` is not rendered by the chart at all, so stripping `File` would be a one-off K8s API default workaround while still leaving `FallbackToLogsOnError` unrepresentable.

## Mapping Examples

### Example 1: Job Hook with Redundant Release-Scoped `spec.template.metadata.namespace`

**Input (`--release-name prototype --namespace prod --strict`):**
```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migrate
  namespace: prod
  annotations:
    helm.sh/hook: pre-upgrade
    helm.sh/hook-weight: "-5"
    helm.sh/hook-delete-policy: before-hook-creation
spec:
  template:
    metadata:
      name: prototype-migrate
      namespace: prod
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: app/migrate:1.2.3
```

**Generated overlay (`values.yaml`):**
```yaml
hooks:
  migrate:
    kind: pre-upgrade
    weight: "-5"
    deletePolicy: before-hook-creation
    restartPolicy: Never
    containers:
      migrate:
        image: app/migrate
        imageTag: 1.2.3
```

### Example 2: `VMServiceScrape` (Release-Scoped + Cross-Namespace + Literal `{{ }}`)

**Input (`--release-name prototype --namespace prod --strict`):**
```yaml
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: payments-metrics
  namespace: prod
  labels:
    team: payments
  annotations:
    example.com/note: "{{ $labels.app }}"
spec:
  selector:
    matchLabels:
      app: payments
  endpoints:
    - port: metrics
      path: /metrics
      metricRelabelConfigs:
        - replacement: "{{ $labels.app }}"
          targetLabel: expr
---
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: payments-metrics
  namespace: monitoring
spec:
  endpoints:
    - port: metrics
```

**Generated overlay (`values.yaml`):**
```yaml
nuc-victoria-metrics:
  enabled: true
  vmServiceScrapes:
    monitoring-payments-metrics:
      name: payments-metrics
      namespace: monitoring
      spec:
        endpoints:
          - port: metrics
    payments-metrics:
      name: payments-metrics
      labels:
        team: payments
      annotations:
        example.com/note: "{{ $labels.app }}"
      spec:
        selector:
          matchLabels:
            app: payments
        endpoints:
          - port: metrics
            path: /metrics
            metricRelabelConfigs:
              - replacement: "{{ $labels.app }}"
                targetLabel: expr
```

## Architecture and Component Design

### 1. Shared Workload Template Namespace Normalization (`internal/manifest/normalize.go`)

Add a small helper:
```go
func normalizeRedundantNamespace(meta map[string]any, renderNamespace string) {
	rawNS, exists := meta["namespace"]
	if !exists {
		return
	}
	ns, isString := rawNS.(string)
	if rawNS == nil || (isString && (ns == "" || ns == renderNamespace)) {
		delete(meta, "namespace")
	}
}
```
- After top-level `normalizeNamespace(meta, kind, renderNamespace)` runs in `NormalizeResource`, pass `out.GetNamespace()` (the post-normalization parent namespace, which is `""` for release-scoped workloads) and `renderNamespace` into `normalizeDeployment`, `normalizeCronJob`, and `normalizeWorkloadTemplate`.
- Inside `normalizeWorkloadTemplate` (and `normalizeCronJob` for `spec.jobTemplate.metadata`), invoke `normalizeRedundantNamespace(meta, renderNamespace)` only when `parentNamespace == ""`.
- If `meta` becomes empty after normalization, delete `template["metadata"]` (or `jobTemplate["metadata"]`).
- Behavior guarantees:
  - Release-scoped workload with `spec.template.metadata.namespace == renderNamespace` (or `""`/`null`) -> stripped; maps natively and verifies cleanly.
  - Release-scoped workload with `spec.template.metadata.namespace == "other-ns"` -> preserved; rejected by `#PodTemplateMeta` -> falls back to `extraDeploy` (or errors in `--strict`).
  - Cross-namespace workload (`metadata.namespace == "other-ns"`) -> `parentNamespace != ""`, so `spec.template.metadata.namespace` is untouched and the workload continues to fall back cleanly with its original metadata intact.

### 2. `#MapVMServiceScrape` CUE Rule (`internal/mapping/rules/subcharts/nuc_victoria_metrics/vmservicescrape.cue`)

```cue
package nuc_victoria_metrics

import "helmorph.local/nxs"

// #MapVMServiceScrape maps operator.victoriametrics.com/v1beta1 VMServiceScrape
// to nuc-victoria-metrics.vmServiceScrapes.<key>.
// spec is passed through verbatim (freeFormObject rendered via plain toYaml,
// without Helm tpl).
#MapVMServiceScrape: {
	ctx: nxs.#Context
	in: close({
		apiVersion: "operator.victoriametrics.com/v1beta1"
		kind:       "VMServiceScrape"
		metadata:   nxs.#CommonMetadata
		spec?:      {...}
	})

	subchart: "nuc-victoria-metrics"
	section:  "vmServiceScrapes"
	key:      in.metadata.name

	let _vm = (nxs.#OptMap & {#obj: ctx.base, #k: "nuc-victoria-metrics"}).val
	let _apiVersions = (nxs.#OptMap & {#obj: _vm, #k: "apiVersions"}).val
	let _defaultAPIVersion = [
		for k, v in _apiVersions if k == "vmServiceScrape" && v != null && v != "" {v},
		"operator.victoriametrics.com/v1beta1",
	][0]

	let _commonLabels = (nxs.#OptMap & {#obj: _vm, #k: "commonLabels"}).val
	let _commonAnnotations = (nxs.#OptMap & {#obj: _vm, #k: "commonAnnotations"}).val

	let _rawLabels = (nxs.#StripManagedLabels & {
		#labels: (nxs.#OptMap & {#obj: in.metadata, #k: "labels"}).val
	}).result
	let _labels = {
		for k, v in _rawLabels if !([for ck, cv in _commonLabels if ck == k && cv == v {true}, false][0]) {
			"\(k)": v
		}
	}

	let _rawAnnotations = (nxs.#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _annotations = {
		for k, v in _rawAnnotations if !([for ck, cv in _commonAnnotations if ck == k && cv == v {true}, false][0]) {
			"\(k)": v
		}
	}

	let _namespace = [
		for k, v in in.metadata if k == "namespace" && v != null && v != "" {v},
		"",
	][0]

	entry: {
		name: in.metadata.name
		if in.apiVersion != _defaultAPIVersion {
			apiVersion: in.apiVersion
		}
		if _namespace != "" {
			namespace: _namespace
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		for k, v in in if k == "spec" && v != null {
			spec: v
		}
	}
}
```

Note on CUE package loading: `loadRulesPackage()` in `internal/mapping/mapper.go` already walks `rules` recursively and loads `./subcharts/...`, so `subcharts/nuc_victoria_metrics` is automatically discovered and compiled without changing the loader.

### 3. Mapper Routing & Entry-Key Disambiguation (`internal/mapping/mapper.go`)

- Add case to `ruleForResource`:
  ```go
  case apiVersion == "operator.victoriametrics.com/v1beta1" && kind == "VMServiceScrape":
      return ruleSpec{
          pkg:           "subcharts/nuc_victoria_metrics",
          def:           "#MapVMServiceScrape",
          subchart:      "nuc-victoria-metrics",
          section:       "vmServiceScrapes",
          literalName:   true,
          escapeSpecTpl: false,
          disambiguateKey: true,
      }
  ```
- When placing a subchart entry into `secMap`, if `p.rule.disambiguateKey` is true and `entryKey` already exists in `secMap` (for example, two `VMServiceScrape` resources with the same `metadata.name` in different namespaces), pick a deterministic non-colliding key: prefer `<namespace>-<entryKey>` (using `p.norm.GetNamespace()`, falling back to `opts.RenderNamespace`), and append `-2`, `-3`, ... if still taken. Because `entry["name"]` holds the literal `metadata.name`, the rendered resource name is unaffected.
- Also note: if the first resource in input is cross-namespace (`monitoring/payments-metrics`) and the second is release-scoped (`prod/payments-metrics`), disambiguating the colliding entry using its effective namespace (`prod-payments-metrics` or qualifying cross-namespace entries when multiple resources share `metadata.name`) keeps both entries intact and deterministic. Even cleaner: precompute which `(subchart, section, entryKey)` names appear more than once across the input stream, and qualify cross-namespace entries (or all colliding entries where `p.norm.GetNamespace() != ""`) as `<ns>-<name>` so the result does not depend on document ordering in the input YAML!

### 4. Base Disablement for `nuc-victoria-metrics` (`internal/mapping/rules/disable.cue`)

Add `#nucVictoriaMetricsCollections` alongside `#nucNativeGatewayCollections`:
```cue
#nucVictoriaMetricsCollections: [
	"vmAlerts",
	"vmProbes",
	"vmRules",
	"vmScrapeConfigs",
	"vmServiceScrapes",
	"vmStaticScrapes",
]
```
Handle `subchart == "nuc-victoria-metrics"` identically to `nuc-native-gateway`:
- If `enabled == true` and no input resources map to `nuc-victoria-metrics`, emit `"nuc-victoria-metrics": enabled: false`.
- If at least one input resource maps to `nuc-victoria-metrics`, iterate over `#nucVictoriaMetricsCollections` present in `base["nuc-victoria-metrics"]` and set unmapped non-null entries to `null`.

## Verification Strategy
- `go test ./internal/manifest/...` — unit tests for workload template `namespace` normalization (`Job` hooks, `Deployment`, `CronJob` `jobTemplate.metadata` and `spec.template.metadata`, empty/`null`/release-namespace stripped, non-matching namespace preserved, cross-namespace parent preserved).
- `go test ./internal/mapping/...` — offline CUE tests for `#MapVMServiceScrape` (full spec, cross-namespace, colliding names across namespaces, unescaped `{{ }}`, `commonLabels`/`commonAnnotations`, `apiVersions.vmServiceScrape` override, unrepresentable metadata fallback/strict error, `disable.cue` subchart disablement and per-entry nullification), Job hook with release-namespace, and `terminationMessagePolicy` staying out of scope (fallback / strict error).
- `go test ./internal/helmorph/...` — round-trip render-verified tests against pinned `nxs-universal-chart:3.2.5` (`nuc-victoria-metrics:1.0.5`) for Job hooks, workloads, and `VMServiceScrape` (including `--strict`, `--base-values` pruning/disablement, and fallback cases).
- `go test -race ./...` and `go vet ./...` — full test suite including updated unsupported-CRD fallback tests (`ServiceMonitor`/`PodMonitor`) in `internal/mapping`, `internal/helmorph`, and `cmd/helmorph`.
