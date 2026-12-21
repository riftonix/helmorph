# Deployment Values Verification Delta Specification

## MODIFIED Requirements

### Requirement: Strict verification of the full rendered resource set
The system SHALL merge `--base-values` beneath the positional values file, evaluate `Chart.yaml` subchart conditions on an isolated chart copy like `helm template`, validate active chart schemas, and render offline. It SHALL compare rendered and reference sets using shared normalization (runtime fields, NXS metadata labels never on selectors, empty collections, release-scoped resource and workload template `namespace`, and NXS defaults).

#### Scenario: Ignore only the supported structural differences
- **GIVEN** a multi-resource reference differing from the rendered set only in YAML key order, runtime cluster metadata, legacy chart labels on resource/pod metadata, empty collections, redundant release-scoped workload template `namespace`, or NXS-unavoidable K8s defaults
- **WHEN** the system compares the reference with the rendered resource set
- **THEN** the comparison reports a match

#### Scenario: Honor Chart.yaml subchart enabled conditions during verification
- **GIVEN** values defining `nuc-native-gateway.httpRoutes.payments-api` with `nuc-native-gateway.enabled: false` (or omitted), or `nuc-victoria-metrics.vmServiceScrapes.payments-metrics` with `nuc-victoria-metrics.enabled: false` (or omitted), and a reference manifest containing the corresponding resource
- **WHEN** the user runs `helmorph verify`
- **THEN** the disabled subchart renders no resource, and verification fails reporting the missing resource

#### Scenario: Detect selector drift despite metadata label normalization
- **GIVEN** a reference Deployment with `spec.selector.matchLabels` `{app: prototype}` and values that render default NXS selector labels
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code and reports the `spec.selector.matchLabels` mismatch on `stderr`

#### Scenario: Reject values that violate the chart schema
- **GIVEN** a values file that violates the root or an enabled subchart schema
- **WHEN** the user runs `helmorph verify` with otherwise valid inputs
- **THEN** the command exits with a nonzero code, reports the validation error on `stderr`, and leaves `stdout` empty
