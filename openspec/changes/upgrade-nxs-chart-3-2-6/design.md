# Upgrade to NXS Universal Chart 3.2.6 Design

## Glossary and References
### References

- [NXS Universal Chart `v3.2.6` release](https://github.com/nixys/nxs-universal-chart/releases/tag/v3.2.6)
- [NXS chart values and rendering rules](https://github.com/nixys/nxs-universal-chart/blob/v3.2.6/README.md)

## Context
### Existing Technical Constraints

The OCI loader pins the name, tag and archive checksum and caches by resolved source. CLI help repeats the tag. Both commands use the embedded Helm SDK and share manifest normalization.

## Goals / Non-Goals
### Goals

Use one source for the supported chart and keep the release upgrade independent of conversion retry and inheritance changes.

## Component Changes
### OCI Loader and CLI

Move the official repository, chart name, supported tag and expected archive SHA-256 to `internal/ocichart/versions.go`. Use the same constants for source parsing, archive validation, CLI help and default-oriented tests. The official `3.2.6` archive has SHA-256 `17df499d3b2b680e1d1071ac69d36ec6b3d9fb8fed4da7e05f48a9f94b9086e0`. Keep the existing verification and cache path keyed by the selected tag.

### Workload Mapping and Verification

Extend `internal/mapping/rules/pod.cue` and `internal/mapping/rules/workloads.cue`. Emit the new fields only when supplied. Check boolean presence so `enableServiceLinks: false` is emitted, and keep the Pod and container restart policies separate. Continue using the existing list representations and per-resource `extraDeploy` path.

For inherited `replicas` and `enableServiceLinks`, let Helm render the effective values and use the existing comparison and fallback for an omitted input field. The schema rejects local `null`; emitting an explicit Kubernetes default also fails the existing equality check. An enabled chart-managed HPA makes the chart omit `spec.replicas`, so that case needs no conversion override.

Exercise corrected chart behavior using the pinned chart. Check batch `restartPolicy` in raw YAML with duplicate-key detection before decoding. Keep normalization and the bundled subchart mappings intact.

## Decisions
### Decision: Keep one supported chart descriptor

Use constants for the one supported chart instead of a table with inactive versions. Deriving help and default-oriented test inputs from the descriptor avoids drift across releases.

## Risks / Trade-offs

- `podManagementPolicy` is immutable on an existing StatefulSet. Container restart policies require cluster support for the selected container type. Render verification alone does not establish cluster API acceptance.
- Family `replicas` can now affect an externally scaled workload. Leave the count unset at both family and workload scope for that workload, or put the count on the workloads that need it instead of sharing the default.

## Migration Plan
### Backward Compatibility

Untagged sources resolve to the new chart. The new tag does not reuse the old cache entry. List-form values remain supported. Custom templates must handle absent `generic.volumes`, `generic.extraVolumes` and `generic.volumeMounts` when those keys are unset.

### Rollback

Use a Helmorph release pinned to `3.2.5` with the earlier compatible values and OCI source.
