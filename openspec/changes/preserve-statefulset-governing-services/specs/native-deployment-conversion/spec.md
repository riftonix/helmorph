# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Preserve the input Service set for native StatefulSets
The system SHALL convert an otherwise reproducible StatefulSet natively when its governing Service is absent from the input, with or without declared container ports. It SHALL preserve `spec.serviceName` and suppress automatic creation of the absent Service. When only the governing Service name is incompatible with the effective prefix, the system SHALL use `releasePrefix: "-"` if this reproduces the full set and the base has no explicit nonempty `releasePrefix`. It SHALL preserve a matching input Service exactly once and leave unrelated Services unchanged. These rules SHALL apply with and without `--base-values` in normal and strict modes.

#### Scenario: Convert a StatefulSet without ports or a governing Service
- **GIVEN** release `prototype` and a StatefulSet `prototype-db` with `spec.serviceName: prototype-db`, no container ports, no input Service, and no base values
- **WHEN** the user runs `helmorph convert --strict --release-name prototype`
- **THEN** the overlay contains `statefulSets.db` and `services.db.disabled: true`, and renders only the original StatefulSet without `extraDeploy`

#### Scenario: Suppress a governing Service with a distinct name
- **GIVEN** StatefulSet `prototype-db` has `spec.serviceName: prototype-storage` and a container port `5432`, and the only input Service is `prototype-api`
- **WHEN** the user runs `helmorph convert --release-name prototype`
- **THEN** the overlay sets `services.storage.disabled: true`, preserves `prototype-api`, and renders the original StatefulSet without an additional Service or a fallback diagnostic

#### Scenario: Preserve an unprefixed external Service name on a prefixed StatefulSet
- **GIVEN** StatefulSet `prototype-db` with `spec.serviceName: storage`, no input Service and no explicit base prefix
- **WHEN** the user runs `helmorph convert --strict --release-name prototype`
- **THEN** the overlay sets `releasePrefix: "-"`, `statefulSets.prototype-db.serviceName: storage` and `services.storage.disabled: true`
- **AND** the render contains only StatefulSet `prototype-db` with `spec.serviceName: storage`

#### Scenario: Respect an explicit prefix that cannot reproduce the external Service name
- **GIVEN** a StatefulSet `prototype-db` with `spec.serviceName: storage` and base values setting `releasePrefix: prototype`
- **WHEN** the user runs `helmorph convert --strict --release-name prototype --base-values base.yaml`
- **THEN** the command reports the naming mismatch on `stderr`, exits nonzero and leaves `stdout` empty

#### Scenario: Keep an explicit governing Service enabled
- **GIVEN** a StatefulSet and its natively representable governing Service are both in the input, and the corresponding base Service is disabled
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the merged values render the StatefulSet and the matching Service exactly once each without `extraDeploy`

#### Scenario: Preserve the default Service name over a conflicting base value
- **GIVEN** StatefulSet `prototype-db` refers to `prototype-db`, but base `statefulSets.db.serviceName` specifies `old`, and there is no input Service
- **WHEN** the user runs `helmorph convert --strict --release-name prototype --base-values base.yaml`
- **THEN** the overlay retains `spec.serviceName: prototype-db` in the render and neither Service is rendered

#### Scenario: Keep a governing Service represented by fallback
- **GIVEN** an otherwise reproducible StatefulSet and its governing Service, and the Service has a field that requires `extraDeploy`
- **WHEN** the user runs `helmorph convert` without `--strict`
- **THEN** the StatefulSet remains native, and the render contains the governing Service exactly once through `extraDeploy`
