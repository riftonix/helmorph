# Support Native HTTPRoute Mapping via `nuc-native-gateway` Subchart — Design

## Glossary and References

### Glossary
- **Subchart rule package**: A CUE package located under `internal/mapping/rules/subcharts/<subchart>/` (for example `rules/subcharts/nuc_native_gateway/`) that imports shared types and helpers from `helmorph.local/nxs` and maps resources rendered by an optional `nxs-universal-chart` `nuc-*` subchart.
- **Passthrough `spec` mapping (Option B)**: Validating top-level resource fields with CUE `close({...})` while accepting `spec?: {...}` verbatim, matching `nuc-native-gateway`'s `freeFormObject` schema and existing core rules (`#MapPV`, `#MapNetworkPolicy`).
- **Chart dependency condition evaluation**: Running Helm v4 `v2/util.ProcessDependencies` against the loaded chart's `Chart.yaml` so subcharts guarded by `condition:` (such as `nuc-native-gateway.enabled`) are enabled or disabled identically to `helm template`.

### References
- [Proposal](proposal.md)
- [Native Deployment Conversion Delta Spec](specs/native-deployment-conversion/spec.md)
- [Deployment Values Verification Delta Spec](specs/deployment-values-verification/spec.md)
- [OCI Chart Resolution Delta Spec](specs/oci-chart-resolution/spec.md)
- Pinned chart: `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5`:
  - `Chart.yaml` (`condition: nuc-native-gateway.enabled`, `name: nuc-native-gateway`, `version: 1.0.7`)
  - `values.yaml` (`nuc-native-gateway.enabled: false`)
  - `charts/nuc-native-gateway/templates/{_helpers.tpl,httproute.yaml}`
  - `charts/nuc-native-gateway/values.yaml` and `values.schema.json`

## Context

### Verified `nuc-native-gateway` `1.0.7` Chart Behavior
Inspected directly from the pinned `nxs-universal-chart` `3.2.5` archive:
- **Enablement**: Controlled solely by `Chart.yaml` dependency `condition: nuc-native-gateway.enabled` (default `false` in root `values.yaml`). `templates/httproute.yaml` does **not** check `.Values.enabled` internally.
- **Naming**: `metadata.name` is literally the map key under `nuc-native-gateway.httpRoutes` (no `releasePrefix` or `helpers.app.fullname`). Reserved key `"__helm_docs_example__"` is skipped by `_helpers.tpl`.
- **Namespace**: `metadata.namespace: {{ default $root.Release.Namespace $item.namespace }}`. Cross-namespace `HTTPRoute` resources are natively supported via `entry.namespace`.
- **API Version**: Defaults to `nuc-native-gateway.apiVersions.httpRoute` (`gateway.networking.k8s.io/v1`), overridable per resource via `entry.apiVersion`.
- **Labels & Annotations**:
  - `nuc-native-gateway.labels` emits 4 labels (`app.kubernetes.io/name`, `app.kubernetes.io/instance`, `app.kubernetes.io/managed-by`, `helm.sh/chart`), all already included in `#NXSManagedLabels` and `manifest.NormalizeResource`.
  - Merges `commonLabels` / `commonAnnotations` beneath per-item `labels` / `annotations` and renders both via plain `toYaml` (no `tpl`).
- **Spec Rendering**:
  - `spec` is validated in `values.schema.json` as `freeFormObject` (`type: object`, `additionalProperties: true`) and rendered via `tpl (toYaml .) $root | nindent 2`.
  - Therefore **all** Gateway API `HTTPRouteSpec` fields are supported natively, and literal `{{` / `}}` delimiters inside `spec` strings MUST be escaped so Helm `tpl` preserves them verbatim.
- **Empty & Disabled Entries**:
  - `values.schema.json` sets `additionalProperties: false` on `resourceItem` (allowed keys: `namespace`, `labels`, `annotations`, `apiVersion`, `spec`, `status`). `disabled: false` / `disabled: true` are invalid.
  - `_helpers.tpl` checks `kindIs "map" $item`, so an empty `{}` map renders normally as a bare `HTTPRoute`.
  - Suppressing an individual inherited entry requires setting it to `null` (`anyOf: [resourceItem, null]`); suppressing the entire subchart requires `nuc-native-gateway.enabled: false`.

### Technical Constraints
- `internal/helmorph` MUST remain free of `cuelang.org/go` imports and hardcoded NXS chart keys.
- `renderMap` MUST remain safe for concurrent `t.Parallel()` tests (must not mutate the shared `*chart.Chart` returned by `ocichart.Loader`).
- CUE files in `internal/mapping/rules/` and `internal/mapping/rules/subcharts/<subchart>/` MUST remain valid for standard `cue vet` and IDE LSP tooling (no virtual path flattening hacks).

## Mapping Examples

### Example 1: Full-Featured `HTTPRoute` (Standard `v1` with Filters, Timeouts, and Template Delimiters)

**Input manifest (`--release-name prototype --namespace prod`):**
```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: payments-api
  namespace: prod
  labels:
    app.kubernetes.io/managed-by: Helm
    team: payments
  annotations:
    example.com/owner: billing
spec:
  parentRefs:
    - name: main-gateway
      namespace: gateway-system
      sectionName: https
  hostnames:
    - api.example.com
  rules:
    - name: v1-payments
      matches:
        - path:
            type: PathPrefix
            value: /v1/payments
          headers:
            - type: Exact
              name: X-Env
              value: prod
          queryParams:
            - type: Exact
              name: mode
              value: live
          method: POST
      filters:
        - type: RequestHeaderModifier
          requestHeaderModifier:
            set:
              - name: X-Expr
                value: "{{ raw }}"
        - type: URLRewrite
          urlRewrite:
            path:
              type: ReplacePrefixMatch
              replacePrefixMatch: /payments
      backendRefs:
        - name: payments-svc
          port: 8080
          weight: 90
        - name: payments-canary
          port: 8080
          weight: 10
      timeouts:
        request: 10s
        backendRequest: 5s
      retry:
        attempts: 3
        backoff: 200ms
```

**Generated overlay (`values.yaml`):**
```yaml
nuc-native-gateway:
  enabled: true
  httpRoutes:
    payments-api:
      labels:
        team: payments
      annotations:
        example.com/owner: billing
      spec:
        parentRefs:
          - name: main-gateway
            namespace: gateway-system
            sectionName: https
        hostnames:
          - api.example.com
        rules:
          - name: v1-payments
            matches:
              - path:
                  type: PathPrefix
                  value: /v1/payments
                headers:
                  - type: Exact
                    name: X-Env
                    value: prod
                queryParams:
                  - type: Exact
                    name: mode
                    value: live
                method: POST
            filters:
              - type: RequestHeaderModifier
                requestHeaderModifier:
                  set:
                    - name: X-Expr
                      value: '{{ "{{" }} raw {{ "}}" }}'
              - type: URLRewrite
                urlRewrite:
                  path:
                    type: ReplacePrefixMatch
                    replacePrefixMatch: /payments
            backendRefs:
              - name: payments-svc
                port: 8080
                weight: 90
              - name: payments-canary
                port: 8080
                weight: 10
            timeouts:
              request: 10s
              backendRequest: 5s
            retry:
              attempts: 3
              backoff: 200ms
```

### Example 2: Cross-Namespace + `v1beta1` + Bare `HTTPRoute`

**Input (`--release-name prototype --namespace prod`):**
```yaml
apiVersion: gateway.networking.k8s.io/v1beta1
kind: HTTPRoute
metadata:
  name: legacy-route
  namespace: edge-gateway
spec:
  hostnames:
    - legacy.example.com
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: bare-route
  namespace: prod
```

**Generated overlay (`values.yaml`):**
```yaml
nuc-native-gateway:
  enabled: true
  httpRoutes:
    bare-route: {}
    legacy-route:
      apiVersion: gateway.networking.k8s.io/v1beta1
      namespace: edge-gateway
      spec:
        hostnames:
          - legacy.example.com
```

### Example 3: `--base-values` Interaction (Zero Unnecessary `null`s)

**Case A — Base enables `nuc-native-gateway` with `route-a` and `route-b`; input has only `route-a` (identical to base):**
```yaml
# Base values:
nuc-native-gateway:
  enabled: true
  httpRoutes:
    route-a:
      spec:
        hostnames: [a.example.com]
    route-b:
      spec:
        hostnames: [b.example.com]

# Generated overlay (enabled: true and route-a are pruned; only extraneous route-b is nullified):
nuc-native-gateway:
  httpRoutes:
    route-b: null
```

**Case B — Base enables `nuc-native-gateway` with `route-a` and `route-b`; input contains only a `Deployment` (no `HTTPRoute`):**
```yaml
# Generated overlay (entire subchart disabled cleanly without per-route nulls):
deployments:
  web:
    ...
nuc-native-gateway:
  enabled: false
```

## Architecture and Component Design

### 1. CUE Subchart Package Layout (`internal/mapping/rules/`)

Adopt Option 3B (one CUE package per subchart, mirroring `charts/nuc-*/templates/*.yaml`):

```text
internal/mapping/rules/
├── config.cue
├── context.cue                         # package nxs (+ shared #CommonMetadata moved from workloads.cue)
├── disable.cue                         # package nxs (#DisableBase + subchart disablement)
├── extradeploy.cue
├── networking.cue
├── observability.cue
├── pod.cue
├── rbac.cue
├── storage.cue
├── workloads.cue
└── subcharts/
    └── nuc_native_gateway/
        └── httproute.cue               # package nuc_native_gateway (imports "helmorph.local/nxs")
```

- **No circular imports**: `package nxs` (`helmorph.local/nxs`) never imports `subcharts/*`; each subchart package imports `"helmorph.local/nxs"` to reuse `nxs.#Context`, `nxs.#CommonMetadata`, `nxs.#StripManagedLabels`, and `nxs.#OptMap`.
- **CUE loader in `internal/mapping/mapper.go`**:
  - Replace `//go:embed rules/*.cue` with `//go:embed rules` and walk `embeddedRules` with `fs.WalkDir` to populate the virtual module overlay (`/nxs-rules/...`).
  - Load all CUE package instances with `load.Instances([]string{".", "./subcharts/..."}, ...)`, building a map keyed by relative package path (e.g., `""` -> root `nxs`, `"subcharts/nuc_native_gateway"` -> `nuc_native_gateway`).
  - `ruleSpec` struct describes each rule's package key, definition name, optional `subchart` (`"nuc-native-gateway"`), `section` (`"httpRoutes"`), and `literalName` flag (`true` for `nuc-native-gateway`, excluding it from `useUnprefixed` prefix detection).

### 2. `#MapHTTPRoute` CUE Rule (`rules/subcharts/nuc_native_gateway/httproute.cue`)

```cue
package nuc_native_gateway

import "helmorph.local/nxs"

#MapHTTPRoute: {
	ctx: nxs.#Context
	in: close({
		apiVersion: "gateway.networking.k8s.io/v1" | "gateway.networking.k8s.io/v1beta1"
		kind:       "HTTPRoute"
		metadata:   nxs.#CommonMetadata & {
			name: !="__helm_docs_example__"
		}
		spec?: {...}
	})

	subchart: "nuc-native-gateway"
	section:  "httpRoutes"
	key:      in.metadata.name

	let _gw = (nxs.#OptMap & {#obj: ctx.base, #k: "nuc-native-gateway"}).val
	let _apiVersions = (nxs.#OptMap & {#obj: _gw, #k: "apiVersions"}).val
	let _defaultAPIVersion = [
		for k, v in _apiVersions if k == "httpRoute" && v != null && v != "" {v},
		"gateway.networking.k8s.io/v1",
	][0]

	let _commonLabels = (nxs.#OptMap & {#obj: _gw, #k: "commonLabels"}).val
	let _commonAnnotations = (nxs.#OptMap & {#obj: _gw, #k: "commonAnnotations"}).val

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

- **Go-side `tpl` escaping**: Before placing `entry` into `overlay["nuc-native-gateway"]["httpRoutes"][key]`, if `entry["spec"]` is present, pass `entry["spec"]` through `escapeHelmTemplates` (reused from `extradeploy.go`). `labels` and `annotations` are NOT escaped because `nuc-native-gateway` renders them with plain `toYaml`.
- **Nested overlay placement & recursive `mergeOverlay`**:
  - When a rule returns non-empty `subchart` (`"nuc-native-gateway"`), ensure `overlay[subchart]` is a map, set `overlay[subchart]["enabled"] = true`, and store `entry` under `overlay[subchart][section][entryKey]`.
  - Track mapped keys per subchart section (e.g., `mappedSubchartKeys["nuc-native-gateway"]["httpRoutes"][entryKey] = true`) for `#DisableBase`.
  - Upgrade `mergeOverlay(dst, src)` in `mapper.go` to merge nested `map[string]any` recursively so `disable.cue` output (`nuc-native-gateway.httpRoutes.<old>: null`) merges cleanly with newly mapped entries (`nuc-native-gateway.httpRoutes.<new>: {...}`).

### 3. Base Disablement for `nuc-native-gateway` (`internal/mapping/rules/disable.cue`)

Add `mappedSubchartKeys: [string]: [string]: [string]: bool` (default `{}`) to `#DisableBase` and define `#nucNativeGatewayCollections`:
```cue
#nucNativeGatewayCollections: [
	"backendTLSPolicies",
	"gatewayClasses",
	"gateways",
	"grpcRoutes",
	"httpRoutes",
	"listenerSets",
	"referenceGrants",
	"tlsRoutes",
]
```
When `base["nuc-native-gateway"]` is a map with `enabled == true`:
- Let `_hasMappedAny` be true iff `mappedSubchartKeys["nuc-native-gateway"]` contains at least one mapped key across any collection.
- If `!_hasMappedAny`: emit `"nuc-native-gateway": enabled: false` (no per-entry `null`s).
- If `_hasMappedAny`: for each collection `col` in `#nucNativeGatewayCollections` present in `base["nuc-native-gateway"]`, for each non-null entry `k` (`k != "__helm_docs_example__"`) not present in `mappedSubchartKeys["nuc-native-gateway"][col]`, emit `"nuc-native-gateway": "\(col)": "\(k)": null`.

### 4. Helm Dependency Condition Evaluation (`internal/helmorph/render.go`)

In `renderMap(loaded *chart.Chart, values map[string]any, releaseName, namespace string)`:
1. Shallow-clone `loaded` (including cloning its `Metadata.Dependencies` slice and `Dependencies()` slice recursively) so concurrent `t.Parallel()` callers never race on `loaded`.
2. Call `v2util.ProcessDependencies(cloned, common.Values(values))` (from `helm.sh/helm/v4/pkg/chart/v2/util`) before `commonutil.ToRenderValues(cloned, values, options, fixedCapabilities())` and `engine.Render(cloned, renderValues)`.
3. Because `ProcessDependencies` inspects `Chart.yaml` inside `cloned`, `nuc-native-gateway.enabled: false` (default in root `values.yaml`, or overridden in overlay) disables the subchart identically to `helm template`, while `nuc-native-gateway.enabled: true` enables it and validates `nuc-native-gateway/values.schema.json`.
4. Note: `base` + `overlay` values passed to `renderMap` already represent the merged user values; `ProcessDependencies` coalesces with root chart defaults when checking `condition:` paths (verify with unit tests covering `enabled` omitted, `false`, and `true`).

### 5. Single-Fetch OCI Chart Caching (`internal/ocichart/loader.go`)

Eliminate concurrent duplicate registry pulls on a cold cache without bundling `.tgz` binaries:
1. **Fast path (lock-free)**: Read `cachePath` and run `l.validate(archive, ref)`. Return immediately on valid hit.
2. **Slow path (cache miss / corrupt cache)**:
   - Check `ctx.Err()` before acquiring locks so already-canceled contexts return `context.Canceled` immediately.
   - Acquire a package-level per-`cachePath` mutex (`sync.Mutex` stored in a `sync.Map` keyed by `filepath.Clean(cachePath)`). This deduplicates across all goroutines in the same process even when each caller creates a fresh `ocichart.DefaultLoader()`.
   - Ensure `cacheDir` exists (`os.MkdirAll`), then acquire an OS-level exclusive advisory file lock (`<cachePath>.lock`) via `golang.org/x/sys/unix.Flock` (in `lock_unix.go`, with a no-op stub in `lock_other.go` for non-Unix targets). This deduplicates across parallel OS processes (such as `go test ./...` running `cmd/helmorph`, `internal/cli`, and `internal/helmorph` concurrently).
   - **Double-check cache under lock**: re-read `cachePath` and run `l.validate(archive, ref)`. If valid (populated by another goroutine/process while waiting), release locks and return without touching the network.
   - Otherwise execute `l.pull(ctx, ref)`, `l.validate(archive, ref)`, and atomic `renameio.WriteFile(cachePath, archive, 0o600)`.
3. **HTTP transport timeouts in `DefaultLoader()`**:
   - Clone `http.DefaultTransport.(*http.Transport)` with explicit `DialContext` timeout (`15s`), `TLSHandshakeTimeout` (`15s`), and `ResponseHeaderTimeout` (`30s`), wrapped by `retry.NewTransport(...)`.
   - Increase `http.Client.Timeout` from `30s` to `90s` so transient retries and downloading the 1.2 MB archive are not prematurely cut off.

## Verification Strategy
- `go test ./internal/ocichart/...` — includes new concurrency test proving N parallel goroutines across distinct `*Loader` instances sharing one `CacheDir` trigger exactly 1 registry pull.
- `go test ./internal/mapping/...` — offline CUE tests for `#MapHTTPRoute` (all spec fields, `v1beta1`, cross-namespace, reserved key fallback, `commonLabels`/`commonAnnotations`, `tpl` escaping in `spec`, unprefixed coexistence with `Deployment`, base disablement with `enabled: false` vs per-route `null`).
- `go test ./internal/helmorph/...` — round-trip rendering against real `nxs-universal-chart:3.2.5` + `nuc-native-gateway:1.0.7` verifying `ProcessDependencies` (`enabled: false` renders nothing; `enabled: true` renders matching `HTTPRoute`), `Strict: true` conversion, `pruneOverlay` with `--base-values`, and `VerifyValues`.
- `go test ./...` and `go vet ./...` — full suite including updated `extraDeploy` fallback tests using `VMServiceScrape` in `internal/mapping`, `internal/helmorph`, and `cmd/helmorph`.
