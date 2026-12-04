# Ploos Deploy Adapter v0.1

The adapter uses Ploos Deploy `0.1.0-dev` at revision `4771e8f0aa93f200b81cb57c2c552f09486da5f9`. Its supported command boundary is `version`, `plan MANIFEST.json`, and `render MANIFEST.json`. The adapter passes the pinned CLI a JSON document with its documented `name`, `image`, `port` and `health_path` fields. [Pinned command dispatcher](https://github.com/Ploos-AS/Ploos-Deploy/blob/4771e8f0aa93f200b81cb57c2c552f09486da5f9/internal/cli/cli.go) · [Pinned manifest parser](https://github.com/Ploos-AS/Ploos-Deploy/blob/4771e8f0aa93f200b81cb57c2c552f09486da5f9/internal/manifest/manifest.go)

## Supported operations

| Operation | Support for Awareness |
| --- | --- |
| Install | Edge can plan staging an inactive bundle. Deploy's named staging policies do not accept the Awareness bundle. |
| Enable | Edge can plan activation. Deploy has no command to activate a verified multi-service Edge module and its ingress. |
| Disable | Edge can plan stopping a module and withdrawing routes. Deploy has no corresponding stop or disable command. |
| Upgrade | Edge can plan an approved version change with backup requirements. Deploy's guarded update supports its fixed staging policies. It cannot update this bundle. |
| Remove | Edge can plan inactive removal with retained data. Deploy has no data-preserving module remove command. |
| Runtime status | Edge shows the last recorded desired and observed states. Deploy has no public read-only module status command. |

The upstream renderer generates a single app on container port 8080 with a loopback mapping. The adapter derives a Glance sample from the verified Awareness manifest so the operator can review the actual CLI's behavior. The sample excludes FreshRSS, the internal generators, persistent mounts, Edge's Caddy and Homepage, and the real module's network policy. Treat the output as diagnostic. The adapter never submits it to an apply command.

Deploy also implements guarded staging commands and a private runtime observation path for its fixed staging targets. Edge calls none of `prepare`, `deploy`, `update` or `bootstrap`, including their dry-run variants. [Pinned staging policy](https://github.com/Ploos-AS/Ploos-Deploy/blob/4771e8f0aa93f200b81cb57c2c552f09486da5f9/internal/cli/release_policy_linux.go)

## Local trust policy

1. Obtain the exact Deploy checkout through a trusted channel. Review its provenance and build from a clean worktree with cgo disabled and Git build metadata enabled. Put the executable in an operator-controlled path with restrictive permissions. Record its SHA-256 through a separate trusted review.
2. Verify the Edge bundle and its Awareness source provenance independently. Stage the bundle together with the exact Awareness archive under `upstream/`. Approve the SHA-256 of `artifacts.sha256` through the local review process. Keep the staged inputs and approval evidence under trusted ownership.
3. The adapter checks both supplied pins, the clean Deploy VCS build identity, the Edge manifest checksum, all locked bundle and upstream bytes, and the absence of unexpected staged files. It rejects unsafe lock paths, symlinks and non-regular artifacts. These checks establish byte identity against local approvals. Publisher authentication and actual container image verification require separate evidence.
4. The adapter copies the verified CLI bytes into a private temporary directory and uses a fixed argument vector and minimal environment. It neither forwards shell instructions nor resolves credentials. Run previews with an unprivileged account using a protected copy of site inputs and inventory if needed.

A release with valid local checksums is still ineligible for execution. The adapter rejects apply and live runtime status requests before changing local inventory or calling Deploy.

## Pilot review procedure

Follow the [Awareness pilot guide](awareness.md) for N150 sizing, offline inputs, DNS, local TLS and backups. This procedure covers pre-installation review. The pinned version cannot perform a production Awareness installation.

With trusted local checkouts and a staged bundle, build the CLI as follows. Compare the resulting executable hash with the independently reviewed pin before using it.

```sh
CGO_ENABLED=0 go build -buildvcs=true -trimpath -mod=readonly -o /path/to/ploos-deploy ./cmd/ploos-deploy
chmod 0500 /path/to/ploos-deploy
```

Run the Edge CLI with the trusted SHA-256 values. The [test site file](../tests/fixtures/awareness-deploy-site.json) shows the shape of the required references and capacity inputs.

```sh
ploos-edge-module deploy-preview --dir modules --site /path/to/site.json \
  --state-dir /path/to/inventory --bundle /path/to/staged/awareness \
  --bundle-sha256 "$APPROVED_BUNDLE_LOCK_SHA256" \
  --deploy-bin /path/to/ploos-deploy --deploy-sha256 "$APPROVED_DEPLOY_SHA256" \
  install ploos.awareness 0.1.0
```

Review the Edge transitions, dependency and route checks, approvals, data impact and Deploy diagnostic. Save the review checksum to bind the reviewed inputs and both Deploy outputs. Re-run the same command with `--expect-sha256` before relying on the review. This recalculates the Edge plan, verifies the staged artifacts again and reruns the pinned read-only commands. Changes to site inputs, inventory, registry pins, staged bytes or the Deploy transcript either invalidate the checks or cause a review mismatch. Reference values resolved by a future secret provider and actual running services remain outside this preview. A successful checksum match confirms the review only. JSON still reports `executionSupported: false`.

## Recovery and upstream requirements

A failed or interrupted preview creates no deployment journal and writes no inventory. Re-run it only after checking its inputs. If an existing inventory already records an unresolved operation, export and preserve it and follow the [lifecycle recovery procedure](module-lifecycle.md#durability-interruption-and-recovery). Require independently verified runtime evidence before repairing or restoring inventory. The adapter cannot reconcile running state from this upstream revision. It performs no automatic retry, data removal or rollback.

Production use needs these Ploos Deploy capabilities:

- A supported, versioned manifest and renderer for immutable multi-service Compose bundles, with explicit external network attachment, shared Caddy and Homepage reconciliation, and separately resolved configuration and secret references.
- A supported module lifecycle API for staging, activation, deactivation, upgrade and data-preserving removal. Approval and artifact verification must be tied to a plan digest and rechecked before apply.
- A read-only, machine-readable status and reconciliation API with operation identity, applied bundle and image digests, route and health observations, and identifiable interrupted or failed transactions.
- A scoped local execution policy, verified backup evidence and recovery semantics for customer-owned state. Production enablement also requires a physical pilot and authenticated artifact provenance.

## Validation

The public CI tests use a fake executable to exercise the adapter boundary and continue to run the existing real Awareness and Edge smoke test. An operator with authorized access to the private Deploy checkout can run a real read-only integration test locally. It uses temporary files and does not invoke Docker.

```sh
bash tests/deploy-preview.sh /path/to/pinned/Ploos-Deploy /path/to/pinned/Ploos-Awareness
```
