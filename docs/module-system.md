# Module Specification v0.1

A module is a versioned application bundle for Docker Compose. Its YAML manifest describes compatibility, artifacts, operations and access requirements. The [JSON Schema](../internal/manifest/module-v0.1.schema.json) defines the structure, and the [Go validator](module-cli.md) checks relationships within a manifest. See the [authoring guide](module-authoring.md) for examples and release preparation.

Ploos Awareness is the first planned reference module. The Awareness, Knowledge and Signage manifests in this repository are illustrative, non-installable declarations.

## Manifest fields

Every object has a closed set of properties. Fields listed as optional can be omitted. Repeatable declarations are arrays.

| Field | Required | Contract |
| --- | --- | --- |
| `schemaVersion` | Yes | String `"0.1"`. Other versions fail validation. |
| `id` | Yes | Lowercase dot-separated namespace, such as `ploos.awareness`. Use at least two segments. Each segment starts with an ASCII letter and may contain digits and single internal hyphens. |
| `version` | Yes | Module SemVer without a leading `v`. |
| `status` | Yes | `illustrative` identifies a non-installable example. `release` declares a candidate bundle for downstream review and verification. |
| `category` | Yes | Lowercase category from the list below. |
| `metadata` | Yes | `en` and `nb` objects, each with `name` and `description`. Norwegian uses Bokmål. |
| `publisher`, `license` | Yes | Human-readable publisher and one SPDX license identifier or `LicenseRef-` identifier. License identifier syntax is checked. |
| `architectures`, `minimumPlatformVersion` | Yes | List of `linux/amd64` and/or `linux/arm64` and the minimum platform SemVer. These declare bundle compatibility. |
| `resources` | Yes | Sizing estimates in `cpuMillis` (1,000 per logical CPU), `memoryMiB`, and `storageMiB`. |
| `admission` | Optional | Structured declarations for host assessment. See deployment compatibility below. |
| `dependencies`, `conflicts` | Optional | Dependency objects with module `id` and `minimumVersion`, and conflicting module IDs. Self-references and declaring the same module as both dependency and conflict are invalid. |
| `images` | Yes | One record per Compose `service`, each with a registry-qualified `reference` ending in `@sha256:` and 64 lowercase hex characters. A fixed tag may accompany the digest. `latest` is forbidden. |
| `composeFiles` | Yes | Ordered list of bundle-relative `.yaml` or `.yml` paths. |
| `configuration`, `secrets` | Optional | Uppercase setting IDs with `required` booleans and optional descriptions. Configuration includes a `type` of `string`, `integer`, or `boolean`. Secret IDs are references supplied by the operator. Literal values and defaults are prohibited. |
| `persistentData` | Yes | Dataset `id`, owning `service` and distinct `path` relative to the module data root. Use an empty list for a stateless module. |
| `backup` | Yes | `strategy`, dataset IDs in `data` and, when applicable, `restoreDocument`. Supported strategies are `none`, `stopped-filesystem`, and `application-export`. |
| `healthChecks` | Optional | Up to one HTTP or TCP probe per declared service. Provide `type`, `service`, `port`, `intervalSeconds` and `timeoutSeconds`. HTTP additionally requires a `path`. |
| `routes` | Optional | Each route has `id`, `host`, `pathPrefix`, `service` and upstream `port`. The host is a lowercase subdomain label relative to the appliance DNS name. |
| `networkAccess` | Yes | `egress` records with `scope` (`local` or `internet`), DNS name or IP `host`, numeric `port`, `protocol` (`tcp` or `udp`), `required` and `purpose`. Internet entries must set `required: false`. Inbound application access is declared through routes. |
| `homepage` | Optional | A link to a declared route ID plus bilingual `metadata` for the link. |
| `documentation` | Yes | Records containing a unique `id`, bundle-relative `path`, and `language` (`en` or `nb`). |

## Deployment compatibility declarations

Keep `architectures` and `minimumPlatformVersion` for binary and platform compatibility. Use the existing `resources` declaration for the module's estimated minimum admission budget in millicores and MiB. Record the workload behind those estimates and distinguish measured results from provisional estimates. Put recommended CPU, memory and storage in the bundle compatibility document with the workload, concurrency and retention assumptions.

Use `admission.recommendedMemoryMiB` when the module declares a memory recommendation. It must be at least `resources.memoryMiB`. Use `admission.deploymentProfiles` for the supported subset of `local`, `vps`, and `hybrid`. Use `admission.requiredHostCapabilities` for extra capability IDs, such as `seccomp` or `wireguard`. An empty array explicitly declares no additional capabilities. A missing array leaves the requirement unknown. Use `admission.optionalDependencies` with the existing `id` and `minimumVersion` records. Optional IDs must be distinct and exclude mandatory dependencies, conflicts and the module itself.

Add the compatibility document to the existing `documentation` array with ID `compatibility`, its bundle-relative path and language. In that document, declare:

- Supported deployment environments by profile ID (`local`, `vps`, `hybrid`), with any placement constraints and evidence. For hybrid, identify which services need to run on each site.
- Required host capabilities beyond the platform baseline, including required devices or kernel and container capabilities and how to verify them. Declare the capability itself even when a reference host provides it.
- Optional dependencies with their module ID or external service, minimum version when applicable, enabled feature and behavior when absent. Use the existing `dependencies` array for mandatory module dependencies only. An optional dependency selected by the operator needs its own admission and access review.
- Local egress using `networkAccess.egress` with `scope: local`, endpoint, protocol, port, `required` and purpose. Document tunnel routing, interface, subnet or site-local discovery requirements in the compatibility document. Declare inbound application access through `routes` and obtain separate approval for any public ingress.

The v0.1 planner enforces its existing dependency, architecture and resource checks. The [host assessment](host-inspection.md) evaluates the structured declarations and reports unknowns. Deployment review evaluates the compatibility document, approved network reachability and measured workload evidence. Existing manifests remain valid without the document. Treat undeclared compatibility as unknown when reviewing them for a new environment.

## Validation rules

- Paths use forward slashes with ordinary relative segments. Absolute paths, dot segments, backslashes, globbing and URL syntax are invalid. The validator checks the spelling of paths. The deployment tool must verify their resolved destinations against the bundle or state root, including symlinks.
- Route prefixes and HTTP probe paths use an absolute URL path without query, fragment, percent encoding, dot segments, wildcards or a trailing slash other than `/`. The reverse proxy resolves a route using its host and path prefix. A host/prefix pair and route ID must each be unique inside a manifest. More specific prefixes can coexist with broader prefixes.
- Services named by routes, health checks, and datasets must appear in the image list. The backup declaration must cover every dataset. A non-empty backup strategy requires a valid documentation reference. Health check timeout cannot exceed its interval.
- Manifests express intent and reference artifacts. They contain no shell snippets, executable lifecycle hooks, or installation instructions that the validator can invoke. Preserve customer-owned state and follow the module's documented migration, export and restore procedures.

## Ploos Deploy integration

Ploos Edge owns this declaration format and the read-only validator. Ploos Deploy can consume a validated manifest while preparing or reviewing a bundle. A successful validation by itself does not authorize a deployment. Illustrative declarations must be excluded from release workflows.

A deployment workflow still needs to verify publisher and bundle provenance, artifact existence and containment, image availability and compatibility, platform version and resource fit, dependencies across bundles, site-wide Caddy route conflicts, rendered Compose policy, and operator-approved network access and secret resolution. Those checks need appliance or bundle context. Ploos Deploy remains responsible for bundle delivery and application through the existing Compose lifecycle. The manifest introduces no module activation or installation mechanism.

## Planned categories

| Category | Scope |
| --- | --- |
| Awareness | Security awareness training and organizational awareness activities. |
| Workspace | Day-to-day collaboration and team productivity. |
| Knowledge | Internal documentation, search and knowledge sharing. |
| Media | Local media storage, organization and delivery. |
| Signage | Display content and playback scheduling. |
| Automation | Local workflows and integrations between authorized systems. |
| Monitor | Appliance and service health, metrics and alerting. |
| Backup | Backup scheduling, verification and recovery assistance. |
| AI | Local inference and assisted workflows subject to available resources and operator policy. |
