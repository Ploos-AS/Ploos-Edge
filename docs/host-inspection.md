# Host Inspection and Resource Admission v0.1

Ploos Edge can inspect a Linux host and estimate whether a set of modules fits its declared site budget and current resource snapshot. Use the CLI on the target Debian 13 physical server or KVM guest, under an ordinary account. The assessment checks declaration fit. Measured compatibility still follows the [deployment qualification plan](deployment-qualification.md).

## CLI

Build `ploos-edge-module` as described in the [CLI guide](module-cli.md). Place options before module IDs.

```sh
ploos-edge-module host inspect --disk-path /var/lib/ploos-edge
ploos-edge-module host inspect --disk-path /var/lib/ploos-edge --json
ploos-edge-module host assess --dir modules --site site.json \
  --disk-path /var/lib/ploos-edge --json ploos.awareness@0.1.0
```

`host inspect` reports OS, kernel, architecture, online logical CPUs, RAM and swap, filesystem capacity and free bytes available to ordinary users, virtualization evidence, runtime evidence and effective process-scope limits. `--disk-path` defaults to `/var/lib/ploos-edge`. Use an existing path on the intended local data filesystem. Inspect filesystems separately when data, images, logs or backup staging live on different mounts. An inaccessible or missing path reports unknown capacity.

`host assess` takes repeatable local `--dir` flags and the existing lifecycle `--site` JSON. List up to 128 distinct module IDs. Use `ID@VERSION` for exact pins. The resolver chooses a joint release set with one version per ID, checks conflicts, and counts shared required dependencies once. The report includes the requested IDs, resolved version and manifest pins, direct dependencies, resource totals, optional dependencies and egress, site budget, headroom, and evidence gaps. Optional components are shown for review. To assess an optional module, explicitly request an eligible version that meets the optional dependency's documented floor. Optional egress is listed for policy review. Network endpoints are never contacted.

Both commands default to human-readable output. `--json` uses `schemaVersion: "0.1"`. Unavailable facts use JSON `null` or the explicit capability state `unknown`. Capability states also include `available` and `unavailable`. Identical inputs and probe results produce identical JSON. Live measurements may change between runs. Exit 0 means a report was written, including adverse assessment outcomes. Exit 1 means inputs could not be loaded or a report could not be produced. Exit 2 indicates command usage errors. Automation should check the assessment's `status`.

The lifecycle planner can also render an advisory assessment with `plan --host-check --disk-path PATH`. This runs after the ordinary checks for effective install, enable and upgrade plans. It checks exact pins for the proposed version and all installed modules that retain budget reservations. With `--json` the response contains `plan` and `hostAssessment`. The assessment is null for no-op or retiring operations. Without the flag the existing plan output and exit behavior apply. The live snapshot is advisory and sits outside the sealed plan. Static planning checks and Ploos Deploy blockers retain their existing behavior. Use `host assess` directly when a static planning error prevents an advisory report.

## Evidence and security

- Inspection reads bounded Linux metadata from `/proc`, `/sys` and OS release files, and uses local filesystem metadata calls. Virtualization labels reflect positive kernel or DMI indicators. QEMU evidence alone cannot establish KVM acceleration. Unidentified systems still work with the same hardware-independent checks.
- Effective CPU is bounded by process affinity and the tightest visible cgroup v2 ancestor quota. Effective memory is bounded by visible memory limits. Available RAM is bounded by host `MemAvailable` and finite ancestor limits minus current usage, including usage by siblings. Cgroup v1, hybrid or detectably incomplete views report unknown effective limits when a safe complete value cannot be obtained. Limits describe the inspecting process's visible scope and can differ from the Docker service's scope. Inspect the intended scope and review daemon and workload limits separately.
- Docker evidence comes from one bounded, deadline-controlled `GET /info` over the default local Unix socket. The client ignores remote contexts and proxies and refuses redirects. An absent socket reports `unavailable` for that endpoint. Permission failures, timeouts and unavailable fields report `unknown`. The CLI works with no socket permissions or a local proxy restricted to that read-only request. It requires no permission changes.
- Runtime capability evidence covers CPU and memory limit flags, the bridge driver, seccomp and visible kernel namespaces. These facts do not exercise workload isolation, image compatibility or container startup. Compose reports plugin file discovery in the standard system and per-user Docker plugin directories. It does not execute files or verify their version or behavior. Required capabilities outside the probe vocabulary remain unknown.
- The commands invoke no subprocess, shell, hook, container, external network request or telemetry. They perform no privilege escalation and write no site, inventory or host configuration. Use operator-controlled local paths for the site file, catalog and filesystem inspection.

## Admission policy and reservations

Choose `deploymentProfile` and `resourceProfile` independently in site JSON. The operator can select any existing resource profile, including `local-reference`. Inspection suggests the largest of `extreme-lite`, `lite`, `standard` and `plus` that fits observed effective CPU, total effective RAM and total size of the inspected filesystem. The physical reference label is an explicit operator selection. Guest-visible memory and filesystem size can be lower than the provisioned VM quantities. A suggestion is a sizing label and carries no admission decision.

Use site `capacity` for the total budget already allocated to modules and the optional `hostHeadroom` object for reserves to subtract from the live observation. Both use the existing `cpuMillis`, `memoryMiB` and `storageMiB` fields. Include all three amounts in reservations, with zero where explicitly intended. Omitted reservation fields in a supplied object are zero. An omitted object leaves headroom unknown.

For each dimension, the assessment uses the smaller of the configured module budget and the observed amount after subtracting reservations. It rounds bytes down to whole MiB and floors remaining amounts at zero. Observed CPU is the effective quota and affinity envelope. Observed RAM and disk are snapshot availability and do not include swap. A known budget ceiling can establish a shortfall even when some evidence is unknown. Preserve reserves for the OS, Docker, proxy, baseline services, updates, logs and retained data, temporary upgrade overlap, backups and restore. A full-set assessment against snapshot free resources can conservatively count active modules or existing datasets again. Account for that when interpreting an advisory result.

Use manifest `resources` for estimated minimum CPU, memory and persistent storage. Optional structured declarations describe recommended memory, deployment profiles, extra capabilities and optional dependencies. Existing modules without those declarations retain their original resource estimates. Recommendations or requirements that were never declared remain unknown. The tool checks required local egress only as an operator condition. See the [Module Specification](module-system.md#deployment-compatibility-declarations).

| Status | Meaning |
| --- | --- |
| `compatible` | The required declarations and checked evidence fit the budget and scope. |
| `conditional` | A known condition remains, such as a RAM recommendation shortfall or a required local endpoint to verify. |
| `insufficient-resources` | At least one declared minimum exceeds a known budget. |
| `unsupported` | A declared or platform constraint is contradicted, or there is no eligible joint release set. |
| `unknown` | Required declarations or observations are missing, or resolution could not establish a result. |

If several issues coexist, status precedence runs from unsupported through insufficient resources, unknown, conditional, and compatible. The report preserves the individual findings. Missing recommendations remain explicit and do not prevent a declared minimum from fitting. An invalid manifest fails registry loading before assessment so an erroneous budget cannot be treated as zero.

## Small hosts and qualification

| Target | Operational considerations |
| --- | --- |
| 768 MiB VPS | Linux, Docker and initial service peaks can consume much of the guest memory. The current reference preflight requires 1 GiB of available RAM and can block the stack. Treat that result as evidence for qualification. |
| 1 GiB VPS | Measure available RAM after boot and after staging. Startup overlap, health checks, backup processing and update spikes can exhaust the reserve. |
| 2 GiB VPS | Recheck simultaneous peak work. Awareness alone declares 2 GiB RAM and 2 vCPU, before reserves and other workloads. |
| 4 GiB VPS | Budget concurrency, feed refresh, retained content and backup work separately. A larger guest can still exhaust its disk or working set. |
| Intel N150 reference | The primary physical target uses 16 GiB RAM and 256 GiB SSD. Exercise the same capability, startup, pressure and recovery tests as on a VM. |

Swap can delay an OOM event at the cost of latency and disk I/O. Keep it outside the RAM budget and measure how the workload behaves under pressure. Reserve space for image layers, new and retained revisions, temporary exports and restore work. Bound log growth with rotation and set retention for feeds, datasets and backups. Test cleanup and preserve off-host recovery copies. Use the [qualification matrix](deployment-qualification.md) for startup peaks, capacity under load, resource exhaustion and 72-hour stability.

Future runtime evidence can add repeatable per-service CPU and memory traces, pressure, effective daemon and container quotas, filesystem growth and observed recovery. The snapshot and declared assessment can then be compared with the measured workload envelope. Ploos Deploy continues to own any future production lifecycle and verified runtime observation.
