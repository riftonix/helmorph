# Verify Layered Null Overrides Design

## Context
### Existing Technical Constraints

`mergeValueMaps` in `internal/helmorph/values.go` already preserves explicit `nil` and lets a later user layer replace it. `renderMap` passes the merged values to Helm, which coalesces chart defaults and validates the result before rendering. A surviving null map entry can suppress a broader NXS map contribution.

## Decisions
### Decision: Exercise the current CLI path with authored values

Reuse the existing merge unit tests. Use authored base layers and overlays on the supported chart to check scoped overrides, removal of a chart-defaulted key, and replacement by a later layer. Keep the shared merge and render paths intact. Test converter-generated YAML against its original base layers in the changes that generate the overrides.
