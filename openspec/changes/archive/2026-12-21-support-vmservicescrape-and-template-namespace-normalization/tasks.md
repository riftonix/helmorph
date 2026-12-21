# Tasks

## 1. Shared Workload Template Namespace Normalization (`internal/manifest`)

- [x] 1.1 Update `internal/manifest/normalize.go` to add `normalizeRedundantNamespace` and call it in `normalizeWorkloadTemplate` (for `Deployment`, `StatefulSet`, `DaemonSet`, `ReplicaSet`, `Job` including Helm hooks, and `CronJob`) and in `normalizeCronJob` (for `spec.jobTemplate.metadata`) only when the parent workload is release-scoped (post-normalization top-level `metadata.namespace` is empty) and the template `namespace` is `nil`, `""`, or equal to `renderNamespace`. Preserve non-matching template namespaces and cross-namespace parents.
- [x] 1.2 Add unit tests in `internal/manifest/normalize_test.go` covering release-scoped, empty, and `null` `spec.template.metadata.namespace` removal across Job hooks, Deployments, and CronJobs (including `jobTemplate.metadata.namespace`), and preservation of non-matching template namespaces and cross-namespace parent workloads.

## 2. Native `VMServiceScrape` Mapping & Base Disablement (`internal/mapping`)

- [x] 2.1 Create `internal/mapping/rules/subcharts/nuc_victoria_metrics/vmservicescrape.cue` (`package nuc_victoria_metrics`, importing `"helmorph.local/nxs"`) implementing `#MapVMServiceScrape` for `operator.victoriametrics.com/v1beta1` `VMServiceScrape` with required `entry.name: in.metadata.name`, optional cross-namespace `namespace`, optional `apiVersion` override against `base["nuc-victoria-metrics"].apiVersions.vmServiceScrape`, managed and `commonLabels`/`commonAnnotations` subtraction, and verbatim `spec?: {...}` passthrough.
- [x] 2.2 Update `internal/mapping/mapper.go` to route `operator.victoriametrics.com/v1beta1` `VMServiceScrape` to `#MapVMServiceScrape` (`literalName: true`, `escapeSpecTpl: false`) and add deterministic key disambiguation when multiple `VMServiceScrape` resources share `metadata.name` across different namespaces.
- [x] 2.3 Extend `internal/mapping/rules/disable.cue` (`#DisableBase`) with `#nucVictoriaMetricsCollections` (`vmAlerts`, `vmProbes`, `vmRules`, `vmScrapeConfigs`, `vmServiceScrapes`, `vmStaticScrapes`) so unused base `nuc-victoria-metrics` sets `enabled: false` and extraneous base entries are nullified when the subchart stays enabled.

## 3. Regression Tests & Documentation

- [x] 3.1 Update existing unsupported-CRD `extraDeploy` fallback tests that previously used `VMServiceScrape` (`internal/mapping/mapper_test.go`, `internal/helmorph/convert_test.go`, `cmd/helmorph/main_test.go`) to use another unsupported CRD (e.g., `ServiceMonitor` / `PodMonitor`), while asserting `VMServiceScrape` maps natively under `nuc-victoria-metrics.vmServiceScrapes` in multi-resource round-trip tests.
- [x] 3.2 Add unit tests in `internal/mapping/mapper_test.go` covering:
  - Job hook with redundant release-scoped `spec.template.metadata.namespace` mapping natively to `hooks.<key>` (preserving `helm.sh/hook*` annotations) and non-matching template namespace falling back / failing in strict mode.
  - `VMServiceScrape` mapping (release-scoped, cross-namespace, duplicate names across namespaces, unescaped `{{ ... }}` in `spec`, `commonLabels`/`commonAnnotations`, `apiVersions.vmServiceScrape` override, no `releasePrefix: "-"`, unrepresentable metadata fallback/strict error, and `disable.cue` `enabled: false` vs per-entry `null`).
  - Regression assertion confirming container `terminationMessagePolicy` remains out of scope (falls back to `extraDeploy` / fails in `--strict`).
- [x] 3.3 Add end-to-end round-trip `Convert` + `VerifyValues` tests in `internal/helmorph/convert_test.go` covering:
  - Job hook with `spec.template.metadata.namespace` (both release-namespace in strict mode and non-matching namespace fallback/strict error), plus a Deployment with redundant `spec.template.metadata.namespace`.
  - `VMServiceScrape` native conversion and verification in strict mode (full scrape spec, literal `{{ ... }}` in `spec`, cross-namespace and colliding names, bare `VMServiceScrape`, `--base-values` pruning and disablement, and unrepresentable metadata fallback/strict error).
- [x] 3.4 Update `docs/reference/README.md` and `docs/explanation/README.md` to document native `VMServiceScrape` (`nuc-victoria-metrics`) support and workload template release-namespace normalization.
- [x] 3.5 Run `go test -race ./...` and `go vet ./...` and confirm all tests pass.

## Workflow follow-up

- Archive the change with `openspec archive support-vmservicescrape-and-template-namespace-normalization` after implementation and review are complete.
