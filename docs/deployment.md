# Deployment design

The target is a Debian 13 host with Docker Engine, Docker Compose and Ethernet. Caddy handles application ingress and TLS. Deployment uses standard Compose lifecycle commands and targets one appliance at a time.

## Planned workflow

1. Prepare the host, storage, firewall, local DNS and TLS trust.
2. Stage a versioned bundle containing Compose definitions, Caddy configuration, configuration templates, compatibility metadata and pinned image references. Supply verified image archives and trust material for offline installs.
3. Verify the bundle and image digests, provide site configuration and secrets separately, and validate the rendered Compose and Caddy configuration.
4. Apply the deployment and verify module health, application routes and local sign-in.
5. Record the deployed revision and preserve the previous compatible bundle and recovery material.

Ploos Deploy is the planned bundle delivery and application integration. Its adoption must preserve the local installation and recovery workflow.

Before upgrading, check available space, run a consistent backup and confirm the migration and rollback procedures. Reapplying the prior bundle is sufficient only when its services support the current data schema. Otherwise restore the matching backup and deployment together. See [backup and recovery](backup-and-recovery.md).
