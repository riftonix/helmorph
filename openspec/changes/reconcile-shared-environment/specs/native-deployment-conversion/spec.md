# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Reconcile inherited workload environment
The system SHALL account for effective NXS environment defaults from `*General` and `sharedEnvironment` separately for each main and init container. It SHALL leave arbitrary `generic` values available to templates and SHALL NOT infer environment injection from unused keys or generate new `sharedEnvironment` settings. It SHALL preserve existing inheritance where compatible and support local map replacements and suppressions, using lists where required for order, repeated names, or distinct absent, empty and null values.

When local forms are insufficient, the system SHALL support clearing conflicting family `env` lists, suppressing conflicting family map keys or replacing the family map with `[]`, narrowing keys selected by family `envsFromConfigmap` or `envsFromSecret`, clearing whole-source family lists (`envFrom`, `envConfigmaps`, `envSecrets`), and narrowing group opt-ins. It SHALL restore required entries, order, multiplicity and `valueFrom` references for all affected containers and verify the full normalized resource set before accepting an overlay. If the listed native alternatives cannot reproduce the input, the system SHALL use the existing fallback or strict error behavior.

#### Scenario: Respect group-specific opt-in
- **GIVEN** the workload family opts in only for init containers and the input init containers match the shared variables and imports
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay does not repeat matching init entries, and main containers retain their local environment without the shared imports

#### Scenario: Keep shared imports for init containers only
- **GIVEN** both groups inherit a `public` ConfigMap import but only init containers need it
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the generated overlay retains inheritance only for init containers and the merged render contains the import exactly where needed

#### Scenario: Restore an import for one Deployment while keeping shared variables
- **GIVEN** main containers inherit `MODE=prod` and one `public` import, both `web` and `worker` need `MODE=prod`, and only `web` needs the import
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay clears `deploymentsGeneral.envFrom` with `[]`, restores the import only for `web`, and does not restate shared `MODE`

#### Scenario: Override or suppress a family variable that shadows a shared variable
- **GIVEN** shared `env` defines `MODE=prod` and `REGION=east` and the family map defines `REGION=west`
- **WHEN** the user converts with `--strict`, first with input `MODE=prod` followed by `REGION=north` and then with input `MODE=prod` only
- **THEN** the first overlay uses `env: {REGION: north}` and the second uses `env: {REGION: null}`, reproducing each input without exposing `REGION=east`

#### Scenario: Preserve a local variable before a family map entry
- **GIVEN** a family map supplies `REGION=west`, `web` needs `MODE=prod` before `REGION=north`, and `worker` needs only `REGION=west`
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay suppresses the family contribution and restores the local entries so both workloads render in order without duplicates

#### Scenario: Replace a variable from a family list
- **GIVEN** a family list supplies only `REGION=west` and the input requires `REGION=north`
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay clears the family list and supplies `REGION=north` locally, rendering one `REGION` variable

#### Scenario: Preserve different subsets across main and init containers
- **GIVEN** both groups inherit `MODE=prod` followed by `OLD=1`, the main container of `web` needs only `MODE`, and the main container of `worker` and the init container of `web` need both entries
- **WHEN** the user converts with `--strict` and those base values
- **THEN** the overlay retains `inheritSharedEnvironment` only for init containers and restores the required entries in the main containers without changing the shared defaults

#### Scenario: Preserve a selected key only for consumers that need it
- **GIVEN** main containers inherit a selected ConfigMap or Secret key and a whole-source import, and only `worker` needs the selected key while both need the import
- **WHEN** the user converts with `--strict` and those base values
- **THEN** only `worker` renders the selected `valueFrom` reference and each container renders the import once

#### Scenario: Keep entries that require an environment list
- **GIVEN** an otherwise reproducible workload with repeated variable names and entries whose `value` is omitted, empty or null
- **WHEN** the user converts with `--strict`
- **THEN** the overlay uses a list and reproduces the exact order, multiplicity and entry shape

#### Scenario: Preserve a shared import when real containers shadow conflicting variables
- **GIVEN** main containers inherit two list entries named `REGION` and one `public` import, and the input has `REGION=north` and one `public` import
- **WHEN** the user converts with `--strict` and those base values
- **THEN** conversion remains native, the generated overlay preserves the local `REGION` override without restating `public`, and the merged render contains each once

#### Scenario: Use rendered generic settings without inferring environment injection
- **GIVEN** base `generic` values contribute templated workload defaults and include an unrelated key the chart does not consume
- **WHEN** the user converts a workload matching those rendered defaults
- **THEN** the overlay does not restate the matching defaults or infer environment settings from the unused key
