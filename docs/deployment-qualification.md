# Deployment qualification plan v0.1

Qualify a specific combination of deployment environment, architecture, resource profile, bundle and workload on disposable hosts. Use synthetic fixtures and dedicated credentials. Run the reference stack through its documented entry points. Exercise module workloads only through existing isolated integration tests where available. Record production module lifecycle cases as blocked pending the Ploos Deploy capabilities described in the [adapter contract](ploos-deploy-adapter.md).

Use the [Resource Benchmark Toolkit](resource-benchmark.md) to collect bounded local reports and record the target-specific checks alongside them.

## Matrix and run preparation

- Run the Debian 13 amd64 baseline on the N150 reference host and another physical x86-64 host. Test Debian 13 arm64 separately with native pinned images.
- Use real low-resource KVM VPS guests for extreme-lite and lite. Include standard and plus as comparison points. Provision the stated guest sizes, keep nested virtualization out of the test dependencies, and record CPU steal time and disk latency. Local simulations can supplement provider runs.
- For hybrid, pair an independently tested local host and VPS. Repeat functional and recovery tests with the tunnel healthy, interrupted and restored.
- Record host capacity, kernel and runtime versions, preflight and capability checks, firewall policy, swap and filesystem layout, image and bundle digests, fixture revision and size, limits, per-filesystem reserves and workload settings. Use a clean staged baseline and a fixture with representative retained data.
- Before testing, set numerical acceptance limits for startup, latency and error rate at the selected concurrency, CPU and memory headroom, filesystem reserve and storage growth, feed completion, and recovery time and recovery point. Use an external load generator. Sample host and per-container indicators at least every five seconds and collect kernel, cgroup and service counters for transients such as OOM kills. Retain timestamps in UTC and repeat short tests three times from equivalent initial conditions.

## Test procedure

| Test | Procedure and evidence |
| --- | --- |
| Idle memory | After readiness, leave the system idle for 30 minutes. Record median and maximum host RAM, available RAM, swap, and per-service cgroup memory. Take the same readings on the clean host with Docker idle. |
| Peak memory and CPU | Combine the approved concurrent workload, feed refresh and backup. Collect cgroup memory peak and OOM events, host available RAM and pressure, CPU utilization, throttling and guest steal time. Check application latency and errors alongside aggregate CPU. |
| Disk usage | Measure used bytes and free inodes on each backing filesystem before staging and after each workload. Include image layers, logs, persistent data, downloads, backup archives and restore scratch space. Exercise rotation and retention and compare growth with the budget. |
| Startup time | Time from the staged stack start to successful authenticated requests and healthy services. Repeat after a clean guest or host reboot and record per-service readiness and failures. |
| Concurrent users | Replay a fixed request mix with authenticated synthetic users, ramping through one user, intermediate loads and the declared concurrency. Hold each level for 15 minutes. Capture throughput, p95 latency and errors by operation. |
| Feed refresh | Replay versioned fixture responses from an approved isolated endpoint, including timeout and invalid response cases. Compare completion time, CPU, memory, disk growth and application responsiveness with and without user load. Verify that prior feed data survives failed refreshes. |
| Container restart recovery | Restart one service at a time, then restart the reference stack. Measure time to readiness and check routing, sign-in, persistent data, logs and restart counts. |
| Backup and restore | Take a consistent encrypted off-host backup, then restore to a clean replacement host at the same pinned revision. Check fixture records or checksums, application access and elapsed time against accepted recovery objectives. |
| Resource exhaustion | On disposable guests, constrain CPU and memory and approach a bounded test filesystem or quota limit. Attempt admission beyond the site budget using read-only planning. Verify predictable errors, no unrelated service failures or data corruption, retention of the host reserve, and recovery when the constraint lifts. |
| 72-hour stability | Run for 72 continuous hours under the declared recurring user, feed and backup schedules. Compare daily memory and disk trends. Check errors, restarts, OOM events, backup results, and response and recovery thresholds. |

For VPS and hybrid, verify access and firewall behavior with a separate outside client and an authorized WireGuard peer. Check that public ingress is closed by default, that only explicitly approved HTTPS routes become public when configured, and that authentication and private route restrictions hold during restart and tunnel loss.

## Evidence and decision

Publish the matrix with one result per scenario and test. Include the tested revisions, thresholds, measured values, sanitized logs and metrics, and commands or scripts used to replay the fixture. Mark each result passed, failed, blocked or untested and record the reason and follow-up. A published compatibility claim must name the tested envelope and cite its completed evidence. Repeat tests when host, images, profiles, policy or workload changes invalidate the recorded envelope. CI validation, a successful dry run and a successful host preflight are separate evidence from workload qualification.
