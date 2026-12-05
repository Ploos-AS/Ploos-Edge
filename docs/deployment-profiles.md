# Ploos Edge Deployment and Resource Profiles v0.1

Deployment environment describes where a service runs and which trust boundaries it crosses. Architecture describes which Linux binaries and container images it can run. Resource profile identifies a host sizing target. Product profile describes the operator's workload. Record these independently for every deployment.

## Deployment environments

| Profile | Placement and access | Available today | Planned or awaiting qualification |
| --- | --- | --- | --- |
| `local` | Customer-controlled host on site, with controlled LAN access and a local offline operation path. | Debian 13 amd64 reference Compose stack, local TLS, and read-only module planning and preview. | Qualify physical Intel N150 and other x86-64 hosts, arm64 and smaller configurations. Verify offline recovery and module lifecycle through Ploos Deploy. |
| `vps` | Single customer on a hosted VM with private application access by default. | Existing single-host Compose stack and read-only tools are candidates for isolated KVM guest testing. | Qualify Debian 13 KVM guests, including low-resource guests. Validate WireGuard access, firewall enforcement, authenticated ingress and off-host restore. |
| `hybrid` | Independently operated local and VPS hosts joined by explicitly approved private links. Label which services and data belong on each host. | Existing single-site tools can plan each host independently. | Qualify private connectivity, site-specific access controls and recovery during tunnel or WAN loss. Cross-site orchestration, automatic failover and data replication are outside v0.1. |

For hybrid, keep the local site's essential services usable during a WAN outage. Approve each cross-site route, service endpoint and data transfer. Avoid extending a whole LAN across the tunnel when an explicit service route suffices. Budget and qualify each host independently, then exercise the cross-site workload.

The [Ploos Deploy adapter](ploos-deploy-adapter.md) provides read-only review. Production module execution remains blocked pending verified upstream multi-service lifecycle and runtime observation. Cloud management is outside v0.1.

## Resource qualification targets

Figures are provisioned host or guest capacity, measured before OS and runtime overhead. These are provisional qualification targets. Verified minimums will be published with the corresponding workload evidence.

| Profile | CPU | RAM | Disk |
| --- | --- | --- | --- |
| `extreme-lite` | 1 vCPU | 768 MiB | 10 GiB |
| `lite` | 1 vCPU | 1 GiB | 15 GiB |
| `standard` | 2 vCPU | 2 GiB | 25 GiB |
| `plus` | 4 vCPU | 4 GiB | 40 GiB |
| `n150-8g` | Intel N150 | 8 GiB | 256 GiB SSD |
| `local-reference` | Intel N150 | 16 GiB | 256 GiB SSD |
| `n150-32g` | Intel N150 | 32 GiB | 256 GiB SSD |

Intel N150 is the primary physical reference. Any candidate host can qualify through the same tests. A VPS disk allowance includes the OS, images, writable layers, data, logs and working space. The existing reference installer requires 1 GiB of available RAM and 10 GiB of free space on the relevant filesystems. Small targets may fail those checks. Record the failure as a qualification blocker and keep the existing installer gates in place.

The [host inspector](host-inspection.md) can suggest a resource profile from visible effective capacity and report admission against explicit site budgets and reservations.

### Site input validation

The existing module planner accepts optional `deploymentProfile` and `resourceProfile` string labels in site JSON. Use the identifiers above or omit the corresponding label. Empty values are treated as omitted. Existing site files remain valid. Labels are included in the site fingerprint when supplied with a nonempty value. Architecture and explicit `capacity` retain their own fields. A tier never populates the capacity budget automatically or certifies host fit. See [site inputs](module-lifecycle.md#planning-rules).

## Platform compatibility

| Target | Status |
| --- | --- |
| Debian 13 and Linux amd64 | Current reference stack and installer target. |
| Linux arm64 | Accepted by module architecture validation. Host installation and each pinned image still require qualification. |
| KVM virtual machines | Planned Debian 13 guest qualification. Standard containers run in the guest with its own Linux kernel. |
| Physical x86-64 | Primary qualification environment with Intel N150 as the reference and other systems eligible through capability checks. |

Run the existing host preflight first. For qualification, record guest or host architecture with `uname -m`, OS release, kernel, and Docker Engine and Compose versions. Inspect the actual engine with `docker info`, checking cgroup version and CPU and memory limit support. Verify cgroup v2 `cpu` and `memory` controllers and confirm effective limits in the running test containers. On a disposable host, verify that pinned images resolve to the native architecture and that namespaces, bridge networking, private port binding, seccomp and persistent volume read/write behave as required. Check available disk and inodes for the Docker root, persistent data and backup staging. For VPS or hybrid, test that WireGuard can establish the approved tunnel and that routing and packet filtering enforce its access policy. Review module-specific devices and network behavior individually. Missing or unverified required capabilities block qualification. CPU branding, hypervisor branding and nested virtualization are unnecessary for the standard container workload.

## VPS security model

- Prefer one isolated VPS per customer. Keep separate credentials, disks, backups and WireGuard peers per customer. Tenant separation comes from the VM boundary and customer-specific configuration. Shared customer runtimes and multi-tenancy are outside v0.1.
- Keep services private by default. Bind Caddy to loopback for local setup, then use the private WireGuard address for approved access. Configure tunnel peers with individually revocable keys and restrict tunnel routes to approved endpoints.
- Require authenticated named accounts for protected applications and administration, with role checks and least privilege. Use MFA for administrative access where supported. WireGuard peer authentication controls network access. Application authorization remains mandatory.
- Default-deny unsolicited inbound traffic at the provider and host firewall. Allow the required WireGuard UDP endpoint and explicitly approved ingress only. Keep SSH and administration on the VPN or provider recovery console. Verify IPv4 and IPv6 from both outside and inside the tunnel, including Docker-published ports. Restrict module egress to approved endpoints and document exceptions.
- Require recorded operator approval per public HTTPS hostname, route and purpose. Verify DNS, certificate renewal, authentication and logging before publication. Publish approved routes through Caddy only. Keep dashboards, management endpoints, metrics, databases, internal APIs and raw container ports private. Enable public unauthenticated content only when the approved route explicitly serves public content.
- Encrypt off-host backups and restrict their credentials and retention separately. Keep recovery keys available independently of the VM. Verify that a replacement VM can restore the service from a consistent backup.

## Resource management and admission

Set per-service memory limits based on measured startup and peak use, including language runtimes and caches. Set effective CPU quotas for background jobs and application services and verify that throttling permits acceptable response times. Check the rendered Compose settings and the resulting container limits. Record swap policy and observe swap separately from RAM.

Set a disk budget per filesystem covering image staging and old revisions, writable layers, persistent datasets, logs, temporary exports and restores. Use filesystem or application quotas where supported. Otherwise monitor usage and stop admitting new work before the reserve is consumed. Set bounded container log rotation with size and file count limits and cover host logs with rotation too. Agree retention by dataset, including feeds, logs and backups. Test pruning and preserve customer-owned state through upgrades and module removal.

Reserve capacity for the kernel, Docker, Caddy and baseline services, OS updates, logs, backup and restore staging, and workload spikes. Record reserves in millicores and MiB per host and disk filesystem. Derive the site module budget from measured capacity after those reserves, using actual free space and filesystem placement. Reassess before installation, enablement and upgrades, including temporary overlap or data growth during migration. Count required dependencies once and include optional components when selected. The planner already checks aggregate declared module resources against explicit site capacity and accounts for installed modules, including disabled modules. Host probes, reservations, image and filesystem checks, and enforcement require deployment review and measured evidence.

## Product profiles

Product profiles are workload recipes. Each can be evaluated on any deployment and resource profile that meets its measured requirements.

| Product profile | Example recipe |
| --- | --- |
| Business | Staff launch dashboard, knowledge base and service monitoring. |
| Church | Volunteer documentation and optional LAN-connected signage. |
| Nonprofit | Shared knowledge and staff security-awareness training. |
| IT Professional | Approved service monitoring, local automation and recovery tools. |
| Awareness | Pinned Awareness reference bundle for training and feed refresh. |

These are example workload selections. Module availability and qualification depend on the exact bundle and configuration.

See the [qualification plan](deployment-qualification.md) before claiming compatibility.
