# Roadmap

## Foundation

- Establish architecture, contribution and disclosure policies, and documentation CI.
- Provide a runnable Compose reference stack, host preflight and appliance lifecycle commands.

## Appliance baseline

- Validate Debian 13 on reference hardware and document portability requirements.
- Define local administration, Caddy routing and the Ploos Deploy integration.
- Publish the [module manifest contract](docs/module-system.md) and read-only validator.
- Publish the [local module registry](docs/module-registry.md) and reference catalog.
- Publish [module lifecycle planning](docs/module-lifecycle.md) and the local inventory.
- Publish the [pinned read-only Ploos Deploy adapter](docs/ploos-deploy-adapter.md).
- Enable module deployment execution after Ploos Deploy adds verified multi-service lifecycle and runtime status support.
- Demonstrate offline provisioning, upgrades and recovery from versioned artifacts.
- Establish English and Norwegian localization conventions and validate both in operator workflows.

## First reference module

- Publish and exercise the [Awareness reference bundle](docs/awareness.md) with shared Edge ingress and offline profile export.
- Verify production installation, upgrades and backup restore through Ploos Deploy.
- Test offline startup, module isolation and recovery on replacement hardware before a pilot.

## Follow-on work

- Prioritize additional [module categories](docs/module-system.md) based on pilot needs.
- Define integration contracts with Ploos Identity and Ploos Core.
- Evaluate opt-in remote management through Ploos Cloud once local administration and recovery are proven.
- Evaluate signed and remote catalog distribution, artifact verification, customer catalogs and Ploos Portal integration.
