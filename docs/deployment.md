# Deployment design

The target is a Debian 13 host with Docker Engine, Docker Compose and Ethernet. Caddy handles application ingress and TLS. Deployment uses standard Compose lifecycle commands and targets one appliance at a time. See [Deployment and Resource Profiles v0.1](deployment-profiles.md) for local, VPS and hybrid placement, and the [qualification plan](deployment-qualification.md) for the remaining validation.

## Planned workflow

1. Prepare the host, storage, firewall, local DNS and TLS trust.
2. Stage a versioned bundle containing Compose definitions, Caddy configuration, configuration templates, compatibility metadata and pinned image references. Supply verified image archives and trust material for offline installs.
3. Verify the bundle and image digests, provide site configuration and secrets separately, and validate the rendered Compose and Caddy configuration.
4. Apply the deployment and verify module health, application routes and local sign-in.
5. Record the deployed revision and preserve the previous compatible bundle and recovery material.

Ploos Deploy is the planned bundle delivery and application integration. Its adoption must preserve the local installation and recovery workflow.

Before upgrading, check available space, run a consistent backup and confirm the migration and rollback procedures. Reapplying the prior bundle is sufficient only when its services support the current data schema. Otherwise restore the matching backup and deployment together. See [backup and recovery](backup-and-recovery.md).

## Reference bundle

See the [installation guide](installation.md) for the runnable Caddy, Homepage and Uptime Kuma stack. The immutable inputs are the Compose definition and lifecycle scripts. The installer seeds site configuration and application state separately.

| Container | Pinned release | Role |
| --- | --- | --- |
| Caddy | [2.11.9 Alpine](https://github.com/caddyserver/caddy/releases/tag/v2.11.9) | Local TLS, redirects and HTTP/WebSocket proxying. |
| Homepage | [v2.9.1](https://github.com/gethomepage/homepage/releases/tag/v2.9.1) | Local links dashboard. |
| Uptime Kuma | [2.5.11](https://github.com/louislam/uptime-kuma/releases/tag/2.5.11) | Service monitoring with local authentication and SQLite state. |

The release tags and immutable registry digests are recorded in [compose.yaml](../compose.yaml). The pinned indexes include Linux amd64 images. Container builds follow upstream packaging. The current host preflight targets amd64 and does not check for an Intel-specific CPU.

## Ploos Deploy integration points

Ploos Deploy can stage a verified source bundle and its matching images, then use the documented preflight, validation, start, stop and status entry points. Installation requires operator confirmation. Preserve `/etc/ploos-edge` and `/var/lib/ploos-edge` across deployments. The Compose project name is `ploos-edge`. Bundle provenance and image staging stay with the delivery process.

For a new bundle revision, back up, stop the project, validate the incoming bundle with the site's environment and stage its images. An operator or Ploos Deploy can replace the versioned files under `/opt/ploos-edge` after review. Apply any changes required to the site Caddyfile separately, validate the installed configuration and start the updated stack. Keep the previous bundle and matching backup for recovery. The initial installer accepts repeat installation of identical versioned files and rejects in-place bundle replacement.

Module lifecycle plans are inputs to the [Ploos Deploy adapter contract](module-lifecycle.md#ploos-deploy-adapter-contract). Edge validates the local inventory and expresses the requested change. Ploos Deploy verifies the artifacts and backup, applies an approved change and reports observed runtime state. The [pinned adapter](ploos-deploy-adapter.md) performs read-only review. Production module execution requires upstream multi-service lifecycle and runtime observation support.
