# Hardware

The Intel N150, 16 GB RAM, 1 TB NVMe and wired Ethernet form the reference configuration for evaluating small-business deployments. This configuration is a validation target. Minimum specifications will depend on the chosen modules and measured workload.

A candidate host needs Debian 13 support, Docker Engine with Compose, sufficient persistent storage and a supported container image for each module on the target CPU architecture. Module definitions should declare resource and architecture requirements and avoid binding platform behavior to specific devices.

Evaluate sustained CPU and memory usage, storage growth, and free space for updates and restores. Include recovery on replacement hardware in hardware qualification. Keep backup copies on separate media or another customer-controlled system.
