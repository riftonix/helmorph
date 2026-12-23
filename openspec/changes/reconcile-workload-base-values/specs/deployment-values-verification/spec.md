# Deployment Values Verification Delta Specification

## MODIFIED Requirements

### Requirement: Layered base values for verification
The system SHALL accept repeatable `--base-values` YAML files on `helmorph verify` and merge them left-to-right, with the positional values file last. It SHALL merge maps recursively and replace earlier values with later scalars, lists or values of another type. An explicit `null` SHALL replace the earlier user-layer value and remain present for Helm's chart-default coalescing. The system SHALL validate the coalesced values, render with any surviving nulls, and compare the full normalized resource set.

#### Scenario: Verify overlay against multiple base values files in order
- **GIVEN** `base1.yaml` setting `defaultImage: nginx` and `defaultImageTag: "1.26.0"`, `base2.yaml` overriding `defaultImageTag: "1.27.5"`, `values.yaml` defining only `deployments.web.replicas: 3` and `deployments.web.containers.app: {}`, and a reference Deployment `prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base1.yaml --base-values base2.yaml --reference deployment.yaml`
- **THEN** the command merges `base1.yaml`, then `base2.yaml`, then `values.yaml`, validates and renders the merged result, confirms normalized equality with the reference, exits with code `0`, and leaves `stdout` empty

#### Scenario: Detect mismatch when base values order changes effective values
- **GIVEN** the same `base1.yaml`, `base2.yaml`, `values.yaml`, and reference Deployment `prototype-web` expecting `nginx:1.27.5`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base2.yaml --base-values base1.yaml --reference deployment.yaml`
- **THEN** `base1.yaml` overrides `base2.yaml` to `1.26.0`, the command exits with a nonzero code, reports the `spec.template.spec.containers[0].image` mismatch on `stderr`, and leaves `stdout` empty

#### Scenario: Reject extra resource from base values when not disabled in values
- **GIVEN** `base.yaml` defining an extra enabled `services.api` resource, `values.yaml` not disabling `services.api`, and a reference containing only `Deployment/prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base.yaml --reference deployment.yaml`
- **THEN** the command exits with a nonzero code, identifies the unexpected `Service` resource on `stderr`, and leaves `stdout` empty

#### Scenario: Accept verification when overlay disables extra base resource
- **GIVEN** `base.yaml` defining `services.api`, `values.yaml` disabling it (`services.api.disabled: true`) and defining `deployments.web`, and a reference containing only `Deployment/prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base.yaml --reference deployment.yaml`
- **THEN** the command exits with code `0` and leaves `stdout` empty

#### Scenario: Reject unreadable or malformed base values
- **GIVEN** a `--base-values` path that does not exist or contains invalid YAML
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code, reports the base values error on `stderr`, and leaves `stdout` empty

#### Scenario: Verify scoped null overrides in a serialized overlay
- **GIVEN** base layers supply `deploymentsGeneral.env.REGION: west`, generic map volumes `cache` and `data`, and mount `/cache`
- **AND** the serialized conversion overlay sets `deployments.web.volumes.cache`, `deployments.web.containers.app.env.REGION` and `deployments.web.containers.app.volumeMounts["/cache"]` to `null`
- **WHEN** the user verifies the overlay and original base layers against the reference containing only `data` and no `REGION` or `/cache`
- **THEN** verification succeeds with empty `stdout`
- **AND** removing only the `env.REGION` override causes a verification error identifying the container environment difference
