# Native Deployment Conversion Delta Specification

## MODIFIED Requirements

### Requirement: Additive base-values subtraction for shared workload defaults
The system SHALL account for effective defaults from `generic`, `*General`, and `sharedEnvironment`. It SHALL omit confirmed inherited contributions when their omission preserves the normalized render, including matching annotations, and apply `inheritSharedEnvironment` separately to main and init containers. It SHALL leave arbitrary `generic` keys available to templates and SHALL NOT infer environment injection from them or generate new `sharedEnvironment` settings.

For environment differences, the system SHALL try local map replacements and null deletions for unambiguous keys and retain lists for order, repeated names and distinct empty, null and absent values. It SHALL also support clearing conflicting family `env` lists, suppressing conflicting raw keys in a family `env` map or replacing that map with `[]`, and narrowing keys selected by family `envsFromConfigmap` or `envsFromSecret`. For shared settings it SHALL support clearing a family whole-source list (`envFrom`, `envConfigmaps`, `envSecrets`) or removing the affected group from `inheritSharedEnvironment`. It SHALL restore required variables, `valueFrom` references and imports for all affected consumers while preserving order and multiplicity.

For inherited volume or mount lists, the system SHALL support changing a local list, narrowing or clearing a family list, and narrowing or clearing a `generic` list when the narrower adjustments are insufficient. Shared list changes SHALL preserve required entries and order across all affected workloads and both container groups.

The system SHALL verify the complete rendered set before accepting any adjustment. If the listed adjustments and supported native representations do not produce a match, the system SHALL follow the existing per-resource fallback and strict error behavior.

#### Scenario: Avoid duplicating base envFrom and volumeMounts
- **GIVEN** `--base-values` defining `deploymentsGeneral.envFrom` and `generic.extraVolumes` / `volumeMounts`, and an input Deployment whose container already contains those entries plus service-specific `env`
- **WHEN** the user runs `helmorph convert --base-values nxs.yaml`
- **THEN** the emitted overlay contains only the service-specific `env` without duplicating the inherited `envFrom`, `volumes`, or `volumeMounts`

#### Scenario: Suppress inherited hooksGeneral envFrom when absent from hook Jobs
- **GIVEN** `--base-values` setting `hooksGeneral.envFrom` and an input hook Job whose containers have no `envFrom`
- **WHEN** the user runs `helmorph convert --base-values nxs.yaml`
- **THEN** the emitted overlay sets `hooksGeneral.envFrom: []` so the rendered hook Job matches the input

#### Scenario: Account for shared environment only in opted-in container groups
- **GIVEN** shared `env` and `envFrom` and a family opting in only for init containers, which match the inherited settings in the input
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay does not repeat matching init entries and the main container renders its own variables without shared imports

#### Scenario: Retain shared imports only for init containers
- **GIVEN** both groups inherit a `public` ConfigMap import from `sharedEnvironment.envFrom`, but only init containers need it
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay narrows `inheritSharedEnvironment` to `[initContainers]`, the init containers import `public` once, and the main containers receive no import

#### Scenario: Restore an import for one Deployment while preserving shared variables
- **GIVEN** main containers inherit `MODE=prod` and an `envFrom` import of ConfigMap `public`, and both Deployments need `MODE` but only `web` needs the import
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay clears `deploymentsGeneral.envFrom` with `[]`, restores the import only for `web`, and retains shared `MODE` without restating it locally

#### Scenario: Override or suppress a family variable that shadows a shared variable
- **GIVEN** shared `env` sets `MODE=prod` and `REGION=east`, and the opted-in main group inherits family `env.REGION: west`
- **WHEN** the user converts with `--strict` and these base values, first with input `MODE=prod` followed by `REGION=north` and then with input `MODE=prod` only
- **THEN** the first overlay uses local `env: {REGION: north}` and the second uses `env: {REGION: null}`, and each merged render matches its input without exposing `REGION=east`

#### Scenario: Preserve a local variable before an overridden family map key
- **GIVEN** family `env` is `{REGION: west}`, `web` needs `MODE=prod` before `REGION=north`, and `worker` needs only `REGION=west`
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay suppresses the family contribution for `REGION`, restores the required entries locally, and both Deployments render in order without duplicate variables

#### Scenario: Replace a variable contributed by a family list
- **GIVEN** family `env` is a list containing only `REGION=west`, and the only Deployment needs just `REGION=north` in its main container
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay clears the family `env` list with `[]` and sets `REGION=north` locally, rendering exactly one `REGION`

#### Scenario: Different Deployments require different subsets of a shared list
- **GIVEN** both groups inherit shared `MODE=prod` followed by `OLD=1`, the `web` main container needs only `MODE`, and the `worker` main container and `web` init container need both
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay retains inheritance for init containers only and restores the main containers' entries locally, without changing the shared list or rendering extra variables

#### Scenario: Remove a selected key for only one consumer
- **GIVEN** main containers inherit a selected ConfigMap or Secret key through `sharedEnvironment` and a whole-source `envFrom` import, and only `worker` needs the selected key but both need the import
- **WHEN** the user converts with `--strict` and these base values
- **THEN** only `worker` renders the original `valueFrom` reference, both containers render the import once, and the shared defaults are unchanged

#### Scenario: Keep environment entries that require a list
- **GIVEN** an otherwise natively reproducible container with repeated variable names and distinct entries with `value: null`, `value: ""` and an omitted `value`
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the overlay uses an `env` list and preserves the original order, multiplicity and presence of each value

#### Scenario: Account for chart-rendered generic settings
- **GIVEN** base `generic` settings that contribute rendered defaults, including Helm expressions, and an unrelated key the chart does not consume
- **WHEN** the user converts an input workload matching those defaults
- **THEN** the overlay does not repeat the matching defaults or infer environment settings from the unused key

#### Scenario: Retain a family volume and mount list item for only one Deployment
- **GIVEN** family volume and mount lists supply only `cache` and `/cache`, and only `worker` needs `cache` with a mount in its main container but not its init container
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay clears both family lists with `[]`, restores the volume and mount only where needed on `worker`, and leaves `generic` unchanged

#### Scenario: Preserve another family's consumers when generic lists must change
- **GIVEN** generic lists supply only `cache` and `/cache` to a Deployment and a Job, but only the Job needs the volume and both main and init mounts
- **WHEN** the user converts with `--strict` and these base values
- **THEN** the overlay clears both generic lists and restores the volume and mounts for the Job, preserving both native workloads exactly

## ADDED Requirements

### Requirement: Recover native conversion from incomplete inheritance evidence
Failure to render or inspect an isolated workload SHALL NOT by itself cause failure or fallback. If the real containers override conflicting shared variables, conversion SHALL still account for inherited imports, volumes and mounts. Conversion SHALL support removing redundant local list contributions and suppressing unambiguous inherited map entries based on a successful real render. These corrections SHALL preserve order and multiplicity and SHALL be accepted only on a full normalized match. Independently verified workloads SHALL remain native when another resource needs fallback and conversion can verify the rebuilt set.

#### Scenario: Clear an inherited list despite conflicting shared variables
- **GIVEN** main containers opt into two shared `env` entries named `REGION` and one `envFrom` import of ConfigMap `public`, and `deploymentsGeneral.extraVolumes` supplies `cache` as a list
- **AND** the only input Deployment has `REGION=north`, imports `public` once, and needs no volumes
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the overlay clears `deploymentsGeneral.extraVolumes` with `[]`, keeps the local `REGION` override and does not repeat the `public` import

#### Scenario: Correct an extra import and unwanted inherited maps together
- **GIVEN** an isolated workload cannot confirm inheritance, the base supplies a `public` import and generic maps for `cache` and `/cache`, and the native render duplicates the import
- **AND** the input needs one `public` import and neither the volume nor the mount in either container group
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the verified overlay omits the redundant import, suppresses the map entries at the local scopes, and renders the input without fallback

#### Scenario: Preserve intentional repeated imports
- **GIVEN** shared defaults supply one `public` import and the input needs `public`, `public`, then `other`
- **WHEN** the user converts with these base values
- **THEN** the merged render contains both occurrences of `public` followed by `other`, and no additional import

#### Scenario: Keep a corrected Deployment native when another requires fallback
- **GIVEN** inheritance could not be confirmed in isolation and the real render adds an unwanted map volume `cache` to both `web` and `worker`
- **AND** suppressing `cache` reproduces `web` exactly while `worker` still differs because the native render omits explicit `stdin: false`
- **WHEN** the user runs `helmorph convert --base-values base.yaml`
- **THEN** `web` stays native without `cache`, only `worker` falls back with `stdin: false`, and `stderr` reports fallback only for `worker`
- **AND** the same conversion with `--strict` fails with empty `stdout`

#### Scenario: Preserve original fields in a fallback workload
- **GIVEN** a Deployment uses `hostNetwork: true` or explicit `stdin: false`, and its environment, mounts and volumes match base defaults
- **WHEN** the user converts with these base values and native mapping or rendering cannot reproduce the Deployment
- **THEN** the fallback manifest retains the original fields, environment, mounts and volumes, and only accepted fallback decisions are reported
