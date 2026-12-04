# ADR 0002. Container runtime

## Status

Accepted

## Context

A single appliance needs a portable, repeatable way to run separately packaged modules.

## Decision

Use Debian 13 with Docker Engine and Docker Compose. Use Caddy for reverse proxying and Alpine-based images where compatible with the workload and its maintenance requirements. Use standard Compose operations instead of Kubernetes or a custom container orchestrator. Use Go for future native components.

## Consequences

Modules declare their compatible CPU architectures and pin image digests. Operators manage resources and lifecycle on the appliance host. Resilience relies on recovery and replacement procedures appropriate to a single host.
