# Module Registry v0.1

The registry reads and indexes local [Module Specification v0.1](module-system.md) YAML manifests. It uses the existing validator for each file. It runs without a Docker daemon, network access, database or server.

## Directory layout

Pass one or more directories using the repeatable `--dir` flag. The registry combines the directories and validates every discovered manifest on each invocation. A scan that encounters errors produces no partial registry.

- A flat registry recognizes regular files ending in `.yaml` or `.yml` directly under each configured root.
- For nested bundles, use `module.yaml`, `module.yml`, `*.module.yaml` or `*.module.yml`. Ordinary nested YAML files such as `compose.yaml` are outside the manifest naming convention.
- Use plain relative path segments for discovered manifests. Each segment starts with an ASCII letter or digit and may also contain dots, underscores and hyphens. Registry traversal rejects symbolic links, including links in configured root paths and within the directory tree. Use operator-controlled directories and avoid modifying a catalog during a scan.

The [reference registry](../examples/modules) contains the existing Awareness, Knowledge and Signage examples. Each declares `status: illustrative` and exports `installable: false`.

## Ordering, integrity and eligibility

Records are sorted by module ID, then by descending SemVer precedence. Equal precedence, including versions that differ only in build metadata, is broken by ascending exact version string. An exact module ID and version pair can only occur once across all roots. Category filtering shows the newest matching version per ID. Listing versions shows every version, including illustrative entries.

JSON export includes the registry schema version, each record's ID, exact version, category, declared status, installable flag, lowercase SHA-256 of the original YAML bytes, root-relative path, and full validated manifest. It omits timestamps and absolute directories. Paths are relative to the root where their record was found. When roots contain the same relative path, use the module ID, version and checksum to distinguish the records.

A `release` declaration yields `installable: true` in the registry. This flag means the resolver may select it. It does not attest to artifact availability, provenance or approval. Illustrative versions appear in inspection and JSON and can be checked against architecture and platform constraints.

## Compatibility and resolution

Compatibility checks compare the manifest's declared architectures and minimum SemVer against an explicit target. The dependency resolver chooses one release per module ID. It tries the highest eligible versions first, combines minimum-version constraints across the dependency graph, and tries older versions when a choice makes the graph unsatisfiable. SemVer prereleases participate in ordering and minimum comparisons. An explicit root version remains fixed.

Resolution rejects conflicts declared in either direction between selected modules and detects dependency cycles. A successful plan lists dependencies before dependents. Conflict declarations between separate catalog entries are valid when those entries do not need to be selected together. The resolver has a deterministic search budget of 100,000 states per request.

Complete registry validation checks that a solution exists for every version on each declared architecture without selecting a platform version. Release versions must resolve using other release versions. Illustrative graphs can include illustrative dependencies for validation purposes. A site-specific resolution applies the requested target platform version and excludes all illustrative entries.

The [host assessment](host-inspection.md) resolves all explicitly requested modules jointly, deduplicates required dependencies and keeps exact request pins fixed. Optional dependencies remain separate from the required graph.

## Ploos Deploy boundary

Use the [CLI](module-cli.md) or JSON export to review a catalog and resolve a candidate dependency set. Ploos Deploy remains responsible for deployment authorization, artifact staging and verification, rendering Compose configuration, site-wide compatibility and conflicts with already-installed modules, and applying bundles. Registry checksums identify the scanned manifest bytes. They do not authenticate publishers or verify referenced artifacts and container images.

## Future catalog capabilities

- Remote registries could deliver snapshots while preserving local, offline operation.
- Signed registry metadata could authenticate publishers and snapshot provenance. Module artifact verification could bind a trusted manifest to the shipped bundle and images.
- Customer-specific catalogs could tailor module visibility and support commercial module distribution.
- Ploos Portal could present catalog metadata and request approved bundles through Ploos Deploy. Billing and licensing enforcement are outside the registry contract.
