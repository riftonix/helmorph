# Support Native `VMServiceScrape` Mapping and Workload Template Namespace Normalization

## Why

### Initial Requirements and Drivers
- Issue [#39](https://github.com/riftonix/helmorph/issues/39) identifies avoidable `extraDeploy` fallbacks during real Helm release conversions to `nxs-universal-chart` `3.2.5`:
  1. Workload manifests (especially Helm Job hooks) that include a redundant release-scoped `spec.template.metadata.namespace` (or `spec.jobTemplate.metadata.namespace` on `CronJob`) are rejected by `#PodTemplateMeta` and routed to `extraDeploy` even though `nxs-universal-chart` `3.2.5` can reproduce the workload natively.
  2. `VMServiceScrape` (`operator.victoriametrics.com/v1beta1`) resources have no native CUE rule and always fall back to `extraDeploy`, even though `nxs-universal-chart` `3.2.5` bundles the `nuc-victoria-metrics` (`1.0.5`) subchart (`condition: nuc-victoria-metrics.enabled`) with full native `vmServiceScrapes` support.
- Establishing `nuc-victoria-metrics` alongside `nuc-native-gateway` validates and extends the `internal/mapping/rules/subcharts/<subchart>/` architecture for subcharts whose resource items carry an explicit `name` field and render `spec` via plain `toYaml` (without `tpl`).

### Current Solution
- `manifest.NormalizeResource` strips redundant release-scoped `metadata.namespace` on top-level resource metadata, but `normalizeWorkloadTemplate` and `normalizeCronJob` do not strip a redundant release-scoped `namespace` from nested `spec.template.metadata` (or `CronJob.spec.jobTemplate.metadata`). As a result, any Job hook or workload carrying `spec.template.metadata.namespace: <release-namespace>` fails closed validation in `#PodTemplateMeta` and falls back to `extraDeploy` (or fails under `--strict`).
- `VMServiceScrape` has no CUE rule in `internal/mapping/rules/subcharts/` and no route in `ruleForResource`, so it always falls back to `extraDeploy` (and fails under `--strict`).
- `internal/mapping/rules/disable.cue` only knows how to disable `nuc-native-gateway` subchart entries from `--base-values`, not `nuc-victoria-metrics`.

### Business Problems
- Teams migrating Helm releases with Job hooks carrying redundant release-scoped pod-template `namespace` or with VictoriaMetrics `VMServiceScrape` CRDs get unnecessary `extraDeploy` blocks instead of native `hooks` and `nuc-victoria-metrics.vmServiceScrapes` values.

## What Changes

### Goals
- Normalize redundant release-scoped (or empty/`null`) `namespace` on nested workload template metadata (`spec.template.metadata` across `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet`, `Job`, `CronJob`, plus `CronJob.spec.jobTemplate.metadata`) when the owning workload itself is release-scoped, while preserving any non-matching `namespace` so unrepresentable differences still fail closed.
- Map `operator.victoriametrics.com/v1beta1` `VMServiceScrape` natively into `nuc-victoria-metrics.vmServiceScrapes.<key>` with `nuc-victoria-metrics.enabled: true`, preserving `name`, optional cross-namespace `namespace`, `labels`, `annotations`, non-default `apiVersion`, and verbatim `spec`.
- Support `--base-values` pruning and disablement for `nuc-victoria-metrics` (`enabled: false` when unused; per-entry `null` only for extraneous base entries across `nuc-victoria-metrics` collections when kept enabled).
- Add round-trip regression coverage (unit + end-to-end `convert` and `verify`, including `--strict`, `--base-values`, and negative fallback cases).

### Scope
- **Shared Workload Template Namespace Normalization (`internal/manifest/normalize.go`)**:
  - In `normalizeWorkloadTemplate` (used by `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet`, `Job` including Helm hooks, and `CronJob`) and `normalizeCronJob` (`spec.jobTemplate.metadata`), strip `metadata.namespace` when the parent workload is release-scoped (normalized top-level `metadata.namespace` is empty) and the template `namespace` is `nil`, `""`, or equal to `renderNamespace`.
  - Preserve non-matching `spec.template.metadata.namespace` (or any template `namespace` on a cross-namespace workload) so `#PodTemplateMeta` continues to reject unrepresentable differences and route them to `extraDeploy` (or error in `--strict`).
- **Native `VMServiceScrape` Mapping via `nuc-victoria-metrics` (`internal/mapping/`)**:
  - Create `internal/mapping/rules/subcharts/nuc_victoria_metrics/vmservicescrape.cue` (`package nuc_victoria_metrics`, importing `"helmorph.local/nxs"`) implementing `#MapVMServiceScrape` for `operator.victoriametrics.com/v1beta1` `VMServiceScrape`.
  - Emit required `entry.name: in.metadata.name`, optional `entry.namespace` for cross-namespace resources, optional `entry.apiVersion` only when overriding `base["nuc-victoria-metrics"].apiVersions.vmServiceScrape` (default `operator.victoriametrics.com/v1beta1`), `labels`/`annotations` with managed and matching `commonLabels`/`commonAnnotations` subtracted, and verbatim `spec` (without Helm `tpl` escaping because `nuc-victoria-metrics` renders `spec` via plain `toYaml`).
  - Route `operator.victoriametrics.com/v1beta1` `VMServiceScrape` in `internal/mapping/mapper.go` with `literalName: true`, `escapeSpecTpl: false`, and collision-safe entry keys when multiple `VMServiceScrape` resources share `metadata.name` across different namespaces.
  - Extend `internal/mapping/rules/disable.cue` (`#DisableBase`) with `nuc-victoria-metrics` collections (`vmAlerts`, `vmProbes`, `vmRules`, `vmScrapeConfigs`, `vmServiceScrapes`, `vmStaticScrapes`).
- **Tests & Documentation**:
  - Update existing unsupported-CRD `extraDeploy` fallback tests that currently use `VMServiceScrape` (`internal/mapping/mapper_test.go`, `internal/helmorph/convert_test.go`, `cmd/helmorph/main_test.go`) to use another unsupported CRD (such as `ServiceMonitor` or `PodMonitor`), while asserting `VMServiceScrape` maps natively in multi-resource round-trip tests.
  - Add unit and round-trip `convert`/`verify` tests for Job hook and workload template `namespace` normalization (both representable release-namespace and non-matching fallback/strict cases) and for `VMServiceScrape` (native, `--strict`, cross-namespace, duplicate names across namespaces, literal `{{ ... }}` in `spec`, `--base-values` pruning/disablement, and unrepresentable metadata fallback/strict cases).
  - Update `docs/reference/README.md` and `docs/explanation/README.md` to document `VMServiceScrape` (`nuc-victoria-metrics`) and workload template release-namespace normalization.

### Non-Goals
- **Container `terminationMessagePolicy` (explicitly out of scope for `nxs-universal-chart` `3.2.5`)**: `nxs-universal-chart` `3.2.5` (`nuc-common` `1.0.5` `templates/_pod.tpl` and `values.schema.json`) does not support `terminationMessagePolicy` on `containers` or `initContainers`. Unlike `imagePullPolicy: IfNotPresent` or `progressDeadlineSeconds: 600` (which NXS unconditionally emits), `terminationMessagePolicy` is not rendered by the chart at all; adding an ad-hoc Kubernetes API default strip for `terminationMessagePolicy: File` in `normalize.go` would be inconsistent with Helmorph's normalization policy and would still leave non-default values like `FallbackToLogsOnError` unrepresentable. Workloads with `terminationMessagePolicy` continue to fall back to `extraDeploy` (or fail under `--strict`) until the target chart supports the field.
- Native mapping for other `nuc-victoria-metrics` kinds (`VMAlert`, `VMProbe`, `VMRule`, `VMScrapeConfig`, `VMStaticScrape`) in this change.
- Generalized Kubernetes API server defaulting across arbitrary `core/v1` / `apps/v1` fields.

## Capabilities

### Modified Capabilities
- `native-deployment-conversion`: Normalize redundant release-scoped `namespace` in workload template metadata (so Job hooks and workloads map natively instead of falling back), add native `VMServiceScrape` mapping under `nuc-victoria-metrics.vmServiceScrapes` with `nuc-victoria-metrics.enabled: true` and `disable.cue` support, and update unsupported-CRD `extraDeploy` fallback scenarios to use CRDs without native mappings (e.g., `ServiceMonitor` / `PodMonitor`).
- `deployment-values-verification`: Share the redundant release-scoped workload template `namespace` normalization in `verify` and confirm `Chart.yaml` dependency condition handling for `nuc-victoria-metrics.enabled`.

## Impact

### Users and Business Processes
- Job hooks and workloads carrying a redundant release-scoped `spec.template.metadata.namespace` convert natively under `hooks` / workload sections and pass `--strict` conversion while preserving Helm hook annotations and failing closed on non-matching namespaces.
- `VMServiceScrape` resources convert natively under `nuc-victoria-metrics.vmServiceScrapes` with `nuc-victoria-metrics.enabled: true` and verify against the pinned `nxs-universal-chart` `3.2.5` chart.

### Systems and Components
- `internal/manifest/normalize.go`, `internal/manifest/normalize_test.go`: redundant release-namespace normalization in `normalizeWorkloadTemplate` and `normalizeCronJob`
- `internal/mapping/rules/subcharts/nuc_victoria_metrics/vmservicescrape.cue`: new subchart CUE package for `#MapVMServiceScrape`
- `internal/mapping/rules/disable.cue`: `nuc-victoria-metrics` base disablement and collection nullification
- `internal/mapping/mapper.go`, `internal/mapping/mapper_test.go`: `VMServiceScrape` rule routing and cross-namespace subchart key collision handling
- `internal/helmorph/convert_test.go`, `cmd/helmorph/main_test.go`, `docs/reference/README.md`, `docs/explanation/README.md`: regression tests and user documentation
