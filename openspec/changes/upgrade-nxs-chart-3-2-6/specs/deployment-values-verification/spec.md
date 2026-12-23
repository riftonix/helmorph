# Deployment Values Verification Delta Specification

## ADDED Requirements

### Requirement: Verify values using the supported chart's rendering behavior
The system SHALL verify against the manifests rendered by the supported NXS chart, including its replica defaults, Ingress rendering, templated tolerations and batch Pod restart policies. The comparison SHALL apply the existing normalization rules.

#### Scenario: Verify inherited replicas and preserve explicit zero
- **GIVEN** Deployment and StatefulSet family replica defaults, a workload overriding the family count with `0`, and a workload targeted by an enabled chart-defined HPA
- **WHEN** the user verifies against a reference with the family counts for untargeted workloads without overrides, `0` for the override, and no `spec.replicas` for the HPA target
- **THEN** verification succeeds for the matching resource set

#### Scenario: Verify wildcard Ingress and templated tolerations
- **GIVEN** values for a wildcard Ingress with a templated name and chart-derived TLS Secret name, and workloads with templated local or generic tolerations
- **WHEN** the user verifies against a matching reference
- **THEN** verification succeeds with the literal wildcard host, resolved Ingress name and derived TLS Secret name, and evaluated tolerations

#### Scenario: Verify batch Pod restart policies
- **GIVEN** values for Jobs, CronJobs and hook Jobs with explicit or default Pod restart policies
- **WHEN** the user verifies against a matching reference
- **THEN** verification succeeds with the explicit Pod policy or `Never` as appropriate, and the raw render contains a single Pod `restartPolicy` key per workload

## MODIFIED Requirements

### Requirement: Verification outcome through the CLI
The system SHALL exit with code `0` when the normalized rendered resource set matches the normalized reference resource set. On a mismatch it SHALL exit with a nonzero code and report the differing resource identity and field path, or identify missing, duplicate, or unexpected resources on `stderr`. It SHALL leave `stdout` empty and create no values or rendered-manifest output file.

#### Scenario: Baseline values reproduce the reference
- **GIVEN** the repository fixtures `testdata/baseline-values.yaml` and `testdata/baseline-deployment.yaml`, the release's supported NXS chart, release `prototype`, and namespace `default`
- **WHEN** the user runs `helmorph verify testdata/baseline-values.yaml --release-name prototype --reference testdata/baseline-deployment.yaml`
- **THEN** the command exits with code `0`, leaves `stdout` empty, and creates no verification output file

#### Scenario: Edited values change the replica count
- **GIVEN** the same reference and rendering context, and a copy of the baseline values with only `deployments.web.replicas` changed from `3` to `4`
- **WHEN** the user runs `helmorph verify` with the edited values
- **THEN** the command exits with a nonzero code, identifies `spec.replicas` in `stderr`, leaves `stdout` empty, and creates no verification output file

#### Scenario: Rendered resource set contains an additional resource
- **GIVEN** values that render the matching Deployment and an additional resource absent from the reference
- **WHEN** the user runs `helmorph verify` with those values
- **THEN** the command exits with a nonzero code, identifies the additional resource in `stderr`, leaves `stdout` empty, and creates no verification output file
