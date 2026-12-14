# OCI Chart Resolution Delta Specification

## MODIFIED Requirements

### Requirement: Reuse the verified local chart archive
The system SHALL share a persistent per-user cache across `convert` and `verify`, reusing verified archives without contacting the registry. On a cache miss or corrupt archive, it SHALL deduplicate concurrent downloads per cache path across goroutines and processes so only one registry fetch occurs, while preventing partial archives from being exposed as valid entries.

#### Scenario: Verify offline after converting online
- **GIVEN** conversion populated a valid archive for a source
- **WHEN** verification needs the chart under the same user and selects the same resolved source, even from a different working directory with the registry unreachable
- **THEN** it renders with the cached archive without making a registry request

#### Scenario: Deduplicate concurrent cold-cache fetches across callers
- **GIVEN** an empty chart cache and multiple concurrent `Loader.Load` calls (including separate `*Loader` instances or parallel processes) targeting the same resolved OCI source
- **WHEN** all callers request the chart simultaneously
- **THEN** only one registry pull is executed, the verified archive is written atomically to the cache, and all callers succeed using that cached archive

#### Scenario: Select a different source with a warm cache
- **GIVEN** the default source is cached and the explicitly selected mirror is not
- **WHEN** the user supplies that mirror via `--chart-source`
- **THEN** the command fetches from the mirror and does not use the default source's cache entry

#### Scenario: Recover from a corrupt cache entry
- **GIVEN** the selected source's cached archive fails verification
- **WHEN** either command needs the chart
- **THEN** it attempts to fetch a replacement from the selected source and renders only if the replacement passes verification

#### Scenario: A cache miss cannot be resolved
- **GIVEN** the cache lacks a valid archive for the selected source
- **WHEN** retrieval is interrupted, the registry is unreachable, or the archive cannot be saved to the cache
- **THEN** the command exits with a nonzero code, reports the failure on `stderr`, leaves `stdout` empty, and leaves no partial archive that a later command can use
