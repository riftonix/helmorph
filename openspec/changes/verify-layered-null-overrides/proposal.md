# Verify Layered Null Overrides

## Why

The `verify` spec describes `null` as key deletion, but Helmorph preserves explicit nulls in user layers so Helm can coalesce chart defaults and the chart can apply scoped overrides. The contract and CLI coverage should reflect that distinction.

## What Changes
### Scope

- Document the existing layer merge behavior and check it through `verify` with manually authored layers.

### Non-Goals

- Change either command's merge algorithm or generate new converter overrides.

## Capabilities
### New Capabilities

None.

### Modified Capabilities

- `deployment-values-verification`: Specify how explicit `null` flows from user layers into the rendered result.

## Impact
### Systems and Components

The `verify` contract and its CLI regression coverage are affected. Converter-generated round trips belong to the changes that generate the overrides.
