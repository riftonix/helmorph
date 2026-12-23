# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Reconcile inherited volume and mount lists
When inherited volume or mount lists prevent a native match, the system SHALL try same-path local changes before narrowing or clearing the contributing family lists. It SHALL narrow or clear a contributing `generic` list only when narrower changes cannot reproduce the input. It SHALL restore required entries for all affected workloads and both container groups, preserving order and multiplicity. It SHALL accept the shared and local edits only when the full normalized render matches. If the supported alternatives do not verify, it SHALL follow the existing fallback and strict error behavior.

#### Scenario: Restore a family list entry only for workloads that need it
- **GIVEN** family lists supply `cache` and `/cache`, only `worker` needs `cache`, and only its main container needs `/cache`
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay clears the two family lists with `[]`, restores entries only where needed, leaves `generic` unchanged, and reproduces both workloads

#### Scenario: Preserve another family's consumers when a generic list must change
- **GIVEN** generic lists supply `cache` and `/cache` to a Deployment and a Job, and only the Job needs them, with the mount in both container groups
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay clears the two generic lists, restores the entries for the Job and its two groups, and reproduces both workloads natively

#### Scenario: Preserve compatible entries in a contributing family list
- **GIVEN** a family volume list supplies `data` followed by `cache`, and all input workloads need `data` but none needs `cache`
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay retains `data` in the family list and each workload renders it exactly once without `cache`
