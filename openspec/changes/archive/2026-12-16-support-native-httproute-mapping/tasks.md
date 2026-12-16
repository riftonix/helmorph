# Tasks

## 1. Single-Fetch OCI Chart Caching (`internal/ocichart`)

- [x] 1.1 Update `internal/ocichart/loader.go` (and add `lock_unix.go` / `lock_other.go`) to keep a lock-free fast path on valid cached archives and deduplicate cold-cache/corrupt-cache fetches per normalized `cachePath` using a package-level in-process mutex plus cross-process advisory file lock (`<cachePath>.lock`) with a double-check cache read under lock and early `ctx.Err()` check. Configure transport-level dial/TLS/response-header timeouts and raise overall `http.Client.Timeout` so retries have room to succeed.
- [x] 1.2 Add a concurrency unit test in `internal/ocichart/loader_test.go` invoking `Load` in parallel from multiple goroutines with separate `*Loader` instances sharing a `CacheDir` against `httptest.NewTLSServer`, asserting exactly one registry pull (`pulls == 1`) and verifying existing cache-recovery and cancellation tests still pass.

## 2. Subchart Dependency Evaluation in Helm Rendering (`internal/helmorph`)

- [x] 2.1 Update `internal/helmorph/render.go` to shallow-clone the loaded `*chart.Chart` (including `Metadata.Dependencies` and child `Dependencies()` slices) and call `helm.sh/helm/v4/pkg/chart/v2/util.ProcessDependencies` before `common/util.ToRenderValues` and `engine.Render` so `Chart.yaml` subchart conditions (`condition: nuc-native-gateway.enabled`) are honored identically to `helm template` and safely under `t.Parallel()`.
- [x] 2.2 Add unit tests in `internal/helmorph/render_test.go` verifying that `nuc-native-gateway.httpRoutes` renders nothing when `nuc-native-gateway.enabled` is omitted or `false`, renders the `HTTPRoute` when `enabled: true`, and remains race-free under concurrent renders (`go test -race`).

## 3. Subchart CUE Package Layout & Native `HTTPRoute` Mapping (`internal/mapping`)

- [x] 3.1 Move shared `#CommonMetadata` from `internal/mapping/rules/workloads.cue` to `internal/mapping/rules/context.cue` and update `internal/mapping/mapper.go` (`loadRulesPackage`) to embed `rules` recursively (`//go:embed rules`) and load both `.` (`package nxs`) and `./subcharts/...` CUE packages into a package map without circular imports.
- [x] 3.2 Create `internal/mapping/rules/subcharts/nuc_native_gateway/httproute.cue` (`package nuc_native_gateway`, importing `"helmorph.local/nxs"`) implementing `#MapHTTPRoute` for `gateway.networking.k8s.io/v1` and `gateway.networking.k8s.io/v1beta1` with Option B `spec?: {...}` passthrough, literal `metadata.name` key (rejecting reserved `"__helm_docs_example__"`), cross-namespace `namespace` mapping, `apiVersion` override against `base.nuc-native-gateway.apiVersions.httpRoute`, and subtraction of managed labels plus matching `commonLabels`/`commonAnnotations`.
- [x] 3.3 Update `internal/mapping/mapper.go` to support subchart rules:
  - Route `HTTPRoute` (`gateway.networking.k8s.io/v1` and `v1beta1`) to `#MapHTTPRoute`.
  - Write subchart entries to `overlay[subchart][section][entryKey]` and set `overlay[subchart]["enabled"] = true`.
  - Escape `{{` and `}}` recursively inside `entry["spec"]` using `escapeHelmTemplates` (leaving `labels`/`annotations` unescaped).
  - Exclude literal-name subchart rules from `useUnprefixed` (`releasePrefix: "-"`) detection.
  - Make `mergeOverlay` recursive so subchart entries merge cleanly with `#DisableBase` output.
- [x] 3.4 Extend `internal/mapping/rules/disable.cue` (`#DisableBase`) with `mappedSubchartKeys` to handle `nuc-native-gateway` in `--base-values`: emit `nuc-native-gateway.enabled: false` when no target resources use the subchart, or emit `null` only for extraneous base entries across `nuc-native-gateway` collections when the subchart stays enabled.

## 4. Tests, Fixtures, and Documentation

- [x] 4.1 Update existing `extraDeploy` fallback tests that previously used `HTTPRoute` as an unsupported CRD (`internal/mapping/mapper_test.go`, `internal/helmorph/convert_test.go`, `cmd/helmorph/main_test.go`) to use another unsupported CRD (such as `VMServiceScrape`), while keeping `HTTPRoute` verified natively in multi-resource round-trip tests.
- [x] 4.2 Add unit and end-to-end tests in `internal/mapping/mapper_test.go` and `internal/helmorph/convert_test.go` covering:
  - Full `HTTPRoute` spec options (`parentRefs`, `hostnames`, `rules` with `matches`, `filters`, `backendRefs`, `timeouts`, `sessionPersistence`, `retry`) in `--strict` mode.
  - Literal `{{ ... }}` inside `spec` (escaped for `tpl`) and inside `annotations` (unescaped).
  - `gateway.networking.k8s.io/v1beta1`, cross-namespace `HTTPRoute`, bare `HTTPRoute` (`{}` without `disabled`), reserved `__helm_docs_example__` fallback, and coexistence with prefixed `Deployment` without emitting `releasePrefix: "-"`.
  - `--base-values` scenarios: `nuc-native-gateway.enabled: true` pruned when already enabled in base, extraneous base route nullified, entire base subchart disabled with `enabled: false` (no per-route `null`s), and `commonLabels`/`commonAnnotations` subtraction.
- [x] 4.3 Run `go test -race ./...`, `go vet ./...`, and update `docs/` to document native `HTTPRoute` (`nuc-native-gateway`) support.

## Workflow follow-up

- Archive the change with `openspec archive support-native-httproute-mapping` after implementation and review are complete.
