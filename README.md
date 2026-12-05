# Ploos Edge

Ploos Edge is an open-source, local-first application appliance platform from Ploos AS for small businesses and organizations. It is designed to run modular applications on customer-controlled local servers or private hosted infrastructure, with customer-owned data and routine operation independent of internet access.

The initial reference platform runs Caddy, Homepage and Uptime Kuma on Debian 13. Follow the [installation guide](docs/installation.md) to stage the images and start locally. Ploos Awareness is the first integrated Ploos application module. Production module deployment awaits the Ploos Deploy adapter.

## Platform

- Debian 13 host with Docker Compose for single-appliance deployments.
- Alpine-based containers where practical and Caddy for reverse proxying.
- Intel N150, 16 GiB RAM and 256 GiB SSD as the primary physical qualification target. Local, VPS and hybrid environments are tracked independently of architecture and capacity.
- Ploos Deploy integration for reproducible deployments and Go for future native components.
- Secure defaults, local administration and opt-in remote management.
- Norwegian and English localization for operator and application interfaces.

## Documentation

- [Architecture and Ploos ecosystem](docs/architecture.md)
- [Reference hardware](docs/hardware.md)
- [Module Specification v0.1](docs/module-system.md), [authoring guide](docs/module-authoring.md), and [module CLI](docs/module-cli.md)
- [Local module registry](docs/module-registry.md) and [reference catalog](examples/modules)
- [Module lifecycle planning and local inventory](docs/module-lifecycle.md)
- [Ploos Awareness integration](docs/awareness.md)
- [Ploos Deploy adapter and pilot review](docs/ploos-deploy-adapter.md)
- [Host inspection and resource admission](docs/host-inspection.md)
- [Resource Benchmark Toolkit](docs/resource-benchmark.md) for bounded local observations, report comparison and provisional target checklists.
- [Deployment design](docs/deployment.md), [deployment and resource profiles](docs/deployment-profiles.md), and [qualification plan](docs/deployment-qualification.md)
- [Security architecture](docs/security.md)
- [Backup and recovery](docs/backup-and-recovery.md)
- [Roadmap](ROADMAP.md) and [changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md) and [security reporting](SECURITY.md)

The platform is released under the [MIT License](LICENSE).
