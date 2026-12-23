# Preserve StatefulSet Governing Services Design

## Context
### Existing Technical Constraints

The chart defaults an omitted values `serviceName` to the StatefulSet key. The presence of `services[serviceKey]` prevents automatic Service generation. A `disabled: true` entry also prevents the explicit Service template from rendering. Without that key the automatic Service requires at least one container port.

## Goals / Non-Goals
### Goals

Make governing Service decisions before the first full render and use the same mapping and verification path for every naming attempt.

## Component Changes
### Governing Service Keys and Suppression

Resolve `spec.serviceName` using the effective naming context of the StatefulSet. When the input names the default Service and a same-path base entry would supply a different `serviceName`, emit the StatefulSet key explicitly. After mapping all resources and applying base disablement, check whether a native Service provides the same rendered identity in the release namespace. Keep that mapping, including explicit re-enablement. Otherwise add `services.<serviceKey>.disabled: true`, reusing a base or overlay disablement if present. A Service in `extraDeploy` is rendered separately. A same-name Service in another namespace does not satisfy this reference.

Recompute Service keys and suppression whenever the mapping, naming context, or fallback set changes, including isolated renders. In the synthetic StatefulSet probe, disable the synthetic governing Service key in the probe overlay so it can render without ports. Select the synthetic key without colliding with base entries and keep all synthetic keys out of the output.

### Naming Retries and Verification

Treat a governing Service prefix error as retryable before returning a strict mapping error or committing a fallback. Keep the existing resource-name prefix selection and `nameOverride` inference. If the effective prefix is nonempty and the original base does not specify a nonempty `releasePrefix`, try `releasePrefix: "-"`. Also try combining it with the inferred `nameOverride` when applicable. Visit each distinct naming context once for the current native resource set.

Probe and map against a copy of the base with the trial naming values applied. Remap all keys, references and disablements, carry the trial settings into the overlay, and verify the complete set against the original base. Restore the original diagnostics on rejection. Run ordinary pruning and final verification on the accepted result. Both normal and strict mode use these same attempts; fallback is available only in normal mode.

## Decisions
### Decision: Suppress automatic generation in the converter

The chart's `services` entry expresses the intended output directly. Handling the side effect before render also covers a missing-port error, where there is no decoded Service to compare after rendering.

## Risks / Trade-offs

An unprefixed attempt changes keys across the release, so base entries and their template references can behave differently. Full-set verification is required before keeping the trial settings.
