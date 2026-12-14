# Deployment Values Verification Delta Specification

## MODIFIED Requirements

### Requirement: Strict verification of the full rendered resource set
The system SHALL merge `--base-values` beneath the positional values file, evaluate `Chart.yaml` subchart dependency conditions on an isolated chart copy identically to `helm template`, validate active chart schemas, and render offline. It SHALL compare rendered and reference sets using shared normalization (stripping runtime fields, ignoring NXS-forced metadata labels never on selectors, and normalizing empty collections, release-scoped namespace, and NXS defaults).

#### Scenario: Ignore only the supported structural differences
- **GIVEN** a multi-resource reference differing from the rendered set only in YAML key order, runtime cluster metadata, legacy chart labels on resource/pod metadata, empty collections, or NXS-unavoidable K8s defaults
- **WHEN** the system compares the reference with the rendered resource set
- **THEN** the comparison reports a match

#### Scenario: Honor Chart.yaml subchart enabled conditions during verification
- **GIVEN** values defining `nuc-native-gateway.httpRoutes.payments-api` with `nuc-native-gateway.enabled: false` (or omitted) and a reference manifest containing `HTTPRoute/payments-api`
- **WHEN** the user runs `helmorph verify`
- **THEN** the disabled `nuc-native-gateway` subchart renders no `HTTPRoute`, and verification fails reporting missing `HTTPRoute/payments-api`

#### Scenario: Detect selector drift despite metadata label normalization
- **GIVEN** a reference Deployment with `spec.selector.matchLabels` `{app: prototype}` and values that render default NXS selector labels
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code and reports the `spec.selector.matchLabels` mismatch on `stderr`

#### Scenario: Reject values that violate the chart schema
- **GIVEN** a values file that violates the root or an enabled subchart schema
- **WHEN** the user runs `helmorph verify` with otherwise valid inputs
- **THEN** the command exits with a nonzero code, reports the validation error on `stderr`, and leaves `stdout` empty
