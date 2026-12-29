# Changelog

## Unreleased

- fix: release binaries are no longer built with coverage instrumentation; it was meant for e2e test builds only
- feat(chart): optional NetworkPolicy that only admits the Steadybit agent to the extension port (`networkPolicy.create` or `global.networkPolicy.create`, off by default)

## v1.0.40

### Dependency updates

- github.com/steadybit/action-kit/go/action_kit_test v1.4.18 → v1.4.19

## v1.0.39

### Dependency updates

- github.com/steadybit/action-kit/go/action_kit_test v1.4.17 → v1.4.18
- github.com/steadybit/discovery-kit/go/discovery_kit_api v1.8.0 → v1.9.0
- golang.org/x/net v0.63.0 → v0.64.0
- k8s.io/api v0.37.2 → v0.37.3
- k8s.io/apimachinery v0.37.2 → v0.37.3
- k8s.io/client-go v0.37.2 → v0.37.3
- k8s.io/streaming v0.37.2 → v0.37.3

## v1.0.38

- fix: the incident check with an entity tag filter fails when the tags of an incident's entity can't be fetched, instead of ignoring the incident and passing; incidents of deleted entities count as having no tags
- fix: in "At least once" mode (and incident checks without a condition) the incident and workload checks skip polls that fail with a connection error, HTTP 429 or 5xx instead of failing at once; if the condition is never met, the check fails at the end and its detail names the last API error
- fix: the dashboard loads the Steadybit logo from hub.steadybit.com instead of downloads.steadybit.com
- fix: the workload check's "Check mode" description asks whether the expected state is observed at least once or all the time
- fix: texts quote values and labels with double quotes instead of single quotes
- fix: the check mode parameter is called "Check mode", like in the other checks
- fix: sentence case for all user-visible labels, following the [wording guide](https://github.com/steadybit/extension-kit/blob/main/docs/wording.md)

### Dependency updates

- alpine 3.24 → 3.25
- github.com/cenkalti/backoff/v7 v7.0.3 (added)
- github.com/ebitengine/purego v0.11.2 (added)
- github.com/elastic/go-sysinfo v1.15.5 → v1.16.0
- github.com/getkin/kin-openapi v0.153.0 → v0.154.0
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.31.0 → v2.34.0
- github.com/steadybit/action-kit/go/action_kit_sdk v1.4.3 → v1.4.4
- github.com/steadybit/discovery-kit/go/discovery_kit_sdk v1.6.0 → v1.6.1
- github.com/steadybit/extension-kit v1.13.2 → v1.13.4
- go.opentelemetry.io/auto/sdk v1.2.1 → v1.2.2
- go.opentelemetry.io/otel/* v1.47.0 → v1.48.0 (7 modules)
- go.yaml.in/yaml/v3 v3.0.5 → v3.0.6
- golang.org/x/exp v0.0.0-20260908205506-85c1c2202aba → v0.0.0-20261113113407-e3970619a1a4
- golang.org/x/net v0.62.0 → v0.63.0
- golang.org/x/term v0.47.0 → v0.48.0
- google.golang.org/genproto/* v0.0.0-20260928230214-8a89bd6388cc → v0.0.0-20261202194610-22e8acf14972 (2 modules)
- google.golang.org/grpc v1.84.0 → v1.85.0

## v1.0.37

- chore(deps): bump extension-kit to v1.13.1 and discovery-kit SDK to v1.5.1
- chore(deps): update action_kit_sdk to v1.4.3 and discovery_kit_sdk to v1.5.2
- chore(deps): update discovery_kit_sdk to v1.5.3
- chore(deps): update discovery_kit_sdk to v1.6.0
- chore: include status code and body in New Relic API errors
- chore: stop passing the unused token to ghcr-cleanup (#123)
- fix: targets no longer disappear while the extension runs its first discovery after a restart. Until that discovery has finished, the extension tells the agent that it is not ready yet instead of reporting no targets, and the agent keeps the targets it already had. Needs [agent 2.5.1](https://changelog.steadybit.com/#agent-2.5.1) or later.

## v1.0.36

- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- chore(deps): bump github.com/steadybit/extension-kit
- chore: remove invalid artifacthub.io/images annotation
- ci: CLA check with a GitHub App token (#117)
- ci: restart test environments without the deployer token (#120)
- ci: stop passing unused secrets to the shared workflow (#119)

## v1.0.35

- chore(deps): bump the steadybit group with 2 updates

## v1.0.34

- chore(deps): bump golang.org/x/net to v0.62.0

## v1.0.33

- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_api/v2

## v1.0.32

- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- chore(deps): bump github.com/steadybit/extension-kit

## v1.0.31

- Maintenance release

## v1.0.30

- chore(deps): bump golang.org/x/net to v0.61.0

## v1.0.29

- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_test

## v1.0.28

- Add OpenTelemetry tracing support
- Refuse to start when a required parameter is set but empty
- Update dependencies

## v1.0.27

- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_test

## v1.0.26

- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- chore(deps): bump github.com/steadybit/discovery-kit/go/discovery_kit_test
- chore(deps): bump github.com/stretchr/testify from 1.12.0 to 1.12.1
- chore(deps): bump golang from 1.26-alpine to 1.27-alpine

## v1.0.25

- chore(deps): bump github.com/stretchr/testify from 1.11.1 to 1.12.0
- chore(deps): bump steadybit kits and drop Go patch pin (#103)

## v1.0.24

- feat: support filtering targets out of discovery
- fix: continue workload discovery with the remaining accounts when one account cannot be read
- fix: discover the organization's managed accounts
- fix: discover the organization's managed accounts instead of `actor.accounts`, which also contains the organization's internal storage account and caused permission errors on workload discovery and failed event delivery
- fix: do not panic when New Relic answers with a null `data`, `workload` or `aiIssues` payload, as it does for queries the API key's user is not permitted to run
- fix: fail the incident check instead of reporting "no incidents" when New Relic rejects the incidents query, e.g. because the API key's user lacks the required role
- fix: log the operation, account and rejected field path for New Relic GraphQL errors, which are reported with HTTP 200 and were previously logged without any hint about which query failed
- fix: lowercase error strings to satisfy ST1005
- fix: surface New Relic GraphQL errors instead of silently degrading

## v1.0.23

- chore(deps): update dependencies

## v1.0.22

- ci: skip build on .trivyignore.yml-only changes [skip ci]

## v1.0.21

- chore(deps): bump go to 1.26.5 (#99)
- refactor: register extension index via exthttp.RegisterRevisionedHandler (#100)

## v1.0.20

- Merge pull request #93 from steadybit/feat/add-claude-workflows
- chore(deps): bump github.com/jellydator/ttlcache/v3 from 3.4.0 to 3.4.1
- chore(deps): bump github.com/steadybit/action-kit/go/action_kit_sdk
- chore(deps): bump github.com/steadybit/discovery-kit/go/discovery_kit_sdk
- chore(deps): bump github.com/steadybit/event-kit/go/event_kit_api
- chore(deps): bump github.com/steadybit/extension-kit
- chore: silence SonarQube finding on secrets: inherit in Claude workflows
- fix: do not panic when delivering events while New Relic accounts could not be loaded, or when an incident has no description
- fix: escape values interpolated into New Relic GraphQL queries and build the request envelope with a JSON encoder, preventing query/JSON injection via muting-rule name/description, workload/entity guids and incident priorities
- fix: prevent GraphQL injection and handler panics in New Relic calls (#94)
- fix: set a timeout on the New Relic HTTP client so a slow or unresponsive API cannot block discovery, status checks or event delivery indefinitely

## v1.0.19

- chore(deps): bump alpine from 3.23 to 3.24
- chore(deps): bump golang.org/x/net to v0.55.0 (CVE-2026-39821) (#87)

## v1.0.18

- chore: update to go 1.26.4
- feat: add weekly auto patch-release workflow

## v1.0.17

- Support discovery group attribute via `STEADYBIT_EXTENSION_DISCOVERY_GROUP` env var (or `discovery.group` Helm value) — when set, the extension adds `steadybit.group=<value>` to every discovered target
- Update dependencies

## v1.0.16

- Bump Go to 1.26.3
- Update dependencies

## v1.0.15

- Bump Go to 1.25.9
- Support if-none-match for the extension list endpoint
- Update dependencies

## v1.0.14

- feat(chart): split image.name into image.registry + image.name
- Support global.priorityClassName
- Update alpine packages in Docker image to address CVEs
- Update dependencies

## v1.0.13

- Update dependencies

## v1.0.12

- Update dependencies

## v1.0.11

- Update dependencies

## v1.0.10

- Updated dependencies

## v1.0.9

- Updated dependencies
- Separate metrics for workload and incident check

## v1.0.8

- update dependencies
- Use uid instead of name for user statement in Dockerfile

## v1.0.7

- Set new `Technology` property in extension description
- Update dependencies (go 1.23)

## v1.0.6

- Update dependencies (go 1.22)

## v1.0.5

 - update dependencies

## v1.0.4

 - broken release

## v1.0.3

 - update dependencies

## v1.0.0

 - Initial release
