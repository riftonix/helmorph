# Helmorph Basify Command Design

## Context

See [proposal.md](proposal.md) for motivation and [specs/base-values-extraction/spec.md](specs/base-values-extraction/spec.md) for behavioral requirements.

`helmorph` currently exposes `convert` and `verify` via Cobra in `internal/cli`, backed by `internal/helmorph`. `internal/helmorph/values.go` already provides `parseValuesYAML`, `mergeValueMaps`, and `deepCopyMap` using `sigs.k8s.io/yaml`, `helm.sh/helm/v4/pkg/chart/common/util` provides Helm's `CoalesceTables`, and `github.com/google/renameio/v2` is already a direct dependency used for atomic file writes in `internal/ocichart/loader.go`.

## Goals / Non-Goals

**Goals:**
- Implement pure, deterministic base extraction and overlay subtraction in `internal/helmorph/basify.go` with no chart loading, network access, or Kubernetes dependencies.
- Guarantee lossless Helm merge/coalesce equivalence via an in-memory YAML round-trip self-check before writing `stdout` or rewriting any input file.
- Keep `internal/cli/basify.go` thin: argument/duplicate validation, reading files, invoking `helmorph.Basify`, writing `stdout`, and atomically rewriting inputs when `--rewrite` is set.

**Non-Goals:**
- Modifying `convert`, `verify`, or `--base-values` behavior (including glob expansion or reading `--base-values` from `stdin`).
- Adding NXS chart-aware hoisting into `generic` / `*General` or invoking the Helm template renderer inside `basify`.

## Decisions

### Decision: Strict-presence majority extraction (rule 1A)

For a set of `N >= 2` parsed YAML mappings (`threshold = N/2 + 1`), a key is evaluated only if it is present in all `N` mappings:
- When at least `threshold` values at a key are `map[string]any`:
  - If at least `threshold` of those maps are empty (`len(m) == 0`), emit `{}` (explicit empty map won majority).
  - Otherwise recurse across all `map[string]any` values at that key, requiring each child key to be present in every one of those maps while keeping the original `threshold = N/2 + 1` vote count; emit the resulting submap only if non-empty.
- Otherwise (fewer than `threshold` maps), compare values atomically via canonical JSON encoding (`encoding/json.Marshal`, which sorts map keys deterministically). If any non-map value appears `>= threshold` times, deep-copy and emit it into `base`.

**Rationale:**
- `threshold = N/2 + 1` guarantees strict majority (`> 50%`), so there is at most one winning value and never a tie-breaking ambiguity.
- Requiring key presence in all `N` files (and in every map value when recursing into a map-majority key) guarantees that extracting a key never injects a new key into any input file or minority map (for example, 3 files with `{x: 1}`, 1 with `null`, and 1 with `{}` will not leak `x: 1` into `{}`), avoids synthesizing `null` tombstones in overlays, and ensures `merge(base, original_i) == original_i` even in read-only mode (without `--rewrite`).

**Alternatives considered:**
- *Allowing absent keys in the minority (rule 1B)*: extracts more keys when a key exists in e.g. 4 of 5 files, but requires writing `key: null` into the 5th overlay and breaks read-only mode (`merge(base, original_5)` leaks the key).
- *100% unanimity only*: misses common values when one environment overrides a single field (e.g., `foo: bar` in 2 files, `foo: babar` in 1).

### Decision: Subtraction of rewritten overlays

Given `base` and an input map `orig`, `subtractBase(orig, base)` returns a new map (never mutating inputs):
- For each key `k` in `orig`:
  - If `k` is not in `base`, keep `deepCopyValue(orig[k])`.
  - If both `orig[k]` and `base[k]` are `map[string]any`:
    - If `len(base[k]) == 0` and `len(orig[k]) == 0`, omit `k` (exact empty-map match).
    - Otherwise recurse; keep `k` only if the subtracted child map is non-empty.
  - Otherwise, omit `k` if and only if canonical equality holds between `orig[k]` and `base[k]`.

Because `base` only contains keys present in every `orig`, subtraction strictly shrinks (or preserves) each overlay and collapses parent maps that become completely empty. If the top-level map becomes empty, `yaml.Marshal(map[string]any{})` emits `{}\n`.

### Decision: Pre-write YAML round-trip and Helm merge/coalesce self-check

Inside `helmorph.Basify`, after computing `base` and `overlays` and serializing them with `sigs.k8s.io/yaml.Marshal`:
1. Re-parse the serialized `baseYAML` and each `overlayYAML[i]` via `parseValuesYAML`.
2. For each input `i`, assert exact structural equality (`reflect.DeepEqual`) for both:
   - `mergeValueMaps(parsedBase, orig[i])` vs `orig[i]` (and `util.CoalesceTables(deepCopyMap(merged), map[string]any{})` vs `util.CoalesceTables(deepCopyMap(orig[i]), map[string]any{})`) — guarantees read-only safety;
   - `mergeValueMaps(parsedBase, parsedOverlay[i])` vs `orig[i]` (and `util.CoalesceTables(deepCopyMap(merged), map[string]any{})` vs `util.CoalesceTables(deepCopyMap(orig[i]), map[string]any{})`) — guarantees `--rewrite` safety.

Checking `mergeValueMaps` preserves explicit `nil` entries (which delete chart defaults during Helm rendering), while checking `util.CoalesceTables` validates Helm v4's actual table coalescing behavior. Because Helm rendering is deterministic in the effective values map, passing this check guarantees identical rendered manifests without requiring OCI chart downloads or per-file reference manifests.

### Decision: Duplicate detection and safe write ordering in CLI

In `internal/cli/basify.go`:
- Validate `cobra.MinimumNArgs(2)`.
- Before reading content, `os.Stat` every input path (preserving each file's `FileMode` permissions and rejecting directories) and check every pair with `os.SameFile` (in addition to `filepath.Clean` equality) so duplicate inputs (including relative aliases or symlinks to the same file) fail fast without skewing majority counts or racing during `--rewrite`.
- Execute `helmorph.Basify` completely in memory.
- Write `result.Base` to `cmd.OutOrStdout()` first. If that write fails, return immediately without touching any input file.
- If `--rewrite` is set, rewrite each input file atomically using `renameio.WriteFile(path, overlayBytes, perm)` preserving original file permissions.

## Risks / Trade-offs

- **YAML formatting and comments are not preserved on `--rewrite`** → `sigs.k8s.io/yaml` operates on decoded Go maps, so rewritten overlays are canonically re-serialized (matching `helmorph convert` output). This is acceptable for `helmorph`-generated values and is documented in the CLI reference.
- **Partial failure mid-loop during `--rewrite` across multiple files** → Each individual file rewrite is atomic via `renameio.WriteFile`, and all validation, serialization, self-checks, and `stdout` writes complete before the rewrite loop starts, minimizing the chance of mid-loop failure to OS/disk errors.
- **Canonical JSON comparison distinguishes numeric vs string types (`"1"` vs `1`)** → Matches YAML/Helm semantics accurately (`sigs.k8s.io/yaml` decodes all YAML numbers to `float64`, booleans to `bool`, strings to `string`).
- **Keep test suites concise without sacrificing coverage** → Use compact table-driven tests with short inline YAML fixtures in `internal/helmorph/basify_test.go` and `internal/cli/cli_test.go` instead of verbose per-scenario boilerplate.
