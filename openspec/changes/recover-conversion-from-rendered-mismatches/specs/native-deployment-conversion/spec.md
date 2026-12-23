# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Recover native conversion from incomplete inheritance evidence
Failure to render or inspect an isolated workload SHALL NOT by itself cause conversion to fail or fall back. When a decoded candidate contains excess environment, import, volume or mount entries, the system SHALL support removing redundant local contributions and suppressing unambiguous inherited map entries where scoped overrides are available. It SHALL preserve order and multiplicity for each workload and each main and init container. It SHALL accept a corrected overlay only when the full normalized set matches. When another resource still requires fallback, conversion SHALL keep recoverable workloads native if the rebuilt set with fallback for the remaining failures verifies. The system SHALL retain original fields and report fallback only for resources emitted under `extraDeploy`.

#### Scenario: Suppress an unwanted map entry absent from the overlay
- **GIVEN** a probe cannot confirm inheritance, a generic map supplies `cache`, and the input Deployment needs no `cache` volume
- **WHEN** the user converts with those base values, in either normal or strict mode
- **THEN** the native overlay suppresses `cache` locally and the Deployment renders without `cache` or fallback

#### Scenario: Correct a duplicate import and unwanted inherited maps together
- **GIVEN** a probe cannot confirm inheritance, the base supplies one `public` import and generic maps for `cache` and `/cache`, and the native render duplicates the import
- **AND** the input needs one `public` import and neither `cache` nor `/cache` in either container group
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay omits the redundant import, suppresses the volume and mounts locally and renders the input natively

#### Scenario: Preserve intentional repeated imports
- **GIVEN** the base supplies one `public` import and the input needs `public`, `public`, then `other`
- **WHEN** the user converts with those base values
- **THEN** the merged render preserves exactly those occurrences in input order

#### Scenario: Keep a corrected Deployment native when another requires fallback
- **GIVEN** an isolated workload probe cannot confirm inheritance and both `web` and `worker` render an unwanted inherited map volume `cache`
- **AND** suppressing `cache` reproduces `web`, while native rendering still omits the explicit `stdin: false` of `worker`
- **WHEN** the user converts with those base values
- **THEN** `web` remains native without `cache`, only `worker` falls back with `stdin: false`, and `stderr` reports only that fallback
- **AND** the same conversion in strict mode fails with empty `stdout`

#### Scenario: Reconcile an inherited list after recovering probe evidence
- **GIVEN** main containers inherit two shared variables named `REGION`, one `public` import and a family volume list supplying only `cache`
- **AND** the input needs `REGION=north`, one `public` import and no volumes
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay clears the family volume list, retains the local `REGION` override and does not repeat the `public` import

#### Scenario: Reject a correction with an unresolved mismatch in strict mode
- **GIVEN** removing a redundant import leaves a mismatch that no native alternative can resolve
- **WHEN** the user converts with `--strict`
- **THEN** the command reports a diagnostic on `stderr` and leaves `stdout` empty

#### Scenario: Preserve original fields in a fallback workload
- **GIVEN** a workload uses `hostNetwork: true` or explicit `stdin: false` and has environment, mounts and volumes that match base defaults
- **WHEN** the user converts in normal mode and native mapping or rendering cannot reproduce the workload
- **THEN** the fallback manifest retains the original fields, environment, mounts and volumes
