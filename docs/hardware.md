# Hardware

The Intel N150, 16 GiB RAM and 256 GiB SSD form the primary physical qualification target. Any suitable candidate can qualify through the same capability and workload checks. See the [deployment and resource profiles](deployment-profiles.md) for all host sizing targets and platform compatibility.

A candidate host needs Debian 13 support, Docker Engine with Compose, sufficient persistent storage and a supported container image for each module on the target CPU architecture. Module definitions should declare resource and architecture requirements and avoid binding platform behavior to specific devices.

Evaluate sustained CPU and memory usage, storage growth, and free space for updates and restores. Include recovery on replacement hardware in hardware qualification. Keep backup copies on separate media or another customer-controlled system.
