# Support Base Values and Migrate NXS Logic to CUE Design

## Glossary and References

### Glossary
- **Base values (`--base-values`)**: One or more user-supplied YAML files merged left-to-right beneath the overlay values.
- **Overlay values**: The YAML output emitted by `helmorph convert` (or passed via `--values` to `helmorph verify`) applied last on top of all `--base-values`.
- **Effective NXS naming prefix**: The prefix prepended to resource keys by NXS `helpers.app.fullname` given `--release-name` and the merged base values (`releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`).

### References
- [Proposal](proposal.md)
- [Native Deployment Conversion Delta Spec](specs/native-deployment-conversion/spec.md)
- [Deployment Values Verification Delta Spec](specs/deployment-values-verification/spec.md)
- `cmd/helmorph/main.go`, `internal/helmorph/convert.go`, `internal/helmorph/verify.go`, `internal/helmorph/render.go`, `internal/helmorph/mapping.go`, `internal/helmorph/rules/deployment.cue`
- `nxs-universal-chart` `3.2.5`: `templates/_compat.tpl` (`helpers.app.name`, `helpers.app.fullname`, `helpers.resources.isEnabled`, `helpers.workloads.containerImage`) and `values.schema.json`

## Context

### Problem Context
See `proposal.md` for motivation and breaking-change background.

### Existing Technical Constraints
- `helmorph` targets a single pinned chart version (`nxs-universal-chart` `3.2.5`, verified by SHA-256 in `internal/ocichart/loader.go`). Multi-version rule catalogs are explicitly out of scope.
- `internal/helmorph/mapping.go` currently embeds one file (`rules/deployment.cue`), compiles it with `cuecontext.New().CompileString(...)`, and wraps the decoded map in Go with hardcoded `"releasePrefix": "-"` and `"deployments": {input.GetName(): local}`.
- `internal/helmorph/render.go` uses `helm.sh/helm/v4/pkg/chart/common/util.ToRenderValues` and `engine.Render`. `ToRenderValues` coalesces user values with chart defaults and validates against `values.schema.json`.
- In Helm v4, `pkg/cli/values/loader.MergeMaps` is an internal package, and `pkg/chart/common/util.CoalesceTables(dst, src)` drops `nil` entries during coalescing. Therefore, user-layer merging before `ToRenderValues` must implement Helm's exact map-merge semantics while preserving explicit `nil` values until `ToRenderValues` runs.
- In `nxs-universal-chart` `3.2.5`, resource rendering is controlled by:
  - Standard map sections checked via `helpers.resources.isEnabled` (which honors `disabled: true`): `deployments`, `daemonSets`, `statefulSets`, `pods`, `jobs`, `cronJobs`, `hooks`, `services`, `ingresses`, `networkPolicies`, `configMaps`, `secrets`, `sealedSecrets`, `hpas`, `pdbs`, `serviceAccount`, `pvs`, `pvcs`. Note that `cronJobs`, `hooks`, `jobs`, `networkPolicies`, and `serviceAccount` also allow string (YAML) values in `values.schema.json`.
  - Non-`disabled` resource sections that render when non-empty and are suppressed by `null`: `extraDeploy` (map entries set to `null`), `imagePullSecrets` (key set to `null` or section set to `null`), and shared env sections `envs`, `envsString`, `secretEnvs`, `secretEnvsString` (set to `null`).
  - `helpers.app.fullname` computes resource names strictly from `releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`, `.Release.Name`, and the map key.

## Goals / Non-Goals

### Goals
- Expose repeatable `--base-values` on both `helmorph convert` and `helmorph verify` with left-to-right Helm merge precedence.
- Isolate 100% of CUE execution and NXS-specific logic (mapping, naming-key derivation, section wrapping, and extraneous-base-resource disablement) inside a dedicated `internal/mapping` package with embedded rules under `internal/mapping/rules/`, removing all CUE imports and NXS field names from `internal/helmorph`.
- Preserve strict full-render equivalence (`render(base + overlay) == input/reference`) across `convert` and `verify` without introducing an `--exact` flag.
- Prune overlay fields that are already reproduced by `--base-values` using render-verified transactional pruning.
- Keep `internal/helmorph` and `internal/mapping` filesystem-agnostic (accepting in-memory `[][]byte` / maps and unstructured resources).

### Non-Goals
- Multi-version NXS rule directory layout or rule discovery.
- Supporting multi-resource inputs, non-Deployment Kinds, `extraDeploy` fallback, or standalone optimizations when no `--base-values` are provided.
- Replicating Helm template (`tpl`) evaluation inside CUE for templated base naming fields or YAML-string-encoded workload sections (verified via Helm render; if CUE cannot safely resolve them, verification fails cleanly).

## Architecture and Component Boundaries

### Architecture Overview

```text
CLI (cmd/helmorph)
  reads --base-values files in order -> [][]byte
  reads manifest / values / reference -> []byte
        |
        v
internal/helmorph (no CUE, no NXS keys)
  1. values.go: parse YAML layers, immutable Helm-compatible merge
        |
        v
  2. internal/mapping (CUE + embedded rules/*.cue, package nxs):
       MapDeployment(input, releaseName, mergedBase)
       outputs full NXS overlay map: deployments.<key> + disablements
        |
        v
  3. values.go (pruner):
       when base layers exist, transactionally prune overlay leaves/empty maps
       accepting each removal only when render(base + candidate) == input
        |
        v
  4. render.go + verify.go:
       merge(base..., overlay) -> Helm ToRenderValues (schema check) + Render
       -> DecodeResources -> strict Verify(expected, rendered)
```

### Component Responsibilities
- **`cmd/helmorph/main.go`**: Parses repeatable `--base-values` flags in exact command-line order, reads files, and invokes `helmorph.Convert` / `helmorph.VerifyValues`.
- **`internal/helmorph/values.go`**: Parses YAML documents into `map[string]any`, merges layers with Helm semantics without mutating inputs, and implements transactional overlay pruning against `mergedBase`.
- **`internal/mapping/` (`mapper.go` + embedded `rules/*.cue`, package `nxs`)**: Owns all CUE execution and NXS `3.2.5` mapping knowledge:
  - `rules/context.cue`: Defines `context` schema and `#ResourceKey` reverse-naming logic matching `helpers.app.name` and `helpers.app.fullname`.
  - `rules/disable.cue`: Defines disablement rules for extraneous resources present in `context.base` across NXS resource sections.
  - `rules/deployment.cue`: Validates the supported `apps/v1 Deployment` shape and emits `output.deployments.<key>` (including re-enabling `disabled: false` if disabled in base).
  - `mapper.go`: Loads the embedded CUE package via `embed.FS` + `cue/load` overlay (offline, no external `cue` binary), exposes `MapDeployment(input *unstructured.Unstructured, releaseName string, base map[string]any) (map[string]any, error)`, validates concreteness, and decodes `output` directly without adding any NXS keys in Go.
- **`internal/helmorph/convert.go` & `verify.go`**: Orchestrate chart loading, layer parsing/merging, calling `mapping.MapDeployment`, pruning (when base values are supplied), and strict render verification.

### Component Boundaries
- `internal/helmorph` must have zero imports from `cuelang.org/go` and must not contain NXS chart keys (`releasePrefix`, `deployments`, `disabled`, `extraDeploy`, etc.).
- `internal/mapping` owns CUE runtime loading and NXS rules, and does not depend on Helm rendering, OCI chart loading, or disk I/O (its unit tests run without Helm).
- CUE produces candidate overlay values; Helm rendering (`util.ToRenderValues` + `engine.Render`) and `Verify` remain the sole authority for schema compliance and manifest equivalence.

## Component Changes

### `cmd/helmorph/main.go`
- Extend `chartFlags` with `baseValues []string` registered via `cmd.Flags().StringArrayVar(&opts.baseValues, "base-values", nil, "Path to a base Helm values YAML file (repeatable; merged left-to-right before overlay).")`.
- Use `StringArrayVar` rather than `StringSliceVar` so file paths containing commas are not split and order is preserved verbatim.
- Read each path in `opts.baseValues` in order into `[][]byte`, failing immediately with `read base values %q: %w` if unreadable.
- Pass structured options (`helmorph.ConvertOptions`, `helmorph.VerifyOptions`) to `helmorph.Convert` and `helmorph.VerifyValues`.

### `internal/helmorph/values.go` (new)
- `parseValuesYAML(data []byte) (map[string]any, error)`: Unmarshals YAML into `map[string]any`; treats empty or `null`-only documents as an empty map `{}` and rejects non-mapping top-level values (such as a YAML list or scalar).
- `mergeValueMaps(layers ...map[string]any) map[string]any`: Deep-copies and merges layers left-to-right following Helm semantics:
  - When both base and overlay hold `map[string]any` for a key, merge recursively.
  - When overlay sets a key to `nil`, store `nil` in the result (if present in an earlier user layer, setting `nil` overrides the earlier user value and also propagates `nil` to `util.ToRenderValues` so chart defaults are deleted as well).
  - For scalars, slices, or map-vs-non-map collisions, overlay replaces base completely.
- `pruneOverlay(loaded *chart.Chart, mergedBase, overlay map[string]any, target *unstructured.Unstructured, releaseName, namespace string) (map[string]any, error)`:
  - Skipped when `len(baseValues) == 0` (no pruning without `--base-values`).
  - First checks whether empty overlay `{}` already satisfies `renderAndVerify(loaded, mergedBase, target, releaseName)` - if so, returns `{}` immediately.
  - Otherwise, recursively attempts to prune keys in deterministic sorted order (leaf values first, then parent maps that become empty or redundant), testing each candidate via `renderAndVerify(loaded, mergeValueMaps(mergedBase, candidate), target, releaseName)`.
  - Accepts a deletion only if schema validation, render, and strict `Verify` all succeed; otherwise restores the key.
  - Never prunes explicit `nil` or `disabled: true` entries unless removing them still passes strict `Verify` (automatically preserving necessary disablements).

### `internal/mapping/rules/` (embedded CUE package `nxs`)

All NXS `3.2.5` logic lives in a single CUE package `nxs` embedded via `//go:embed rules/*.cue` inside `internal/mapping`:

#### `internal/mapping/rules/context.cue`
```cue
package nxs

import "strings"

context: {
	releaseName: string & !=""
	base: {
		releasePrefix?: string | null | *""
		nameOverride?:  string | null | *""
		generic?: {
			fullnameOverride?: string | null | *""
			nameSuffix?:       string | null | *""
			...
		} | null
		...
	}
}

// #ResourceKey derives the NXS map key from metadata.name by reversing
// helpers.app.name and helpers.app.fullname in nxs-universal-chart 3.2.5.
#ResourceKey: {
	#name: string & !=""

	let _fullnameOverride = [
		if context.base.generic != _|_ && context.base.generic != null && context.base.generic.fullnameOverride != _|_ && context.base.generic.fullnameOverride != null && context.base.generic.fullnameOverride != "" {
			context.base.generic.fullnameOverride
		},
		"",
	][0]

	let _nameOverride = [
		if context.base.nameOverride != _|_ && context.base.nameOverride != null && context.base.nameOverride != "" {
			context.base.nameOverride
		},
		"",
	][0]

	let _baseName = [
		if _fullnameOverride != "" {_fullnameOverride},
		if _nameOverride != "" {_nameOverride},
		context.releaseName,
	][0]

	let _nameSuffix = [
		if context.base.generic != _|_ && context.base.generic != null && context.base.generic.nameSuffix != _|_ && context.base.generic.nameSuffix != null && context.base.generic.nameSuffix != "" {
			context.base.generic.nameSuffix
		},
		"",
	][0]

	let _appName = [
		if _nameSuffix != "" {"\(_baseName)-\(_nameSuffix)"},
		_baseName,
	][0]

	let _releasePrefix = [
		if context.base.releasePrefix != _|_ && context.base.releasePrefix != null {
			context.base.releasePrefix
		},
		"",
	][0]

	let _prefix = [
		if _releasePrefix == "-" {""},
		if _releasePrefix != "" {"\(_releasePrefix)-"},
		"\(_appName)-",
	][0]

	key: string & !=""
	if _prefix == "" {
		key: #name
	}
	if _prefix != "" && strings.HasPrefix(#name, _prefix) {
		key: strings.TrimPrefix(#name, _prefix)
	}
}
```

#### `internal/mapping/rules/deployment.cue`
```cue
package nxs

import (
	"list"
	"strings"
)

input: {
	apiVersion: "apps/v1"
	kind:       "Deployment"
	metadata: name: string & !=""
	spec: {
		replicas: int
		template: spec: containers: [{
			name:  string & !=""
			image: string & =~"^([^@]+/)?[^/:@]+:[^/:@]+$"
		}]
	}
}

#targetDeploymentKey: (#ResourceKey & {#name: input.metadata.name}).key

output: deployments: "\(#targetDeploymentKey)": {
	if context.base.deployments != _|_ && context.base.deployments != null && context.base.deployments[#targetDeploymentKey] != _|_ && context.base.deployments[#targetDeploymentKey] != null && (context.base.deployments[#targetDeploymentKey].disabled | *false) {
		disabled: false
	}
	replicas: input.spec.replicas
	containers: {
		for container in input.spec.template.spec.containers {
			"\(container.name)": {
				let parts = strings.Split(container.image, ":")
				image:    strings.Join(list.Take(parts, len(parts)-1), ":")
				imageTag: parts[len(parts)-1]
			}
		}
	}
}
```

#### `internal/mapping/rules/disable.cue`
```cue
package nxs

// Standard NXS map sections where helpers.resources.isEnabled honors `disabled: true`.
#disableableSections: [
	"daemonSets",
	"statefulSets",
	"pods",
	"jobs",
	"cronJobs",
	"hooks",
	"services",
	"ingresses",
	"networkPolicies",
	"configMaps",
	"secrets",
	"sealedSecrets",
	"hpas",
	"pdbs",
	"serviceAccount",
	"pvs",
	"pvcs",
]

// NXS resource sections that do not use `disabled: true` and are suppressed with null.
#nullableEntrySections: [
	"extraDeploy",
	"imagePullSecrets",
]

#nullableTopSections: [
	"envs",
	"envsString",
	"secretEnvs",
	"secretEnvsString",
]

output: {
	// Disable extraneous deployments present in base.
	if context.base.deployments != _|_ && context.base.deployments != null {
		for k, v in context.base.deployments if k != #targetDeploymentKey && v != null && !(v.disabled | *false) {
			deployments: "\(k)": disabled: true
		}
	}

	// Disable extraneous resources in all other standard NXS map sections.
	// If a section is a YAML string (allowed by schema for jobs/cronJobs/hooks/networkPolicies/serviceAccount),
	// nullify the section when non-empty.
	for section in #disableableSections {
		if context.base[section] != _|_ && context.base[section] != null {
			if (context.base[section] & {...}) != _|_ {
				for k, v in context.base[section] if v != null && !(v.disabled | *false) {
					"\(section)": "\(k)": disabled: true
				}
			}
			if (context.base[section] & string) != _|_ && context.base[section] != "" {
				"\(section)": null
			}
		}
	}

	// Nullify extraneous entries in non-disabled map sections.
	for section in #nullableEntrySections {
		if context.base[section] != _|_ && context.base[section] != null {
			for k, v in context.base[section] if v != null {
				"\(section)": "\(k)": null
			}
		}
	}

	// Nullify non-empty shared env/secret-env sections that generate ConfigMaps/Secrets.
	for section in #nullableTopSections {
		if context.base[section] != _|_ && context.base[section] != null {
			if (context.base[section] & string) != _|_ && context.base[section] != "" {
				"\(section)": null
			}
			if (context.base[section] & {...}) != _|_ && len(context.base[section]) > 0 {
				"\(section)": null
			}
		}
	}
}
```

### `internal/mapping/mapper.go` (replaces `internal/helmorph/mapping.go`)
- Remove `internal/helmorph/mapping.go` and `internal/helmorph/rules/deployment.cue`.
- Embed `rules/*.cue` via `//go:embed rules/*.cue` (`var embeddedRules embed.FS`) inside `package mapping`.
- Load the package once using `cue/load.Instances([]string{"."}, &load.Config{Dir: "/rules", Overlay: overlayMap})` and `cueCtx.BuildInstance(...)` so all `.cue` files in `package nxs` are unified without filesystem access or external `cue` binary.
- Expose `MapDeployment(input *unstructured.Unstructured, releaseName string, mergedBase map[string]any) (map[string]any, error)`:
  - Fills `input` with `input.Object` and `context` with `map[string]any{"releaseName": releaseName, "base": mergedBase}` (passing an empty map when `mergedBase == nil`).
  - Checks `program.Err()` and `output.Validate(cue.Concrete(true))`. If `#targetDeploymentKey` is non-concrete (because `input.metadata.name` did not match the effective NXS naming prefix), returns a clear diagnostic naming the manifest name and effective prefix mismatch.
  - Decodes `output` directly into `map[string]any` and returns it as-is, with zero NXS-specific wrapping in Go.

### `internal/helmorph/convert.go` & `internal/helmorph/verify.go`
- Introduce options structs:
  ```go
  type ConvertOptions struct {
      Source      ocichart.Source
      Manifest    []byte
      ReleaseName string
      BaseValues  [][]byte
  }

  type VerifyOptions struct {
      Source      ocichart.Source
      Values      []byte
      Reference   []byte
      ReleaseName string
      BaseValues  [][]byte
  }
  ```
- In `Convert`:
  1. Load chart and read single `Deployment` (`input`).
  2. Parse all `opts.BaseValues` layers and compute `mergedBase = mergeValueMaps(baseLayers...)`.
  3. Generate `overlay, err := mapping.MapDeployment(input, opts.ReleaseName, mergedBase)`.
  4. Verify `mergeValueMaps(mergedBase, overlay)` via `renderAndVerify`.
  5. If `len(opts.BaseValues) > 0`, run `overlay, err = pruneOverlay(loaded, mergedBase, overlay, input, opts.ReleaseName, namespace)` and re-verify `mergeValueMaps(mergedBase, overlay)`.
  6. Marshal `overlay` to YAML (empty map serializes as `{}\n`).
- In `VerifyValues`:
  1. Load chart and read single `Deployment` (`reference`).
  2. Parse all `opts.BaseValues` layers and `opts.Values`.
  3. Compute `merged := mergeValueMaps(append(baseLayers, valuesLayer)...)`.
  4. Run `renderAndVerify(loaded, merged, reference, opts.ReleaseName)`.

### `testdata/`
- Update `testdata/baseline-deployment.yaml` so `metadata.name` is `prototype-web` (matching NXS default naming for `--release-name prototype` without `releasePrefix: "-"`).
- Update `testdata/baseline-values.yaml` to remove `releasePrefix: "-"`.
- Update `testdata/README.md` to document the updated baseline fixture.

## Interfaces

### Command-Line Interface

```sh
helmorph convert \
  --release-name <name> \
  --base-values <base1.yaml> \
  --base-values <base2.yaml> \
  <manifest.yaml> > <values.yaml>
```

```sh
helmorph verify \
  --release-name <name> \
  --base-values <base1.yaml> \
  --base-values <base2.yaml> \
  --values <values.yaml> \
  --reference <manifest.yaml>
```

- `--base-values` is optional and repeatable on both `convert` and `verify`.
- Order of `--base-values` is significant: `chart defaults -> base1.yaml -> base2.yaml -> overlay/values.yaml`.
- `--chart-source` remains optional on both commands; `--namespace` and `--chart` remain rejected.
- `convert` writes only the overlay YAML to `stdout` and diagnostics to `stderr`.
- `verify` keeps `stdout` empty and writes diagnostics to `stderr` on error.

## Error Handling

### Error Categories
- **Base values read/parse errors**: Missing file, unreadable file, invalid YAML, or non-mapping top-level YAML in any `--base-values` file.
- **Naming mismatch errors**: Input Deployment `metadata.name` does not match the effective NXS prefix derived from `--release-name` and `--base-values`.
- **Schema / render / strict verification errors**: Merged values fail `values.schema.json`, Helm template render fails, or rendered output differs from the input/reference Deployment (including any unexpected resource not disabled by the overlay).

### Error Propagation and Mapping
- Errors abort before emitting anything to `stdout` and exit with code `1` via `cmd/helmorph/main.go`.
- When CUE fails because `#targetDeploymentKey` cannot be derived from `input.metadata.name`, `internal/mapping/mapper.go` wraps the CUE error with a user-actionable hint explaining that `metadata.name` does not match the effective NXS naming prefix for the given release name and base values.

## Decisions

### Decision: Isolate CUE and all NXS rules in `internal/mapping`
- **Rationale**: Moving CUE loading and `rules/*.cue` (`context.cue`, `deployment.cue`, `disable.cue`) into a dedicated `internal/mapping` package enforces a clean Go package boundary: `internal/helmorph` has no CUE dependency and zero hardcoded NXS keys, and CUE rules can be unit-tested instantaneously without Helm rendering. Loading via `embed.FS` + `cue/load` overlay keeps the binary self-contained and offline.
- **Alternatives considered**:
  - Keeping `mapping.go` and `rules/` inside `internal/helmorph`: blurs the boundary between chart-agnostic Helm orchestration and NXS-specific CUE rules.
  - Concatenating `.cue` files into one string for `CompileString`: fragile with duplicate `package`/`import` headers.
  - Keeping `deployments.<key>` and disablement loops in Go: contradicts migrating NXS contract logic to CUE and spreads chart-specific knowledge across two languages.

### Decision: Enforce strict equivalence (`render(base + values) == reference`) without `--exact`
- **Rationale**: The core guarantee requested by the user is that `base + values` renders strictly the target manifest with no leaked resources. Keeping a single strict verification rule avoids ambiguity and aligns with the existing `Verify` contract.
- **Alternatives considered**: Preserving base-only resources by default and adding `--exact`. Rejected because it weakens the equivalence guarantee for single-manifest conversion and verification and adds unnecessary CLI surface.

### Decision: Implement explicit Helm-compatible map merge in `values.go`
- **Rationale**: Helm v4's `util.CoalesceTables` strips `nil` keys prematurely, whereas `pkg/cli/values/loader.MergeMaps` is unexported/internal. A small, pure-Go deep-copy merge function matching Helm's `MergeMaps` (recursive maps, replacement for scalars/slices, preserving `nil` for downstream `ToRenderValues` deletion) keeps base layers immutable and handles `null` overrides accurately.
- **Alternatives considered**: Calling `pkg/cli/values.Options.MergeValues` directly. Rejected because `MergeValues` reads from disk/getters rather than in-memory `[][]byte` layers and does not expose an overlay-friendly pure map merge.

### Decision: Transactional render-verified pruning over static field comparison
- **Rationale**: NXS templates combine defaults from multiple places (`defaultImage`, `defaultImageTag`, `deploymentsGeneral.*`, `deployments.<key>.*`, `generic.*`, `tpl` expressions). Attempting to mirror all Helm inheritance rules statically in Go or CUE is error-prone. Trying each removal on a copy and accepting it only when Helm `render + Verify` passes guarantees correctness for every NXS inheritance mechanism.
- **Alternatives considered**: Comparing `overlay` against `mergedBase` structurally by key path. Rejected because it misses cross-path inheritance such as `defaultImage` -> `deployments.<key>.containers.<name>.image`.

### Decision: Single pinned NXS version rule set (no versioned subdirectories)
- **Rationale**: `helmorph` currently supports only the latest pinned NXS version (`3.2.5`). Storing rules flat under `internal/mapping/rules/` avoids premature version-routing machinery.
- **Alternatives considered**: Creating `rules/3.2.5/`. Rejected per explicit requirement not to add multi-version support now.

## Risks / Trade-offs

- **[Risk] Templated naming overrides in `--base-values`** (for example, `generic.fullnameOverride: "{{ .Release.Name }}-custom"`): CUE sees the literal template string rather than its Helm-rendered value, so `#ResourceKey` cannot strip a dynamic prefix. → **Mitigation**: Document as a known limitation; CUE fails cleanly with a naming mismatch error instead of emitting unverified values.
- **[Risk] Subchart resources enabled in `--base-values`** (for example, `nuc-traefik` or `nuc-external-secrets` subchart sections): `disable.cue` targets the root `nxs-universal-chart` resource sections and does not enumerate every subchart's enablement flags. → **Mitigation**: Strict `Verify` catches any rendered subchart resource and fails with the unexpected resource identity rather than producing an unverified overlay.
- **[Risk] Pruning cost for large overlays**: Each candidate deletion triggers a Helm render. → **Mitigation**: For the current single-Deployment scope an overlay has only a handful of leaf fields (typically < 10 renders, milliseconds total); skipping pruning when `--base-values` is absent keeps standalone conversion at a single render.
- **[Risk] Base values disabling the target Deployment itself** (`deployments.<key>.disabled: true` in base): If `deployments.<key>.disabled: true` is in `mergedBase`, the overlay must set `disabled: false` to re-enable it. → **Mitigation**: Handle this explicitly in `deployment.cue` (`if context.base.deployments[#targetDeploymentKey].disabled == true { disabled: false }`) and cover it with a unit test.

## Migration Plan

### Breaking Changes and Fixture Updates
- Existing invocations relying on automatic `releasePrefix: "-"` (unprefixed `metadata.name` without `--base-values`) must either rename the Deployment to include the release prefix (`<releaseName>-<key>`) or pass a `--base-values` file containing `releasePrefix: "-"`.
- Update `testdata/baseline-deployment.yaml`, `testdata/baseline-values.yaml`, `testdata/README.md`, `internal/helmorph/*_test.go`, and `cmd/helmorph/main_test.go` in the same change.

### Rollback
- All changes are self-contained inside the repository with no persistent state or OCI cache format changes; a standard `git revert` restores the previous behavior.
