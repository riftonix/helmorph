# Helmorph

Converts plain Kubernetes manifests into values.yaml for a universal Helm chart (appchart / nxs-universal-chart).

Helmorph reads a set of kubectl manifests, generates chart values, and verifies the result by rendering the target chart with the generated values and comparing the rendered resource set against the input.

Start with the [prototype tutorial](docs/tutorials/README.md) or browse the [documentation](docs/README.md).

## Design direction

The diagram below shows the conversion pipeline. Helmorph converts multi-resource Kubernetes manifests and `helm get all` releases to verified `nxs-universal-chart` `3.2.6` values with automatic `extraDeploy` fallback ([CLI reference](docs/reference/README.md)).

```mermaid
flowchart TD
    input["kubectl manifests"]
    normalize["normalize (resource identity, API defaults, status stripped)"]
    mapping["native mapping (versioned rules, one set per exact chart version)"]
    renderDiff["render + diff"]
    fallback["whole-resource extraDeploy fallback (when allowed)"]
    optimizers["render-verified optimizers (common images, env, resources → *General, generic)"]
    finalCheck["schema validation + final render + diff"]
    output["values.yaml"]

    input --> normalize --> mapping --> renderDiff
    renderDiff --> fallback
    renderDiff --> optimizers --> finalCheck --> output
```

The Helm renderer is the source of truth for every stage. Mapping, optimization, and minimization only propose changes to `values.yaml`; a change is accepted only if the re-rendered resource set still matches the input (or the expected set when base values are used), otherwise it is rolled back.
