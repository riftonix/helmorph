# base-values-extraction Specification

## Purpose

Extract a lossless shared base Helm values YAML layer from two or more values files using strict-presence majority matching, with optional atomic in-place pruning of input overlays.

## Requirements

### Requirement: CLI contract and input validation for basify
The system SHALL expose `helmorph basify [--rewrite] <values1.yaml> <values2.yaml> [values3.yaml...]` requiring at least two explicit YAML file paths. It SHALL reject duplicate input files (including distinct paths referring to the same underlying file), unreadable files, malformed YAML, and top-level non-mapping YAML values before emitting output or modifying any file. Empty YAML files SHALL be treated as empty mappings.

#### Scenario: Reject fewer than two input files
- **WHEN** the user runs `helmorph basify` with zero or one positional file path
- **THEN** the command exits with a nonzero code, reports an argument error on `stderr`, and leaves `stdout` empty

#### Scenario: Reject duplicate input files
- **GIVEN** two arguments referencing the same file (either identical paths or distinct paths such as `a.yaml` and `./a.yaml` resolving to the same file)
- **WHEN** the user runs `helmorph basify`
- **THEN** the command exits with a nonzero code, reports the duplicate input on `stderr`, leaves `stdout` empty, and does not modify any file

#### Scenario: Reject malformed or non-mapping YAML input
- **GIVEN** an input file containing invalid YAML syntax or a top-level YAML list or scalar
- **WHEN** the user runs `helmorph basify`
- **THEN** the command exits with a nonzero code, reports the parse error on `stderr`, leaves `stdout` empty, and does not modify any file

#### Scenario: Treat an empty YAML file as an empty mapping
- **GIVEN** an empty YAML file and a non-empty values file
- **WHEN** the user runs `helmorph basify`
- **THEN** the command succeeds, emits `{}` on `stdout`, and exits with code `0`

### Requirement: Strict-presence majority extraction of common values
The system SHALL inspect only keys present in all `N` input files. When at least `floor(N/2) + 1` inputs hold a mapping at a key, it SHALL recurse across all mapping values at that key (requiring child keys to exist in every one of those mappings and still meet `floor(N/2) + 1` votes, or emit `{}` if at least `floor(N/2) + 1` hold `{}`). Otherwise it SHALL compare values atomically and extract a value matching at least `floor(N/2) + 1` inputs.

#### Scenario: Extract majority value while preserving minority override
- **GIVEN** three values files where two set `foo: bar` and the third sets `foo: babar`
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml`
- **THEN** `stdout` contains `foo: bar` and exits with code `0`

#### Scenario: Enforce strict majority threshold on even file counts
- **GIVEN** four values files where three set `replicas: 3` and one sets `replicas: 5`, while two set `tag: v1` and two set `tag: v2`
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml d.yaml`
- **THEN** `stdout` contains `replicas: 3` and omits `tag`

#### Scenario: Do not extract keys absent from any input file
- **GIVEN** three values files where two set `foo: bar` and the third omits `foo`
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml`
- **THEN** `stdout` does not contain `foo`

#### Scenario: Recurse into nested mappings without emitting empty containers
- **GIVEN** three values files all defining `deployments.web`, where all three set `deployments.web.replicas: 3` and each sets a distinct `deployments.web.containers.app.imageTag`
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml`
- **THEN** `stdout` contains `deployments.web.replicas: 3` and does not emit an empty `deployments.web.containers` or `deployments.web.containers.app` mapping

#### Scenario: Compare lists atomically
- **GIVEN** three values files where two set `args: ["--port=8080", "--debug"]` and one sets `args: ["--port=8080"]`, while all three set distinct `env` lists
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml`
- **THEN** `stdout` contains `args: ["--port=8080", "--debug"]` and omits `env`

#### Scenario: Handle explicit null and mixed types atomically
- **GIVEN** three values files where two set `config: {a: 1}` and one sets `config: null`
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml`
- **THEN** `stdout` contains `config: {a: 1}`

#### Scenario: Emit empty mapping when nothing is common
- **GIVEN** two values files with disjoint keys or all-differing values
- **WHEN** the user runs `helmorph basify a.yaml b.yaml`
- **THEN** `stdout` contains `{}` and exits with code `0`

### Requirement: Read-only default and atomic in-place rewrite
Without `--rewrite`, the system SHALL emit extracted base values to `stdout` and leave all input files unchanged. With `--rewrite`, the system SHALL write extracted base values to `stdout` first and, only if that write succeeds, atomically rewrite each input file with extracted common keys removed and newly empty parent mappings collapsed, preserving original file permissions.

#### Scenario: Default mode leaves input files unmodified
- **GIVEN** three values files sharing common keys
- **WHEN** the user runs `helmorph basify a.yaml b.yaml c.yaml` without `--rewrite`
- **THEN** `stdout` contains the extracted base YAML and all three input files remain byte-for-byte unchanged

#### Scenario: Rewrite mode prunes common keys and preserves overrides and permissions
- **GIVEN** three values files with mode `0640` where `a.yaml` and `b.yaml` set `deployments.web.replicas: 3` and `c.yaml` sets `deployments.web.replicas: 5`, and all three have distinct `deployments.web.image`
- **WHEN** the user runs `helmorph basify --rewrite a.yaml b.yaml c.yaml`
- **THEN** `stdout` contains `deployments.web.replicas: 3`, `a.yaml` and `b.yaml` no longer contain `replicas`, `c.yaml` retains `replicas: 5`, all three retain their `image` values, and all three retain file mode `0640`

#### Scenario: Rewrite mode writes empty mapping when an input becomes fully covered
- **GIVEN** two identical values files `a.yaml` and `b.yaml`
- **WHEN** the user runs `helmorph basify --rewrite a.yaml b.yaml`
- **THEN** `stdout` contains the shared values and both `a.yaml` and `b.yaml` are rewritten as `{}`

#### Scenario: Rewrite mode does not touch files when stdout write fails
- **GIVEN** valid input files and a failing `stdout` stream
- **WHEN** the user runs `helmorph basify --rewrite a.yaml b.yaml`
- **THEN** the command exits with a nonzero code, reports the write error on `stderr`, and leaves `a.yaml` and `b.yaml` unmodified

### Requirement: Pre-write lossless merge equivalence self-check
Before writing to `stdout` or modifying any input file, the system SHALL verify via YAML round-trip parsing and Helm values merge/coalesce semantics that layering each original file and each rewritten overlay on top of the extracted base produces effective values identical to that original file alone. On any mismatch, it SHALL fail without emitting `stdout` or rewriting any file.

#### Scenario: Lossless merge invariant holds across rewritten overlays
- **GIVEN** three values files including nested maps, lists, differing overrides, and an explicit `null` override
- **WHEN** the user runs `helmorph basify --rewrite a.yaml b.yaml c.yaml`
- **THEN** for every input file, merging the emitted base values beneath the rewritten overlay yields the exact effective values of the original file under Helm merge and coalesce semantics
