# Reconcile Shared Environment

## Why

The current workload probe reads environment entries from one main container per family. It cannot account for NXS `sharedEnvironment` opt-ins per container group or recover when local variables make the real workload render but the probe fails.

## What Changes
### Scope

- Reconcile inherited variables, imports and selected keys for main and init containers. Preserve compatible inheritance and restore entries for affected consumers when family changes are needed.
- Recover probe evidence when input variables shadow conflicting shared entries.
- Build on [Extract Base Values Logic](../extract-basevalues/proposal.md). Reuse the probe's governing-Service suppression from [Preserve StatefulSet Governing Services](../preserve-statefulset-governing-services/proposal.md) for StatefulSet coverage.

### Non-Goals

- Generate or rewrite `sharedEnvironment`, reconcile shared volume or mount lists, or correct mismatches after rendering the real workload.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

- `native-deployment-conversion`: Reconcile effective NXS environment inheritance while preserving the full render.

## Impact
### Users and Business Processes

Generated overlays can override family environment fields and restore individual entries where consumers need them.
