# Install the reference platform

Use a Debian 13 Linux amd64 host with Docker Engine 28 or newer, the Docker Compose plugin, `iproute2`, `util-linux`, and `tzdata`. The installer assumes a rootful local Docker daemon. Use the [reference hardware guide](hardware.md) for sizing. Preflight requires at least 1 GiB of available RAM and 10 GiB free on each relevant filesystem, including Docker's data filesystem. Keep additional space for monitoring data and backups.

## Install and start

1. Obtain a verified Ploos Edge source bundle. From its root, run these commands. At the prompt, type `INSTALL` to create the appliance directories and seed configuration. A repeat install of the same bundle preserves existing service settings and data.

   ```sh
   sudo ./scripts/preflight
   sudo ./scripts/install
   ```

2. Review `/etc/ploos-edge/edge.env`. Keep both bindings on `127.0.0.1` for initial administrator setup. The example uses `edge.home.arpa`, HTTP port 80, HTTPS port 443, and `Europe/Oslo`. Set a lowercase DNS name, an installed IANA time zone, and distinct TCP ports. Use unquoted `KEY=value` lines, one per setting.

3. Stage the pinned images. On a connected appliance, from the bundle root run:

   ```sh
   sudo bash -c 'source scripts/common.sh; load_config /etc/ploos-edge/edge.env; compose pull --policy always'
   ```

   For disconnected installation, load the images through a verified offline bundle and check that the local Docker image store resolves each exact reference printed by `compose config --images`. Where an image archive import loses the manifest digest, stage the image using a method that preserves that digest before disconnecting. Startup only uses images already present.

4. Validate and start the installed stack.

   ```sh
   sudo /opt/ploos-edge/scripts/validate
   sudo /opt/ploos-edge/scripts/start
   sudo /opt/ploos-edge/scripts/status
   ```

   `validate` checks the environment, Compose model and Caddy configuration with the pinned Caddy image. `status` shows container state. `stop` stops services and preserves containers and data. After a configuration edit, stop and start the stack to apply it, then test both HTTPS routes.

## Storage layout

| Directory | Purpose |
| --- | --- |
| `/opt/ploos-edge/` | Versioned Compose definition and lifecycle scripts. |
| `/etc/ploos-edge/` | Site environment and Caddyfile. |
| `/var/lib/ploos-edge/` | Homepage YAML, Uptime Kuma database, and Caddy storage and configuration state. Use a local filesystem with POSIX locking. |
| `/var/log/ploos-edge/` | Reserved for site-managed logs. Container logs use Docker's rotated local log driver. |

## Local DNS and first administrator

For initial setup on the appliance, resolve both names to `127.0.0.1` in your client hosts file. For a remote administrator workstation, forward the appliance's loopback HTTPS port over a trusted SSH connection and map both names to the workstation's loopback address. For the default HTTPS port this is `ssh -N -L 127.0.0.1:443:127.0.0.1:443 user@appliance`. If the client cannot bind port 443, configure a higher HTTPS port before starting and forward the same port. Use the configured HTTPS port in browser URLs when it differs from 443.

1. Establish client trust for Caddy's local CA as described below.
2. Open `https://monitor.edge.home.arpa/setup` using the configured DNS name and port. Create the first Uptime Kuma administrator with a strong, unique password and keep authentication enabled. Complete setup before exposing the monitor to the LAN.
3. Open `https://edge.home.arpa/` to confirm Homepage loads. The seeded Homepage is a links dashboard without a built-in administrator account. Edit its YAML as a host administrator. Restrict access to a trusted client network, or configure access control at Caddy before publishing to a broader audience.

For LAN access, assign the appliance a stable IPv4 address. Add local DNS A records for `PLOOS_HOSTNAME` and `monitor.PLOOS_HOSTNAME`, for example `edge.home.arpa` and `monitor.edge.home.arpa`. Point both to the appliance. Set the HTTP and HTTPS bind addresses to the appliance's LAN IPv4 address, then validate, stop and start. Allow the configured TCP ports only from intended client networks. HTTP redirects to the configured HTTPS port. Docker publishes ports through its own firewall rules, so verify policy from a separate client. Keep Internet router port forwarding disabled.

## Local TLS

Caddy issues certificates from an on-appliance CA by default. Securely copy the public root certificate from `/var/lib/ploos-edge/caddy/data/caddy/pki/authorities/local/root.crt` after startup. Verify its fingerprint through a trusted channel before adding it to the intended clients' trust stores. Protect the CA private key and include the Caddy data directory in encrypted backups.

Sites with their own CA can replace each `tls internal` directive in `/etc/ploos-edge/Caddyfile` with `tls <certificate> <key>` and add the required read-only bind mounts to an operator-managed Compose bundle. Issue certificates for both DNS names and trust the issuing CA on clients. Keep the bundle and site TLS changes with the recovery documentation. Local operation works without public ACME.

## Troubleshooting

- **Preflight rejects a port.** Use `sudo ss -ltnp` to inspect listeners, and `docker ps` to inspect published ports. Free the conflicting binding or choose a different port. Start reports remaining conflicts detected by Docker.
- **Image unavailable.** Stage the exact digest for Linux amd64 and confirm Docker uses the local rootful daemon.
- **Browser rejects TLS.** Check that the browser trusts this appliance's current root CA, both DNS records point to the correct appliance, and host and client clocks are accurate.
- **Homepage rejects the host.** Use the configured hostname and HTTPS port. Avoid accessing the proxy by raw IP.
- **Unexpected response or startup failure.** Inspect `scripts/status` and use the command below to review Compose logs. A short initial 502 can occur while the upstream starts.

  ```sh
  sudo bash -c 'source /opt/ploos-edge/scripts/common.sh; load_installed; compose logs --tail 100'
  ```

## Uninstall

Stop the stack, take and verify a backup of site configuration and persistent data, then remove the project containers and networks:

```sh
sudo /opt/ploos-edge/scripts/stop
sudo bash -c 'source /opt/ploos-edge/scripts/common.sh; load_installed; compose down'
```

Review and archive the four appliance directories before removing them manually. Remove the appliance DNS records and client trust entries if unused. The Docker engine and shared image cache can remain on the host. See [backup and recovery](backup-and-recovery.md) before deleting the original data.
