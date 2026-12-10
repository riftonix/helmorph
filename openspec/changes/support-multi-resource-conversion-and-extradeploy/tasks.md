# Tasks

## 1. Input Ingestion (`helm get all`, `stdin`, Optional Flags) & Package Layout

- [x] 1.1 Create `internal/input` (`input.go`, `input_test.go`) with `Parse` (auto-detecting `helm get all` dumps by `NAME:` + `HOOKS:`/`MANIFEST:` sections, extracting `ReleaseName`, optional `Namespace`, and concatenated `HOOKS:` + `MANIFEST:` YAML while ignoring values/NOTES sections; falling back to plain multi-document YAML via `internal/manifest.Decode`), `ResolveReleaseName` (explicit flag -> `helm get all` `NAME:` -> unambiguous `meta.helm.sh/release-name` -> unambiguous `app.kubernetes.io/instance` -> error), and `ResolveRenderNamespace` (explicit flag -> `helm get all` `NAMESPACE:` -> unambiguous `meta.helm.sh/release-namespace` -> unambiguous resource `metadata.namespace` -> `default`). Extract `internal/manifest` (`decode.go`, `diff.go`, `manifest_test.go`) for pure Kubernetes manifest decoding and comparison.
- [x] 1.2 Extract CLI into `internal/cli` (`root.go`, `convert.go`, `verify.go`, `cli_test.go`) with a thin `cmd/helmorph/main.go` entrypoint: make `--release-name` optional, add optional `--namespace` (internal render context only) and `--strict` on `convert`, allow 0 or 1 positional arg (`stdin` / `-` / file) on `convert` with TTY rejection when no path is given, change `verify` to take `<values.yaml>` as a required positional argument (removing `--values`) and make `--reference` optional (`stdin` / `-` / file with TTY rejection when omitted), and print inferred release-name and `extraDeploy` fallback diagnostics to `stderr` while keeping `stdout` clean.

## 2. Shared Normalization and Multi-Resource Verification (`internal/manifest`)

- [ ] 2.1 Create `internal/manifest/normalize.go` implementing `NormalizeResource(src, renderNamespace)`: strip cluster runtime fields (`status`, `uid`, `resourceVersion`, `generation`, `creationTimestamp`, `managedFields`, `selfLink`, runtime annotations), ignore NXS-forced standard labels (`app.kubernetes.io/name`, `app.kubernetes.io/instance`, `helm.sh/chart`, `app.kubernetes.io/managed-by`, `app.kubernetes.io/version`) on resource and pod-template metadata only (preserving selectors strictly), normalize empty/nil maps and slices, normalize release-scoped `metadata.namespace` (preserving cross-namespace metadata), and normalize NXS-unavoidable K8s defaults (`progressDeadlineSeconds: 600`, `imagePullPolicy: IfNotPresent`, `Service` port `protocol: TCP`, `Ingress` `pathType: Prefix`, hook pod template `metadata.name`). Add unit tests in `internal/manifest/normalize_test.go`.
- [ ] 2.2 Upgrade `internal/manifest/diff.go` from single-resource `Verify` to multi-resource `VerifySet(inputs, rendered, renderNamespace) *VerifyReport` returning structured per-resource mismatches (`Missing`, `Unexpected`, `Duplicate`, `Diff`) using `NormalizeResource`. Update `internal/helmorph/verify.go` (`VerifyValues`) to use `input.Parse`, `input.ResolveReleaseName`, `input.ResolveRenderNamespace`, and `manifest.VerifySet`. Verify with multi-resource and migration-label tests in `internal/manifest/manifest_test.go` and `internal/helmorph/convert_test.go`.

## 3. Expanded CUE Mapping Rules, `releasePrefix: "-"` Fallback, and `extraDeploy` Fallback (`internal/mapping`)

- [ ] 3.1 Refactor `internal/mapping/mapper.go` and `internal/mapping/rules/context.cue`, `disable.cue`, `extradeploy.cue` for multi-resource `MapResources(resources, MapOptions)`:
  - Keep all NXS `3.2.5` keys and CUE execution isolated inside `internal/mapping`.
  - Support automatic `releasePrefix: "-"` fallback when `--base-values` does not set `releasePrefix` and resource names are unprefixed.
  - Support per-resource `extraDeploy` fallback (`ForceExtraDeploy` + CUE-rejected resources) with deterministic keys, recursive `{{` / `}}` escaping for Helm `tpl`, runtime-field stripping, and portable namespace stripping (preserving cross-namespace `metadata.namespace`).
  - Update `disable.cue` to disable only extraneous rendered base resources across all sections without nullifying inactive conditional `extraDeploy` entries.
- [ ] 3.2 Implement shared `#PodSpec` and `#Container` rules (`internal/mapping/rules/pod.cue`) covering all NXS `3.2.5` `helpers.pod` fields (map vs slice container ordering, `initContainers`, probes, resources, ports, `env`, `envFrom`, `command`, `args`, `securityContext`, `lifecycle`, `stdin`/`tty`, `volumeMounts`, `extraVolumes`, `affinity`, `tolerations`, `nodeSelector`, `topologySpreadConstraints`, `hostAliases`, `priorityClassName`, `dnsPolicy`, `dnsConfig`, `serviceAccountName`, `automountServiceAccountToken`, `extraImagePullSecrets`, `terminationGracePeriodSeconds`, `restartPolicy`) and explicit guards routing unsupported fields (e.g., `hostNetwork`, digest images) to `extraDeploy`.
- [ ] 3.3 Implement Wave 1 native CUE rules covering CRPT-style releases: `deployments`, `statefulSets` (including headless Service awareness), `services`, `ingresses`, `hooks` (`batch/v1 Job` with `helm.sh/hook*`), plus global NXS settings (`generic.useDefaultSelectorLabels`, `generic.autoRolloutChecksums`, `generic.hookAnnotations`) and additive `--base-values` subtraction (`generic` / `*General` `env`, `envFrom`, `extraVolumes`, `volumeMounts`, `annotations`, `podAnnotations`, and section-level empty overrides such as `hooksGeneral.envFrom: []`).
- [ ] 3.4 Implement Wave 2 & Wave 3 native CUE rules for remaining NXS `3.2.5` sections: `daemonSets`, `pods`, `jobs`, `cronJobs`, `configMaps`, `secrets` (with UTF-8 / `helpers.secrets.render` verification and binary fallback), `networkPolicies`, `hpas`, `pdbs`, `serviceAccount`, `pvcs`, and `pvs`. Add offline CUE unit tests in `internal/mapping/mapper_test.go`.

## 4. Render-Verified Fallback Loop, Multi-Resource Pruning, and End-to-End Verification

- [ ] 4.1 Update `internal/helmorph/convert.go` and `internal/helmorph/values.go`:
  - Wire `Convert` to `input.Parse`, `input.ResolveReleaseName`, `input.ResolveRenderNamespace`, base-additive probing, bounded render-verified `extraDeploy` convergence loop (`--strict` disables fallback), and multi-resource transactional `pruneOverlay` against `manifest.VerifySet`.
  - Confirm `internal/helmorph` retains zero `cuelang.org/go` imports and zero hardcoded NXS chart keys.
- [ ] 4.2 Add end-to-end tests in `internal/helmorph/convert_test.go`, `internal/cli/cli_test.go`, and `cmd/helmorph/main_test.go` covering:
  - Piping `helm get all` output (with `NAME`, `NAMESPACE`, `HOOKS`, `MANIFEST`, `NOTES`) into `helmorph convert` without `--release-name` and verifying the output with `helmorph verify values.yaml`.
  - CRPT-like multi-resource release (Deployment + Services + Ingress + migration hook Job + `HTTPRoute` + `VMServiceScrape` + shared `nxs.yaml` base values).
  - `extraDeploy` fallback for CRDs, unsupported fields, Go template escaping (`{{ ... }}`), release-scoped vs cross-namespace `metadata.namespace`, and `--strict` rejection.
  - `releasePrefix: "-"` fallback without `--base-values`.
- [ ] 4.3 Run `go test ./...` and `go vet ./...`, and update `docs/reference/README.md`, `docs/how-to/README.md`, `docs/tutorials/README.md`, and `docs/explanation/README.md`.

## Workflow follow-up

- Archive the change with `openspec archive` after implementation and review are complete.
