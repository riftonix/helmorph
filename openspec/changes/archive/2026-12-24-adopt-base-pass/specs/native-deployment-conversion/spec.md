# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Adopt input resources already reproduced by base values
When `--base-values` is supplied, the system SHALL check whether the merged base values already render normalized resources identical to one or more input resources before running native CUE mapping. Any input resource reproduced identically by the merged base values SHALL be adopted directly from the base layer—including resources from native sections, `base.extraDeploy`, shared `envs`/`secretEnvs`, or enabled subcharts, and including resource shapes outside the native CUE rules—without emitting an overlay `extraDeploy` fallback or failing `--strict` mode. Remaining non-adopted input resources SHALL still be converted natively (or routed to `extraDeploy` in non-strict mode), and extraneous base resources SHALL remain disabled.

#### Scenario: Adopt all resources from base values including a CRD in strict mode
- **GIVEN** a base values file rendering a Deployment and a custom resource via `base.extraDeploy` alongside an extraneous Service, and an input manifest containing only that Deployment and custom resource
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the command exits with code `0`, adopts both resources directly from the base layer, emits only the disablement for the extraneous Service, and does not copy the custom resource into overlay `extraDeploy`

#### Scenario: Adopt an unchanged base Deployment while mapping a new Service natively
- **GIVEN** a base values file defining `deployments.web` and an extraneous `deployments.old`, and an input containing the matching Deployment `prototype-web` plus a new Service `prototype-web` absent from base
- **WHEN** the user runs `helmorph convert --strict --release-name prototype --base-values base.yaml`
- **THEN** the command adopts `deployments.web` from base without re-emitting it in the overlay, maps the new Service natively under `services.web`, disables `deployments.old`, and verifies against the full resource set

#### Scenario: Adopt one subchart route from base values while disabling extraneous base routes
- **GIVEN** a base values file enabling `nuc-native-gateway` with `httpRoutes.route-a` and `httpRoutes.route-b`, and an input containing only `HTTPRoute/route-a`
- **WHEN** the user runs `helmorph convert --strict --namespace prod --base-values base.yaml`
- **THEN** the command adopts `route-a` from base, emits only `nuc-native-gateway.httpRoutes.route-b: null`, and exits with code `0`
