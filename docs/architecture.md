# Architecture

Ploos Edge runs one appliance per host. In the local reference deployment, LAN clients reach applications through Caddy on a Debian 13 host. The [deployment and resource profiles](deployment-profiles.md) define local, private VPS and hybrid placement separately from CPU architecture, capacity and product workload. A hybrid installation consists of independently operated sites. Docker Compose runs the proxy and selected application modules. Each module declares its network access and persistent storage. Host administration and local backups remain available without vendor connectivity.

The design separates versioned deployment artifacts from customer-owned state. Operators decide where their data, backups and exports reside. Normal startup, application access, local authentication and recovery must work while the WAN is unavailable. Deployment artifacts and any required trust material must be available locally for offline provisioning and recovery.

The [Resource Benchmark Toolkit](resource-benchmark.md) collects bounded local evidence from kernel counters and approved loopback fixtures. It writes operator-owned reports and shares host inspection and resource assessment with the module CLI. Ploos Deploy owns deployment execution.

## Module lifecycle

The local registry describes available bundles. A separate lifecycle inventory records installed pins, desired and observed state, and unresolved operations. The planner combines those inputs with an explicit site capacity and reference inventory to produce read-only, digest-bound plans. Customer-owned persistent data is preserved by default.

The pinned Ploos Deploy adapter provides read-only review. A production adapter will handle bundle changes, recovery evidence and runtime observation after the upstream blockers are resolved. The lifecycle CLI can inspect state and produce blocked drafts. See the [module lifecycle design](module-lifecycle.md).

## Ploos AS ecosystem

These are intended integration boundaries. Interfaces and product capabilities will be confirmed before implementation.

| Product | Relationship to Ploos Edge |
| --- | --- |
| Ploos Edge | Customer-operated appliance platform and runtime for local modules. |
| Ploos Awareness | First reference module. Its packaging exercises deployment, routing, localization, persistence and recovery. |
| Ploos Deploy | Planned integration for delivering and applying versioned deployment bundles. Edge retains a local deployment and recovery path. |
| Ploos Identity | Planned identity integration. Local sign-in and operator recovery must remain available without an external identity service. |
| Ploos Core | Planned shared platform capabilities and integration contracts. Edge components use these only when their required capabilities can run locally. |
| Ploos Cloud | Optional remote management integration, with explicit enrollment and revocation. |

## Design decisions

- [Local-first architecture](adr/0001-local-first-architecture.md)
- [Container runtime](adr/0002-container-runtime.md)
- [Optional cloud management](adr/0003-optional-cloud-management.md)

Native platform components are planned in Go. Operator and application interfaces will support Norwegian and English through externalized strings and locale-aware formatting.
