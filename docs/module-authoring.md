# Module authoring guide

A Ploos Edge module manifest describes a versioned Docker Compose bundle. Use [Module Specification v0.1](module-system.md) and the [JSON Schema](../internal/manifest/module-v0.1.schema.json) when preparing a manifest.

## Start a manifest

1. Use one of the illustrative manifests as a template. Its image digest and artifact paths are placeholders.
   - [Ploos Awareness](../examples/modules/awareness.yaml)
   - [Ploos Knowledge](../examples/modules/knowledge.yaml)
   - [Ploos Signage](../examples/modules/signage.yaml)
2. Assign a stable namespaced ID, select a category, and write module metadata in English (`en`) and Norwegian Bokmål (`nb`). Version the module and minimum platform requirements independently using SemVer. Keep `status: illustrative` until the corresponding module and bundle exist.
3. Declare the Compose files in merge order and the image used by each Compose service. Record a SHA-256 manifest or index digest and ensure the image supports each declared architecture. Use a registry hostname such as `docker.io` or a site registry address with an explicit port.
4. Declare configuration names and types, and list logical secret IDs separately. Supply actual values through the deployment environment or the operator's secret store. Keep credentials out of manifests, documentation, image references and URLs.
5. Give each persistent dataset a stable ID and a distinct path relative to the module's customer-owned data root. List every dataset in the backup declaration and reference a recovery document. For application exports, document how the operator obtains a consistent export and restores it.
6. Declare service probes, paths, Caddy routes and outbound network access. Link any Homepage entry to a declared route. Document initial administration, supported upgrades, export, recovery, and how the module behaves when the WAN is disconnected.
7. Run the [validator](module-cli.md) on the manifest. Before preparing a release, separately verify the actual bundle, image digests and architectures, rendered Compose configuration, local TLS and routing, resource needs, disconnected operation, and recovery.

## YAML conventions

Use one UTF-8 document, spaces for indentation, and explicit settings. Quote values that must be strings when they resemble a number or date, especially `schemaVersion: "0.1"`. Use decimal integers and YAML booleans `true` or `false`. Duplicate keys, anchors, aliases, merges and custom tags are rejected. Relative filesystem paths use forward slashes, with segments beginning in an ASCII letter or digit.

Use `{egress: []}` for modules that need no outbound destinations and `{strategy: none, data: []}` for modules with no persistent data. Optional lists may be omitted. The platform does not execute author-supplied health commands or lifecycle hooks. Use the documentation references to describe operator procedures.

See [Ploos Deploy integration](module-system.md#ploos-deploy-integration) for checks that happen outside the validator.
