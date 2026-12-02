# Native Deployment Conversion Prototype Design

## Glossary and References

- The [Helmorph README](../../../../README.md) describes render-based verification. Section 12 of `nxs-convert-architecture.md` describes the original scenario for testing CUE and the Helm SDK together.
- [NXS v3.2.0 Chart.yaml](https://github.com/nixys/nxs-universal-chart/blob/v3.2.0/Chart.yaml) declares the chart and dependency versions. The [Deployment template](https://github.com/nixys/nxs-universal-chart/blob/v3.2.0/templates/workloads/deployment.yml) shows how the name, namespace, labels, selector, and `progressDeadlineSeconds` are generated.

## Context

The repository does not yet have a Go module. The existing CI expects the entry point at `./cmd/helmorph`. Confirm the rendering behavior against the packaged chart, including the output of the shared `nuc-common` templates, as outlined in the [proposal](proposal.md).

## Goals / Non-Goals

### Goals

Verify that CUE and the Helm SDK work together with a real chart archive, then exercise the same flow through the CLI, from reading the input YAML to emitting verified values.

### Non-Goals

A generic mapping engine interface, a rule registry, and an extensible pipeline are out of scope. Functions for loading, conversion, and verification are sufficient for a single scenario.

## Architecture and Component Boundaries

1. Go loads the local chart archive, checks the name and version in the chart metadata, parses the input YAML into an unstructured object, and checks whether the input is supported. It retains the full input object for comparison.
2. A single hand-written `.cue` rule embedded in the binary takes the input Deployment and produces a concrete values entry with `replicas` and a container keyed by name. Confirm the split into `image` and `imageTag` by rendering the chart. Go places the result under `deployments.<name>` and adds verified native NXS naming settings if needed.
3. Go serializes the values into a buffer. The Helm SDK reads that YAML, applies chart defaults, validates the merged values against the chart schema, and renders the local templates. Rendering uses the supplied release name, the namespace resolved from the input Deployment, and a fixed set of Kubernetes capabilities. The same capabilities are used to prepare the baseline manifest and to run the conversion. Rendering does not create a Kubernetes client.
4. Verification reads every resource document in the rendered YAML and checks that the result contains exactly one Deployment matching the input after removing top-level `status`. Empty documents and comments do not count as resources. If the comparison fails, the CLI reports the resource identity or field path. Otherwise, it writes the buffered values.

## Interfaces

### Command-Line Interface

```sh
helmorph convert --chart ./nxs-universal-chart-3.2.0.tgz --release-name prototype ./deployment.yaml
```

The release name is required. `--chart` points to a local archive with bundled dependencies; the command does not download dependencies. There is no namespace flag. On success, the command writes YAML to `stdout`. It writes errors to `stderr`. The prototype does not need a separate file output mode.

## Decisions

### Decision: Use the Helm SDK and one hand-written CUE rule

The Helm SDK can render the chart and validate its schema without starting an external process. Go could perform the mapping directly, but that would leave the proposed rule runtime untested. A single rule needs neither a separate catalog nor CUE package loading.

### Decision: Start with strict structural comparison

Hand-written native values provide the input for the baseline render. That render establishes the expected Deployment fields, including metadata and defaults added by the chart. Store the baseline manifest separately so verification never regenerates it from the converter's output. Ignoring labels, selectors, or unknown fields could hide a mismatch, while comparing YAML as text could fail on formatting differences.

### Decision: Resolve the namespace before rendering and comparison

Resolve the namespace after parsing the input Deployment. The chart writes `.Release.Namespace` into the rendered Deployment, so fill a missing or empty `metadata.namespace` with `default` on a copy of the input used for comparison. A declared namespace stays part of the Deployment's identity.

## Risks / Trade-offs

- NXS templates supply the selector and some metadata. Use a reproducible shape for the first supported example, and test that the converter rejects a variant with a changed selector.
- The tagged chart source does not include packaged dependencies. End-to-end verification needs the official archive with its dependencies. Record the archive digest and how to prepare the local fixture so the test can run without downloading dependencies.
