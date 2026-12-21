# Add a Helmorph Basify Command

## Why

Teams converting multiple Kubernetes releases or environments with `helmorph convert` end up with duplicated Helm `values.yaml` files that share common configuration. Manually factoring those repeated keys into a shared base values file (and stripping them from each overlay) is tedious and error-prone.

## What Changes

### Scope

- Add `helmorph basify [--rewrite] <values1.yaml> <values2.yaml> [values3.yaml...]` to extract a shared base Helm values YAML document from two or more explicit values files and emit it to `stdout`.
- Apply strict-presence majority extraction (rule 1A): a key is eligible only when present in all `N` input files, and a value is extracted when at least `floor(N/2) + 1` (`> 50%`) files agree on it, descending recursively into keys where all `N` files hold a YAML mapping.
- Add an optional `--rewrite` flag to atomically strip the extracted common keys from the input files after writing the base values to `stdout`, collapsing newly empty parent mappings.
- Run an offline YAML round-trip and Helm merge/coalesce equivalence self-check before writing `stdout` or rewriting any input file, failing safely without touching disk if any input would diverge.
- Document `helmorph basify` in the CLI reference.

### Non-Goals

- Glob/wildcard expansion for `--base-values` or `basify` arguments.
- Adding `--base-values` or `-o`/`--output` flags to `basify`.
- Changes to `helmorph convert` or `helmorph verify` (including piping `basify` output into `verify`).
- NXS-specific semantic lifting into `generic` or `*General` sections, or chart rendering / Kubernetes manifest verification inside `basify`.

## Capabilities

### New Capabilities

- `base-values-extraction`: Extract a lossless shared base Helm values layer from multiple values files using strict-presence majority matching, with optional atomic in-place pruning of input overlays.

### Modified Capabilities

None.

## Impact

- Adds a new CLI subcommand `basify` in `internal/cli` registered in `internal/cli/root.go`.
- Adds pure values extraction, overlay subtraction, and merge/coalesce self-verification logic in `internal/helmorph`.
- Reuses existing dependencies (`sigs.k8s.io/yaml`, `helm.sh/helm/v4`, `github.com/google/renameio/v2`, `github.com/spf13/cobra`); requires no new external dependencies, network access, or Kubernetes access.
- Updates `docs/reference/README.md`.
