# Ploos Awareness module operations

This Edge bundle describes Ploos Awareness 0.1.0 for Edge 0.1.0 or newer on Linux amd64. Its application Compose file, service health checks, dashboard configuration, generator settings and profile composer come from the pinned [Awareness source revision](https://github.com/Ploos-AS/Ploos-Awareness/tree/b784a96b3e9bf0d9a49b70c03132f8f95f1eb901). See the [integration and pilot guide](../../../docs/awareness.md) for required inputs and Ploos Deploy responsibilities.

## Recover data

Stop FreshRSS before taking a consistent copy of both the `freshrss/data` and `freshrss/extensions` trees. Protect subscriptions, credentials, SQLite data and extension configuration in encrypted backups. Keep the deployment manifest, image digests, profile selection, and site configuration and secret handles with the recovery records.

For recovery, keep FreshRSS stopped and restore both trees to the module data root with their original permissions and ownership. Use the corresponding verified bundle version and image set. Confirm administrator access, subscription state and retention settings before re-enabling outbound feeds. Redis, RSS-Bridge and Glance caches can be recreated. Removal preserves the two trees.
