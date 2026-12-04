# Module system

A module is a versioned application package deployed through Docker Compose. The planned module contract will declare identity and version, platform compatibility, supported architectures, image digests, resource needs, required capabilities, Caddy routes, secrets, persistent data, health checks and lifecycle procedures.

Each module owns its data schema and documents consistent backup, restore, export, migration and removal. Integrations use documented interfaces. Modules declare external network dependencies and describe their disconnected behavior. User-facing modules support Norwegian and English.

Ploos Awareness is the first reference module and will validate the packaging and lifecycle contract before expansion.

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
