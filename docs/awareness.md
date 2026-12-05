# Ploos Awareness integration v0.1

Ploos Awareness is the first reference application on Ploos Edge. The [release manifest](../modules/awareness/0.1.0/module.yaml) declares `ploos.awareness@0.1.0` for Edge 0.1.0 or newer on Linux amd64. The historical example remains illustrative in its separate catalog. Point the registry at `modules/` for the release. The release and example have the same exact module ID and version, so combining those two catalogs correctly fails duplicate detection.

## Bundle and deployment boundary

Stage the exact Awareness source revision from [source-revision](../modules/awareness/0.1.0/source-revision) under the bundle's `upstream/` directory. The app stack merges the upstream `compose.yaml` first and the [Edge module overlay](../modules/awareness/0.1.0/compose.application.yaml) second, using the upstream directory for relative Compose paths. This uses Glance, FreshRSS, RSS-Bridge, RSSHub and Redis from merged Awareness. It keeps the upstream health checks and application configuration. The module overlay pins Glance, makes pulls explicit, places persistent FreshRSS files under the module data directory and disconnects default feed egress.

The [Edge overlay](../modules/awareness/0.1.0/compose.edge.yaml) attaches the existing Caddy to the dedicated internal frontend network and supplies links to the existing Homepage. Ploos Deploy must merge the [Caddy routes](../modules/awareness/0.1.0/proxy/Caddyfile.fragment) into the active Edge site configuration and the selected [Homepage group](../modules/awareness/0.1.0/homepage) into the site's services file. The app project joins the frontend network as an external network. Observations and Redis cache traffic stay on separate private networks owned by the app project. Generators have no listener on the host and no proxy route.

The Edge planner uses the release manifest for install, enable, disable, upgrade and remove. It checks overlapping routes, the budget, configuration and secret references, and artifact-verification availability. The pinned [Ploos Deploy adapter](ploos-deploy-adapter.md) can preview a representative Glance configuration. Every effective production plan remains blocked by the upstream bundle capability boundary. Ploos Deploy must independently verify source provenance, artifact containment, image digests and rendered Compose policy. It prepares state and verified backups, reconciles Caddy and Homepage activation, applies approved changes and reports observations. Remove keeps persistent data. No production boot or installer script loads this bundle.

## Site configuration

| Input | Value and ownership |
| --- | --- |
| Edge appliance DNS | Set `PLOOS_HOSTNAME` to the site DNS name. Provide local DNS records for `awareness.<host>` and `freshrss.<host>` and distribute the trusted Edge CA. The two subdomain labels are fixed in this release to match lifecycle route checks. The site DNS suffix and Edge HTTPS port are configurable. |
| URLs and frontend | Derive `AWARENESS_GLANCE_URL` and `AWARENESS_FRESHRSS_URL` from the registered HTTPS routes, including the port if nonstandard. Use the same dedicated `AWARENESS_PROXY_NETWORK` name on the Edge and app projects. |
| Locale and time | Set `AWARENESS_LOCALE` to `en` or `nb` and select the corresponding Glance config and Homepage fragment. Set `AWARENESS_TZ` to an installed IANA zone, usually `Europe/Oslo`. Select the FreshRSS language in its own setup wizard. |
| Access | Set `AWARENESS_PROXY_USER` to an operator-chosen simple ASCII account name and resolve `AWARENESS_PROXY_HASH` from local secret storage to a Caddy-compatible bcrypt hash. Validate both values before rendering. Use a distinct FreshRSS administrator password in the upstream SQLite/form-auth setup wizard. |
| Profiles | Set `AWARENESS_PROFILE` to `norway`, `small-business` or `it-professional`. Each is a deployable profile at the pinned revision. Generate the verified-source OPML with the upstream `awareness-pack` CLI, then review and import it in FreshRSS. |
| Outbound feeds | Set `AWARENESS_FEED_EGRESS` to false by default. An approved true selection requires site-owned egress filters and explicit inclusion of the [feed overlay](../modules/awareness/0.1.0/compose.feeds-egress.yaml). |
| Persistent data | Bind `AWARENESS_DATA_DIR` to the module data root, normally `/var/lib/ploos-edge/modules/ploos.awareness`. Precreate the FreshRSS data and extensions directories on local storage with suitable permissions. |

Generate profile OPML offline with the CLI built from the checked source, then use the FreshRSS Import / Export screen.

```sh
modules/awareness/0.1.0/export-profile /path/to/pinned/awareness /path/to/awareness-pack small-business > subscriptions.opml
```

The pinned revision supplies the interfaces used by this bundle. The upstream composer exports reports and subscription OPML. Automatic profile-driven dashboards would need a documented Glance configuration export. Applying FreshRSS preferences automatically would need a supported provisioning interface. Pack language selects source variants. The dashboard locale is configured independently.

## Security and artifact records

Caddy uses the appliance TLS trust chain and requires an operator-supplied credential for both browser routes. It strips that Authorization header before proxying. FreshRSS uses its own administrator credentials. The pilot route supports the browser UI. Direct FreshRSS API clients need a separately reviewed ingress design. Keep the first-run listeners on loopback or a trusted tunnel and treat the bcrypt hash as sensitive.

The default app networks have no general outbound route. Even with the opt-in feed overlay, RSS-Bridge and RSSHub retain internal-only networks. The overlay adds connectivity and does not enforce domain filtering. Before approving it, configure site-owned egress controls for Glance and FreshRSS, including approved DNS and reviewed feed origins. Deny access to unrelated host, LAN and metadata endpoints. Review profile OPML and source terms separately. Existing stock dashboard links lead to external websites when a user follows them.

The [upstream hash list](../modules/awareness/0.1.0/upstream.sha256) covers the pinned checkout files. The [bundle hash list](../modules/awareness/0.1.0/artifacts.sha256) covers the Edge artifacts. Image tags and manifest digests are in the module manifest. Checksums identify bytes and detect drift. Publisher authentication requires separate trusted provenance.

| Component | License for the pinned software |
| --- | --- |
| Ploos Awareness source and configuration | MIT. [Pinned license](https://github.com/Ploos-AS/Ploos-Awareness/blob/b784a96b3e9bf0d9a49b70c03132f8f95f1eb901/LICENSE) |
| Glance v0.8.8 | AGPL-3.0. [Upstream license](https://github.com/glanceapp/glance/blob/v0.8.8/LICENSE) |
| FreshRSS 1.31.0 | AGPL-3.0. [Upstream license](https://github.com/FreshRSS/FreshRSS/blob/1.31.0/LICENSE.txt) |
| RSS-Bridge 2025-08-05 | Unlicense, with separate dependency terms. [Upstream license](https://github.com/RSS-Bridge/rss-bridge/blob/2025-08-05/UNLICENSE) |
| RSSHub 2026-11-30 | AGPL-3.0. [Upstream notices](https://github.com/DIYgod/RSSHub) |
| Redis 8.8.4 | AGPL-3.0 option selected for this integration. [Redis licensing](https://redis.io/legal/licenses/) |

Keep license and notice files with any redistributed artifacts and review exact image layers, extensions, dependencies and corresponding source obligations before distribution. [Awareness third-party licensing review](https://github.com/Ploos-AS/Ploos-Awareness/blob/b784a96b3e9bf0d9a49b70c03132f8f95f1eb901/docs/third-party-licensing.md)

The [host assessment](host-inspection.md) can report the pinned release budget and optional feed egress. The release does not declare a structured recommended memory value or VPS compatibility. Review those separately during qualification.

## N150 pilot and troubleshooting

The original Awareness pilot configuration uses Debian 13, an Intel N150, 16 GiB RAM, 1 TB NVMe and Ethernet. Validate the workload independently on the 256 GiB SSD target in the [deployment and resource profiles](deployment-profiles.md). Use Docker Engine 28 or newer and Compose 2.24.4 or newer for the overlay merge tags. Allow the baseline Edge budget plus 2 vCPU, 2 GiB RAM and 5 GiB of module storage as an initial small-site estimate. Add separate space for backups and allow for feed growth. Stage exact amd64 images and verify local DNS, CA trust, port availability and backup recovery before the pilot. Production deployment awaits upstream lifecycle support and physical hardware validation.

- Check DNS, CA trust and the configured HTTPS port for connection failures. An HTTP 401 from Caddy means the pilot ingress credential is required.
- For an upstream 502, check the app project health and confirm that Caddy, Glance and FreshRSS share the same frontend network. Keep RSS-Bridge, RSSHub and Redis private.
- If Glance has no fresh publisher updates while feeds are offline, verify the local dashboard and FreshRSS first. Enable outbound feeds only after site approval and firewall enforcement.
- Use the [module operations guide](../modules/awareness/0.1.0/README.md) to back up or restore both FreshRSS paths before upgrade or removal.

The test harness uses temporary state, loopback ports 38081 and 38444, and disposable credentials. It exercises the real upstream app and Edge through a dedicated pair of Compose projects. It does not use or modify the production lifecycle inventory.
