# Support Native HTTPRoute Mapping via `nuc-native-gateway` Subchart

## Why

### Initial Requirements and Drivers
- `nxs-universal-chart` `3.2.5` bundles the `nuc-native-gateway` (`1.0.7`) subchart for Kubernetes Gateway API resources, including `HTTPRoute` (`gateway.networking.k8s.io/v1` and `v1beta1`), enabled via `nuc-native-gateway.enabled: true` in `Chart.yaml`.
- Real Kubernetes releases migrating to `nxs-universal-chart` `3.2.5` increasingly use Gateway API `HTTPRoute` resources with full routing specs (`parentRefs`, `hostnames`, `rules`, `matches`, `filters`, `backendRefs`, `timeouts`, `sessionPersistence`, `retry`, etc.) and expect `helmorph convert` to map them natively instead of dumping full manifests into `extraDeploy`.
- `nxs-universal-chart` `3.2.5` includes 23 optional `nuc-*` subcharts; establishing a clean, CUE-idiomatic subchart rule layout (`internal/mapping/rules/subcharts/<subchart>/`) now avoids cluttering the flat core `rules/` directory as additional subcharts are adopted.
- Chart-dependent rendering (`helmorph convert`, `helmorph verify`, and parallel `go test ./...` runs) currently triggers redundant concurrent OCI downloads on a cold cache because `ocichart.Loader` does not deduplicate in-flight pulls across goroutines or processes.

### Current Solution
- `HTTPRoute` has no CUE rule and always falls back to `extraDeploy` (and fails under `--strict`).
- `internal/mapping/mapper.go` only supports flat 2-level `overlay[section][entryKey]` placement, performs shallow 1-level `mergeOverlay`, and assumes every native rule uses `releasePrefix` naming.
- `internal/mapping/rules/disable.cue` only disables top-level chart sections and does not handle `nuc-native-gateway.enabled: false` or per-entry `null` suppression for subchart collections.
- `internal/helmorph/render.go` calls `util.ToRenderValues` + `engine.Render` without running Helm's `v2/util.ProcessDependencies`, so `Chart.yaml` subchart conditions (`condition: nuc-native-gateway.enabled`) are not evaluated during rendering or verification.
- `internal/ocichart/loader.go` allows every concurrent caller on a cold cache to pull the same chart archive simultaneously against the OCI registry, causing transient 30s timeouts under parallel test bursts.

### Business Problems
- Teams migrating Gateway API workloads must manually rewrite `extraDeploy` `HTTPRoute` blocks into `nuc-native-gateway.httpRoutes` values.
- Without `ProcessDependencies`, `helmorph verify` and `helmorph convert` disagree with real `helm template` / `helm upgrade` whenever a subchart's `enabled` toggle is `false`.
- Cold-cache parallel test runs (`go test ./...`) intermittently flake on registry timeouts due to 20+ simultaneous OCI pulls.

## What Changes

### Goals
- Map Kubernetes `HTTPRoute` (`gateway.networking.k8s.io/v1` and `gateway.networking.k8s.io/v1beta1`) natively into `nuc-native-gateway.httpRoutes.<name>` with `nuc-native-gateway.enabled: true` and full passthrough support for all Gateway API `spec` options.
- Introduce a scalable CUE subchart package layout `internal/mapping/rules/subcharts/<subchart>/` (starting with `internal/mapping/rules/subcharts/nuc_native_gateway/httproute.cue`) that imports shared core definitions from `helmorph.local/nxs` without circular imports.
- Evaluate `Chart.yaml` subchart dependency conditions in `internal/helmorph/render.go` using Helm v4 `v2/util.ProcessDependencies` on a cloned `*chart.Chart` so rendering and verification match `helm template`.
- Support nested subchart overlays, recursive overlay merging, literal-name subchart keys (excluded from `releasePrefix: "-"` detection), `tpl` escaping for `HTTPRoute.spec`, and clean `--base-values` disablement (`enabled: false` when unused; `null` only for extraneous base entries when enabled).
- Deduplicate concurrent OCI chart fetches per cache path in `internal/ocichart/loader.go` (in-process + cross-process file lock) and move HTTP timeouts to the transport layer so cold-cache parallel runs fetch the chart once.

### Scope
- **Subchart Dependency Rendering (`internal/helmorph/render.go`)**:
  - Clone `*chart.Chart` before rendering and run `v2/util.ProcessDependencies` so `Chart.yaml` conditions (including `nuc-native-gateway.enabled`) are respected identically to `helm template` and safe under `t.Parallel()`.
- **Subchart CUE Package Layout & `HTTPRoute` Rule (`internal/mapping/`)**:
  - Create `internal/mapping/rules/subcharts/nuc_native_gateway/httproute.cue` (`package nuc_native_gateway`, importing `"helmorph.local/nxs"`) implementing `#MapHTTPRoute` with `close({...})` top-level validation and open `spec?: {...}` passthrough.
  - Update `loadRulesPackage()` in `internal/mapping/mapper.go` to embed `rules/` recursively and load `.` plus `./subcharts/...` CUE packages.
  - Handle literal `metadata.name` keys (rejecting reserved `"__helm_docs_example__"`), cross-namespace `entry.namespace`, `apiVersion` override against `base.nuc-native-gateway.apiVersions.httpRoute`, `commonLabels`/`commonAnnotations` subtraction, recursive `{{`/`}}` escaping inside `spec`, 3-level nested overlay placement, exclusion from `useUnprefixed` detection, and recursive `mergeOverlay`.
  - Extend `internal/mapping/rules/disable.cue` to disable extraneous `nuc-native-gateway` base resources (`enabled: false` when no target resources use the subchart; per-entry `null` only for extraneous base entries when the subchart remains enabled).
- **Single-Fetch OCI Chart Caching (`internal/ocichart/loader.go`, `loader_test.go`)**:
  - Add fast-path cache read followed by per-`cachePath` in-process lock + cross-process `flock` (`<cachePath>.lock`) + double-check cache read so concurrent goroutines and parallel `go test` processes perform a single OCI pull on a cold cache.
  - Configure transport-level dial/TLS/header timeouts and a larger overall client timeout so retries have room to succeed.
- **Tests & Documentation**:
  - Replace `HTTPRoute` with another unsupported CRD (e.g., `VMServiceScrape`) in existing `extraDeploy` fallback tests (`mapper_test.go`, `convert_test.go`, `main_test.go`).
  - Add unit and end-to-end tests covering full `HTTPRoute` options, `v1beta1`, cross-namespace, `{{ }}` escaping in `spec`, bare `HTTPRoute`, `--base-values` enable/disable/prune scenarios, and concurrent `ocichart.Loader` deduplication.
  - Update user docs (`docs/`) to list `HTTPRoute` under natively mapped resources.

### Non-Goals
- Native mapping for other `nuc-native-gateway` kinds (`Gateway`, `GRPCRoute`, `TLSRoute`, `ReferenceGrant`, `BackendTLSPolicy`, `GatewayClass`, `ListenerSet`) or other `nuc-*` subcharts in this change (though the `rules/subcharts/<subchart>/` architecture directly supports adding them next).
- Strict OpenAPI/Gateway-API field enumeration inside CUE for `HTTPRoute.spec` (the subchart passes `spec` through verbatim as `freeFormObject`).
- Committing chart `.tgz` archives into git.

## Capabilities

### Modified Capabilities
- `native-deployment-conversion`: Add native `HTTPRoute` mapping under `nuc-native-gateway.httpRoutes` with `nuc-native-gateway.enabled: true`, subchart-aware CUE package structure, subchart `disable.cue` handling, and update `extraDeploy` fallback scenarios to reference unsupported CRDs such as `VMServiceScrape`.
- `deployment-values-verification`: Evaluate `Chart.yaml` subchart dependency conditions (`ProcessDependencies`) during rendering so `verify` matches `helm template` for enabled/disabled subcharts such as `nuc-native-gateway`.
- `oci-chart-resolution`: Deduplicate concurrent cold-cache fetches across goroutines and processes per cache entry so parallel invocations and `go test ./...` perform a single registry pull.

## Impact

### Users and Business Processes
- `HTTPRoute` resources in `helm get all` dumps or plain YAML manifests now convert natively into `nuc-native-gateway.httpRoutes` and pass `--strict` conversion without falling back to `extraDeploy`.
- `helmorph verify` and `helmorph convert` accurately honor `nuc-native-gateway.enabled` (and any other `Chart.yaml` subchart `condition:`).
- Parallel `go test ./...` runs and concurrent CLI invocations no longer flood `registry.nixys.ru` on a cold cache.

### Systems and Components
- `internal/helmorph/render.go`: chart shallow-clone + `v2/util.ProcessDependencies`
- `internal/mapping/rules/context.cue`, `workloads.cue`, `disable.cue`: shared `#CommonMetadata` placement and `nuc-native-gateway` base disablement
- `internal/mapping/rules/subcharts/nuc_native_gateway/httproute.cue`: new subchart CUE package for `#MapHTTPRoute`
- `internal/mapping/mapper.go`: multi-package CUE loader, subchart overlay placement, `spec` template escaping, `useUnprefixed` exclusion, recursive `mergeOverlay`
- `internal/ocichart/loader.go` (+ platform lock helper): in-process + cross-process fetch deduplication and transport timeouts
- `internal/mapping/mapper_test.go`, `internal/helmorph/convert_test.go`, `internal/ocichart/loader_test.go`, `cmd/helmorph/main_test.go`, `docs/`
