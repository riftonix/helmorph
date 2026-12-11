# Helm Release Input Specification

## Purpose

Ingest Kubernetes manifests from files or `stdin`, automatically normalize `helm get all` dumps and plain multi-document YAML streams, and resolve optional Helm release name and render namespace parameters.

## ADDED Requirements

### Requirement: Accept manifests from file path or standard input
The system SHALL allow `helmorph convert` to read manifest input from a file path, `-`, or `stdin` when no positional path is given, and SHALL allow `helmorph verify` to read reference manifests from `--reference <file>`, `--reference -`, or `stdin` when `--reference` is omitted. When manifest input defaults to `stdin` and `stdin` is an interactive terminal, the command SHALL fail with a diagnostic on `stderr`.

#### Scenario: Pipe manifests into convert via standard input
- **GIVEN** a valid manifest stream piped to `stdin`
- **WHEN** the user runs `helmorph convert` with no positional file argument
- **THEN** the command reads the full input from `stdin` and converts it

#### Scenario: Read convert input via explicit dash
- **GIVEN** a valid manifest stream piped to `stdin`
- **WHEN** the user runs `helmorph convert -`
- **THEN** the command reads the full input from `stdin` and converts it

#### Scenario: Pipe reference manifests into verify via standard input
- **GIVEN** a valid reference manifest stream piped to `stdin`
- **WHEN** the user runs `helmorph verify values.yaml` without `--reference` (or with `--reference -`)
- **THEN** the command reads the reference manifests from `stdin` and verifies `values.yaml` against them

#### Scenario: Reject interactive terminal input when stdin is required
- **GIVEN** `stdin` is an interactive terminal
- **WHEN** the user runs `helmorph convert` without a file argument or `helmorph verify values.yaml` without `--reference`
- **THEN** the command exits with a nonzero code, reports that manifest input is required on `stderr`, and leaves `stdout` empty

### Requirement: Auto-detect and normalize `helm get all` output
The system SHALL automatically detect `helm get all` release dumps (identified by a leading `NAME:` header and top-level `MANIFEST:` or `HOOKS:` sections) and normalize them into a Kubernetes resource stream containing all resources from both `HOOKS:` and `MANIFEST:`, while ignoring `USER-SUPPLIED VALUES:`, `COMPUTED VALUES:`, and `NOTES:`. Plain multi-document YAML inputs SHALL be decoded directly.

#### Scenario: Normalize a `helm get all` dump containing manifests and hooks
- **GIVEN** the output of `helm get all prototype -n prod` containing `NAME: prototype`, `NAMESPACE: prod`, a `HOOKS:` Job, a `MANIFEST:` Deployment and Service, and a `NOTES:` section
- **WHEN** the user runs `helm get all prototype -n prod | helmorph convert`
- **THEN** the system extracts `prototype` as the release name, `prod` as the render namespace, and decodes the hook Job, Deployment, and Service as input resources while ignoring `NOTES:` and values sections

#### Scenario: Accept plain multi-document YAML from `helm get manifest` or `kubectl get`
- **GIVEN** a multi-document YAML stream containing a Deployment and a Service without `helm get all` section headers
- **WHEN** the user passes that stream to `helmorph convert` or `helmorph verify`
- **THEN** the system decodes all non-empty YAML documents directly as Kubernetes resources

#### Scenario: Reject empty manifest streams
- **GIVEN** an empty input file or a `helm get all` dump whose `HOOKS:` and `MANIFEST:` sections contain no resources
- **WHEN** the user runs `helmorph convert` or `helmorph verify`
- **THEN** the command exits with a nonzero code, reports that the input contains no resources on `stderr`, and leaves `stdout` empty

### Requirement: Optional release name resolution
The system SHALL treat `--release-name` as optional on `helmorph convert` and `helmorph verify`. When omitted, the system SHALL resolve the release name in order from: the `helm get all` `NAME:` header, an unambiguous `meta.helm.sh/release-name` annotation across input resources, or an unambiguous `app.kubernetes.io/instance` label across input resources. If unresolved or conflicting, the command SHALL exit nonzero and ask for `--release-name`.

#### Scenario: Infer release name from `helm get all` header
- **GIVEN** a `helm get all` input with `NAME: prototype`
- **WHEN** the user runs `helmorph convert` without `--release-name`
- **THEN** the command uses `prototype` as the release name and logs the inferred release name on `stderr`

#### Scenario: Infer release name from `meta.helm.sh/release-name` annotation
- **GIVEN** a plain YAML manifest stream where resources carry `metadata.annotations["meta.helm.sh/release-name"]: "orders"`
- **WHEN** the user runs `helmorph convert` without `--release-name`
- **THEN** the command uses `orders` as the release name and logs the inferred release name on `stderr`

#### Scenario: Fallback to unambiguous `app.kubernetes.io/instance` label
- **GIVEN** a plain YAML manifest stream with no `meta.helm.sh/release-name` annotation where all labeled resources carry `app.kubernetes.io/instance: billing`
- **WHEN** the user runs `helmorph convert` without `--release-name`
- **THEN** the command uses `billing` as the release name and logs the inferred release name on `stderr`

#### Scenario: Explicit `--release-name` overrides inferred values
- **GIVEN** a `helm get all` input with `NAME: old-release`
- **WHEN** the user runs `helmorph convert --release-name new-release`
- **THEN** the command uses `new-release` as the release name

#### Scenario: Fail when release name cannot be inferred unambiguously
- **GIVEN** a plain YAML manifest stream with conflicting `app.kubernetes.io/instance` labels and no `meta.helm.sh/release-name` annotation
- **WHEN** the user runs `helmorph convert` without `--release-name`
- **THEN** the command exits with a nonzero code, reports the ambiguity on `stderr`, and leaves `stdout` empty

### Requirement: Optional internal render namespace without emitting namespace into values
The system SHALL accept an optional `--namespace` flag on `helmorph convert` and `helmorph verify` for internal Helm rendering only. When omitted, the system SHALL infer the render namespace from `helm get all` `NAMESPACE:`, then unambiguous `meta.helm.sh/release-namespace` annotation, then unambiguous resource `metadata.namespace`, defaulting to `default`. Generated native `values.yaml` SHALL never contain a namespace field.

#### Scenario: Omit `--namespace` when converting a `helm get all` release
- **GIVEN** a `helm get all` dump with `NAMESPACE: qa03` and `--base-values` referencing `.Release.Namespace`
- **WHEN** the user runs `helmorph convert` without `--namespace`
- **THEN** the command renders internally with namespace `qa03`, verifies the output, and emits native values without writing any namespace field

#### Scenario: Override render namespace explicitly
- **GIVEN** a plain YAML manifest stream without `metadata.namespace` and `--base-values` referencing `.Release.Namespace`
- **WHEN** the user runs `helmorph convert --namespace staging`
- **THEN** the command renders internally with namespace `staging`, verifies the output, and emits native values without writing any namespace field
