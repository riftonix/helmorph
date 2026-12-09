# Explanation

## Why Helmorph renders the chart

Different values can produce the same Deployment. Helmorph checks the rendered resources against the manifest rather than comparing values files. `convert` proposes native chart values and emits them only after verification. `verify` runs the same check on values you supply.

The rendered set must contain exactly the expected Deployment. YAML key order and top-level `status` do not affect the result; extra resources and reordered lists can cause a mismatch.

With base values, the same check applies to the combined render. The CUE rules in `internal/mapping` propose the NXS overlay, including overrides to disable inherited resources. Helmorph tries removing redundant overlay fields and keeps a removal only if the chart still renders the expected Deployment. Both commands use the same Helm render and comparison to decide whether the result matches.
