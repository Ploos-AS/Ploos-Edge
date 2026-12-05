# Resource Benchmark Toolkit v0.1

The toolkit runs a finite, local measurement session and writes evidence for the
[deployment qualification plan](deployment-qualification.md). Use Debian 13 as
the reference OS. Linux amd64 and arm64 builds run the same toolkit. Validate
native runtime and image compatibility separately.

## CLI usage

Build the CLI and run a passive baseline against the filesystem that holds Edge
data. Repeat with the Docker root and backup staging filesystems when they are
separate. Use an existing, private local output directory.

```sh
go build -o /tmp/ploos-edge-module ./cmd/ploos-edge-module
mkdir -m 700 benchmark-reports
/tmp/ploos-edge-module benchmark run \
  --config examples/benchmark/host-baseline.json --disk-path /var/lib/ploos-edge \
  --output-dir benchmark-reports
/tmp/ploos-edge-module benchmark compare before.json after.json
/tmp/ploos-edge-module benchmark compare --json before.json after.json
```

Use `--json` on a run to print the same report envelope saved by `--output-dir`.
Output files are exclusive creations with mode `0600`. The default disk path is
`/var/lib/ploos-edge`. Missing filesystems produce unknown readings. SIGINT and
SIGTERM stop sampling and requests and allow an interrupted report to be saved.
Exit codes are 0 for a completed command, 2 for usage errors, 1 for input or I/O
errors, and 130 for interrupted runs. Automation should inspect
`report.evaluation.status` for the budget result.

## Scenario configuration

Scenario files are single JSON objects, at most 64 KiB. Unknown fields are
rejected. The example baseline can run without Docker or any test services.
Copy it and add the applicable labels and budgets before qualifying a target.

| Field | Meaning |
| --- | --- |
| `scenario` | One of the names below. |
| `durationMillis`, `intervalMillis` | Bounded observation window. At least one interval, at least 250 ms between scheduled samples, at most 72 hours and 60,000 samples. |
| `deploymentProfile` | Optional `local` or `vps` label. |
| `resourceProfile` | Optional provisional tier from the target checklist. |
| `active` | Enables bounded GET requests when the command also includes `--approve-workload`. Defaults to false. |
| `fixtureRevision` | Short sanitized fixture identifier, required for active runs. |
| `endpointFingerprint` | SHA-256 fingerprint from the `fingerprint` command, required for active runs. |
| `concurrency`, `requestLimit`, `requestIntervalMillis` | Active request bounds. One concurrent request for serial scenarios, 2–8 for `concurrent-dashboard`, at most 4,096 requests, at least 250 ms between batches. |
| `containers` | Up to four unique aliases. Supply each as `--cgroup alias=/sys/fs/cgroup/...` for an existing cgroup v2 directory. |
| `runtimeMetadata` | Set to true with `--metadata FILE` for an operator-supplied sanitized runtime snapshot. |
| `budget` | Optional measurement thresholds described below. Active runs require positive memory and disk floors. |
| `siteCapacity`, `hostHeadroom`, `declaredRequirements` | Optional resource admission evidence. Resource objects use `cpuMillis`, `memoryMiB` and `storageMiB`. Each declaration has `id`, `version` and `minimum`. Supply the resolved dependency closure once, including each required dependency once. |

| Scenario | Practical procedure |
| --- | --- |
| `host-baseline` | Sample a quiet host before starting fixtures. |
| `base-platform`, `idle-stack` | Measure the already prepared reference stack at idle. Use `base-platform` for an optional approved dashboard fixture probe. |
| `awareness`, `feed-refresh` | Observe an approved isolated Awareness fixture. For refresh, use a pinned offline publisher fixture with an external, authorized test harness. |
| `combined` | Observe the isolated Edge and Awareness fixtures together. Optionally probe one approved synthetic route. |
| `http-dashboard`, `concurrent-dashboard` | Apply a fixed GET request budget to the approved dashboard fixture. Record concurrency and fixture revision. |
| `stability` | Observe sustained operation over a representative duty cycle with fixed sampling and predeclared budgets. |
| `resource-exhaustion` | Passive only. Record naturally observed pressure or an already approved fixture's capped behavior. Apply an operational stop threshold before resource reserves are consumed. Record unobserved events as untested. |
| `startup`, `restart`, `recovery` | Observe an operator-controlled start, restart or restore of a disposable fixture. An optional readiness probe stops after the first successful response. Record the event's timestamp and verify restored data separately. |

For an active run, pin the exact loopback URL, optional virtual host and optional
TLS CA. The fingerprint command performs no requests.

```sh
/tmp/ploos-edge-module benchmark fingerprint --endpoint http://127.0.0.1:18080/fixture
```

A configuration for a separately prepared fixture might contain the following.
Replace the fingerprint placeholder with the command output and review the
example safety floors against the host's reserve policy before execution.

```json
{
  "scenario": "base-platform",
  "deploymentProfile": "vps",
  "resourceProfile": "standard",
  "durationMillis": 10000,
  "intervalMillis": 1000,
  "fixtureRevision": "dashboard-v1",
  "active": true,
  "concurrency": 1,
  "requestLimit": 5,
  "requestIntervalMillis": 1000,
  "endpointFingerprint": "REPLACE_WITH_FINGERPRINT",
  "budget": {
    "minAvailableMemoryMiB": 256,
    "minFreeDiskMiB": 2048,
    "maxHttpP95Millis": 500,
    "maxWorkloadFailures": 0
  }
}
```

```sh
/tmp/ploos-edge-module benchmark run --config approved-fixture.json \
  --disk-path /var/lib/ploos-edge --approve-workload \
  --endpoint http://127.0.0.1:18080/fixture --output-dir benchmark-reports
```

For HTTPS, pass the same `--authority` and `--ca` when computing the fingerprint
and running the scenario. The TLS certificate must validate. The only network
destination the client dials is the selected numeric loopback socket. Requests
have a two-second timeout, follow no redirects, use no proxy or credentials,
and close response bodies without consuming them. Verify the route is read-only
and the fixture has no production upstreams. Loopback alone cannot establish
that a route is isolated.

Metadata is optional. An external tool can atomically replace a small JSON file
with an RFC 3339 `observedAt` timestamp, a `software` map with any of `edge`,
`docker`, `compose` and `awareness`, and a `containers` map keyed by configured
aliases. Each container accepts an optional `imageDigest`, sanitized `instance`
token and `restartCount`. Use the same instance token for comparable counters.
Snapshots must be current within the larger of five seconds and two sampling
intervals. The CLI does not connect to Docker for benchmark observations.

## Measurements and report schema

The JSON envelope is `{"report": {...}}`. The report has `schemaVersion` (currently
`"0.1"`), UTC `startedAt`, `elapsedMillis`, `sampleCount`, `interrupted` and optional
`stopReason`. It carries the scenario `config`, a redacted initial `host`
inspection snapshot, `provisionalTarget`, `runtime`, `measurements`,
`missingMeasurements`, `workload` and `evaluation`. Reports are limited to
256 KiB. Disk and cgroup paths, request URLs, response contents and instance
tokens are excluded. Review remaining host and fixture metadata before sharing.

Each measurement has `unit`, `count`, `missing`, `min`, `max` and `average`.
Event deltas also have `total` when observed. Empty measurements use null
statistics and a zero count. The missing list covers empty and partial series.
`runtime` includes initial and final cgroup limits, evidence changes, software
versions, image digests and the count of missing requested metadata samples.
A cgroup limit can be finite, explicitly unlimited at that level, or unknown.
Host effective limits come from host inspection and may be unknown when
ancestors cannot be inspected. Container limit fields are direct cgroup settings.

- Host CPU uses deltas from aggregate `/proc/stat`. Busy excludes idle, I/O
  wait and steal. Steal is reported separately. Guest CPU is already included
  in user counters.
- Host used memory is `MemTotal - MemAvailable`. Swap is separate, with total,
  free and used MiB and swap-in and swap-out page deltas from `/proc/vmstat`.
- Filesystem capacity and utilization come from `statfs`. Used blocks exclude
  free blocks and available space excludes reserved blocks. Growth is measured
  from the first reading on the same visible device and capacity. A decrease
  can reflect legitimate cleanup. Disk utilization is occupied capacity, not
  device throughput or I/O latency.
- Cgroup v2 uses memory current and kernel-recorded peak, CPU microsecond
  deltas expressed as a percentage of one core, and OOM and OOM-kill event
  deltas. Peak may include activity before the run. Reset counters and changed
  cgroup identities invalidate intervals. Container restart deltas require
  fresh snapshots for the same instance, and are usually sparse.
- Network reports observed non-loopback receive and transmit byte rates.
  Changed interface sets and decreasing counters invalidate an interval.
- HTTP latency measures successful response headers and includes connection
  setup. P50 and P95 use nearest rank. Readiness is elapsed time from the
  start of the benchmark, so the operator should record the actual event
  timestamp for recovery timing. Failures include transport, timeout, HTTP
  status and window-ended cancellations.

Samples are taken initially, at scheduled intervals and at normal completion.
Interval metrics require two readings. Averages are arithmetic means of
accepted samples. Short final intervals and scheduling jitter can affect averages.
Measurements reflect the process-visible kernel and filesystem namespaces.
Transient spikes between readings may be missed. The toolkit does not measure
physical thermals, I/O latency, throttling time, hypervisor activity, offline
recovery or application correctness. Sampling itself consumes some resources.

## Qualification and comparison

Agree thresholds before running the workload. Configure maximum observed
`maxHostMemoryMiB`, `maxHostCpuPercent`, `maxDiskGrowthMiB`,
`maxHttpP95Millis`, `maxReadinessMillis`, `maxWorkloadFailures` and
`maxCgroupOomKills`, or minimum observed `minAvailableMemoryMiB`,
`minFreeDiskMiB` and `backupWorkingSpaceMiB`. OOM-kill limits apply per observed
scope across the window. Keep backups and staged restores in the disk budget.
Active requests stop if either safety floor is crossed or unreadable at a sample.

| Evaluation status | Meaning |
| --- | --- |
| `observed` | Completed observation with no configured budget or declared resource check. |
| `within-budget` | Configured checks had sufficient evidence and passed for this run. |
| `budget-violated` | At least one measured or declared resource check exceeded its budget. |
| `incomplete` | Required readings or workload completion are missing, runtime evidence changed, or the run ended early. |

Run `ploos-edge-module host assess` using the full site and registry for actual
dependency, capability and admission review, and retain lifecycle plan blockers
with the test record. Benchmark declared minima are aggregated and checked
with the same resource arithmetic using explicit site capacity, observed
availability and headroom. A passed benchmark is one input to qualification.
Record each test as passed, failed, blocked or untested along with setup,
application checks and operator evidence.

Comparison checks scenario, sampling settings, workload, host class, effective
limits and runtime evidence. It shows both readings and suppresses deltas for
incompatible runs or missing series. It compares means and, for active runs,
HTTP P95 and readiness. Verify identical fixture data, filesystem role and
background activity in the operator record before attributing a change.

## Provisional target checklists

For each row, record the provisioned size, visible capacity, storage layout,
OS, kernel, architecture, swap policy, runtime version and image digests.
Review preflight, security and admission results first. Then run quiet host,
idle platform, Awareness and combined observations when allowed, followed by
stability, pressure observation and recovery. Record skipped or blocked tests
with their reasons. These are provisional qualification targets.

| Target | Profile | Target-specific checks |
| --- | --- | --- |
| 768 MiB KVM VPS | `extreme-lite` | 1 vCPU and 10 GiB provisioned disk. Record installer RAM and disk blockers. Start with passive baseline and check swap and provider console recovery. |
| 1 GiB KVM VPS | `lite` | 1 vCPU and 15 GiB disk. Check available RAM after boot, active swap and image plus backup space before scheduling fixtures. |
| 2 GiB KVM VPS | `standard` | 2 vCPU and 25 GiB disk. Verify quotas and measure combined fixture plus restore staging space. |
| 4 GiB KVM VPS | `plus` | 4 vCPU and 40 GiB disk. Check CPU steal across busy and quiet provider periods and repeat combined stability and restore. |
| Intel N150, 8 GiB | `n150-8g` | 256 GiB SSD reference. Check firmware-visible RAM, idle overhead, sustained thermals and disk/log headroom. |
| Intel N150, 16 GiB | `local-reference` | 256 GiB SSD reference. Run the full reference matrix, offline startup and verified restore to replacement storage. |
| Intel N150, 32 GiB | `n150-32g` | 256 GiB SSD reference. Verify firmware and memory stability and repeat the full matrix, including sustained combined operation. |

For VPS runs, use a disposable Debian 13 KVM guest with the intended vCPU,
disk and RAM, verify private access from inside and outside the firewall,
and exercise off-host encrypted backup and restore. Compare samples across
provider time periods. For Intel N150, use physical equipment at each memory
size and record firmware, power mode, cooling, SSD and memory configuration.
Attach operator evidence for offline operation and real-device behavior.

For extended stability, use the [24-hour passive recipe](../examples/benchmark/stability.json)
and cover representative load, quiet periods and maintenance cycles. Run
additional bounded windows for each planned event and preserve their reports.
Track free space, log retention, swap, readiness and recovery between windows.
Document a multi-day observation as a series of bounded runs.

For hybrid qualification, qualify the local and VPS hosts separately, then test
approved private routes, cross-site latency, loss of WAN or tunnel, access controls
and local continuity, and verify data recovery and placement per host.

## Operator safety

- Run only on an isolated test host or guest with synthetic data, an approved
  fixture route, bounded workloads and a recovery plan. Benchmark execution
  neither provisions services nor changes the production execution boundary.
- Keep installer, admission and deployment gates in force. Ploos Deploy remains
  the deployment engine. For blocked workload steps, retain the blocker as
  qualification evidence.
- Observe pressure without deliberately causing host OOM, filling the disk,
  or introducing destructive load. Use disposable storage and aggregate logs
  externally. Stop manually if host health degrades between samples.
- Keep private access and egress policy in force. Never target live feeds or
  production module endpoints. Before enabling an active probe, verify
  fixture behavior and an independently enforceable resource envelope.
