# Deployment Values Verification Delta Specification

## MODIFIED Requirements

### Requirement: Layered base values for verification
The system SHALL accept zero or more repeatable `--base-values` flags on `helmorph verify`, each pointing to one YAML values file. It SHALL merge the base files left-to-right and then merge the positional values file on top. Maps SHALL merge recursively; later scalars, lists and values of another type SHALL replace earlier values. An explicit `null` SHALL replace the earlier user-layer value and remain present for Helm chart-default coalescing, unless a later user layer replaces it. The system SHALL validate the coalesced values, render with any surviving nulls, and compare the full normalized resource set with the reference.

#### Scenario: Verify overlay against multiple base values files in order
- **GIVEN** `base1.yaml` setting `defaultImage: nginx` and `defaultImageTag: "1.26.0"`, `base2.yaml` overriding `defaultImageTag: "1.27.5"`, `values.yaml` defining only `deployments.web.replicas: 3` and `deployments.web.containers.app: {}`, and a reference Deployment named `prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --base-values base1.yaml --base-values base2.yaml --release-name prototype --reference deployment.yaml`
- **THEN** the command merges `base1.yaml`, `base2.yaml` and `values.yaml` in order, verifies the normalized render, exits with code `0`, and leaves `stdout` empty

#### Scenario: Detect mismatch when base values order changes effective values
- **GIVEN** the same layers and a reference expecting `nginx:1.27.5`
- **WHEN** the user runs `helmorph verify values.yaml --base-values base2.yaml --base-values base1.yaml --release-name prototype --reference deployment.yaml`
- **THEN** the command exits with a nonzero code, reports the `spec.template.spec.containers[0].image` mismatch on `stderr`, and leaves `stdout` empty

#### Scenario: Reject extra resource from base values when not disabled in values
- **GIVEN** `base.yaml` defining an extra enabled `services.api` resource, `values.yaml` not disabling it, and a reference containing only Deployment `prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --base-values base.yaml --release-name prototype --reference deployment.yaml`
- **THEN** the command exits with a nonzero code, identifies the unexpected Service on `stderr`, and leaves `stdout` empty

#### Scenario: Accept verification when overlay disables extra base resource
- **GIVEN** `base.yaml` defining `services.api`, `values.yaml` disabling it with `services.api.disabled: true`, and a reference containing only Deployment `prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --base-values base.yaml --release-name prototype --reference deployment.yaml`
- **THEN** the command verifies the merged render, exits with code `0`, and leaves `stdout` empty

#### Scenario: Reject unreadable or malformed base values
- **GIVEN** a `--base-values` path that does not exist or contains invalid YAML
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code, reports the base-values error on `stderr`, and leaves `stdout` empty

#### Scenario: Verify authored scoped null overrides
- **GIVEN** base values supply a family `env.REGION: west` and generic map entries for `cache`, `data` and the `/cache` mount, and an authored overlay suppresses `REGION`, `cache` and `/cache` with null entries at the workload or container scope
- **WHEN** the user verifies these layers against the reference retaining `data` and omitting the suppressed entries
- **THEN** verification succeeds with empty `stdout`
- **AND** removing only the `env.REGION` override causes verification to report the container environment difference

#### Scenario: Replace an explicit null in a later user layer
- **GIVEN** a base layer defines a local mount, and a second base layer sets the same key to `null`
- **WHEN** the user verifies an overlay defining a replacement mount at that key against a reference containing the replacement
- **THEN** verification succeeds with the replacement mount and no fields carried over from the original entry
