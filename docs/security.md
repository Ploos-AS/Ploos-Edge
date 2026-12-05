# Security architecture

The appliance assumes that LAN clients, module containers and remote management peers cross distinct trust boundaries. The customer controls administrative access and data placement.

- Expose application routes through Caddy. Keep databases and internal services on private container networks. Restrict management endpoints to explicitly authorized networks and accounts.
- Use TLS for application and administrative access. Plan a locally trusted certificate path for disconnected installations.
- Run containers with least privilege and a non-root user where supported. Avoid privileged containers, host networking and Docker socket mounts. Treat access to the Docker daemon as host administration.
- Keep secrets outside versioned bundles. Scope credentials to individual modules and document rotation and recovery. Minimize sensitive log data and give operators control over retention.
- Verify deployment artifacts, pin images by digest and plan host and image security updates. Validate a compatible recovery path before applying state migrations.
- Require explicit authorization for external integrations. Keep telemetry and remote management disabled by default and expose the data and permissions each integration requires.

See the [security policy](../SECURITY.md) for vulnerability reporting.

See the [VPS security model](deployment-profiles.md#vps-security-model) for hosted deployments.

## Reference stack controls

Only Caddy publishes host ports, and both default to loopback. Complete Kuma's first administrator setup over a trusted connection before making the monitor reachable on a LAN. Homepage starts as a links dashboard. Keep sensitive widgets and credential-bearing integrations off the shared dashboard unless the site configures access control.

Neither application mounts the Docker socket. Homepage uses a private internal network shared with Caddy. Kuma uses a separate bridge network with egress so operators can configure monitoring targets. Restrict that egress at the site if needed. The stack uses upstream users, disables privilege escalation, and requires no privileged containers. Host lifecycle operators need access to the local Docker daemon, which grants host-level control.
