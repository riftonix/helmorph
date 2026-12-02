# Explanation

## Why Helmorph renders the chart

Different values can produce the same Deployment. Helmorph checks the rendered resources against the manifest rather than comparing values files. `convert` proposes native chart values and emits them only after verification. `verify` runs the same check on values you supply.

The rendered set must contain exactly the expected Deployment. YAML key order and top-level `status` do not affect the result; extra resources and reordered lists can cause a mismatch.
