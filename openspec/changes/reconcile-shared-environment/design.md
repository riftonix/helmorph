# Reconcile Shared Environment Design

## Context
### Existing Technical Constraints

Family environment defaults apply to main containers. An opted-in init group can inherit shared settings independently. For `envFrom`, `envConfigmaps` and `envSecrets`, a nonempty family list replaces the corresponding source for main containers only; an explicit `[]` suppresses that source in both groups. Raw `env` map keys can differ from the variable names rendered via `tpl`.

## Component Changes
### Workload probes

Extend `internal/basevalues` to probe families with relevant shorthand references or opted-in shared settings even without other additive settings. Use the actual release context and a synthetic identity that cannot collide with base entries. Select the result by rendered identity. Capture evidence separately for the main and init groups present in the target family. Keep base ConfigMaps and Secrets disabled in the synthetic overlay and disable `generic.autoRolloutChecksums`; standard NXS shorthand references render independently of the referenced objects. Treat probe results as provisional when custom templates depend on probe-only settings or disabled resources.

On a probe render error for an opted-in family, retry once with one synthetic container per distinct set of input variable names for each group. Inject the names as literal list entries with placeholders so family contributions remain visible. Discard the injected entries by their local list positions. Use each result only for the matching group and name set. Retain local entries for shared names shadowed by placeholders, and carry confirmed volume, mount and annotation evidence for their existing consumers. On a second render failure, or on failure to decode or identify a rendered probe, keep unconfirmed entries local and retain evidence from other families. Do not retry solely for decode or identity failures.

### Environment candidates

Compare full entries and rendered order for each container. Keep maps for unambiguous local replacements and suppressions, and keep lists where needed for order, multiplicity or exact entry shape. Match a rendered variable to a raw map key only when unambiguous. Test local candidates before changing a family field.

For conflicting family variable definitions, try removing conflicting raw keys from the effective family block with `null`, clearing a blocking family list or map with `[]`, or narrowing the selected keys of the contributing ConfigMap or Secret. For a conflicting whole-source import, try an empty list on the corresponding family field. If an entire opted-in group needs none of the shared settings, or narrower adjustments cannot resolve the conflict, remove the group from `inheritSharedEnvironment`. Leave other families and `sharedEnvironment` intact.

Refresh evidence after changing family values. Restore entries from original targets for every affected consumer, keeping order, multiplicity and `valueFrom`. Consider applicable adjustments even when an opted-in probe failed, using the real render for acceptance. Verify each family adjustment and its dependent local edits together, including the real checksum annotations. Discard rejected edits together.

## Decisions
### Decision: Recover evidence before changing inheritance

A real container's variable can shadow duplicate shared entries that break an empty probe. Retrying with input names recovers evidence for imports without simulating Helm or keeping placeholder values in the overlay. At most two workload probe renders are needed per family and unchanged context.
