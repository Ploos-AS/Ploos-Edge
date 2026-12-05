# Module Lifecycle v0.1

The local lifecycle layer reads the [module registry](module-registry.md) and an appliance inventory, then produces a reviewable plan for one module. Planning is read-only. The CLI produces a blocked draft for every effective operation because production Ploos Deploy verification and execution are disabled. It provides no apply command. The [Ploos Deploy adapter](ploos-deploy-adapter.md) can combine an effective Edge plan with a read-only diagnostic from the pinned CLI.

## Inventory and states

The Linux state store uses `modules-state.json` in an existing operator-controlled directory. The default directory is `/var/lib/ploos-edge`. A missing state file represents an empty inventory. A malformed file or unsupported schema version is an error and retains the original bytes.

The inventory records each installed module's exact version and manifest SHA-256, installation timestamp, desired and observed states, configuration and secret handles, persistent data references, and last successful operation with its plan ID. The inventory also records retained data after removal and any unresolved operation journal.

| State | Meaning |
| --- | --- |
| Available | Catalog entry without an installation record. Installability is determined separately by the registry. |
| Installed | Bundle is staged and inactive. |
| Enabled | Desired active service, or observed active and healthy service. |
| Disabled | Desired inactive service, or observed stopped service. |
| Degraded | Observed impairment. |
| Failed | Observed failure or unconfirmed runtime outcome. |

Desired state records the last committed intent and can be Installed, Enabled or Disabled for a recorded module. Degraded and Failed are observations only. An interrupted attempt is recorded separately, so an uncertain runtime change cannot look like a successful state transition.

## Planning rules

| Operation | Preconditions and successful transition |
| --- | --- |
| Install | The selected version is an eligible release and has no installation or unresolved retained-data record. Stage it inactive. Repeating install for the installed version produces a no-op. |
| Enable | The exact installed release and its dependencies are verified. All dependencies must already be desired and observed Enabled. An already enabled and healthy module produces a no-op. |
| Disable | Stop the module and withdraw routes. A potentially active installed dependent blocks the operation. An already disabled and stopped module produces a no-op. |
| Upgrade | Select an explicit newer SemVer. The installed desired and observed states must agree. Keep the activation state, original installation timestamp, and every existing data reference. Repeating the exact installed version produces a no-op. |
| Remove | Require an installed, inactive module with no installed dependents. Remove deployment artifacts, preserve customer data and retain its references. An absent module produces a no-op. |

Install, enable and upgrade check the target architecture and platform version, exact installed dependency versions, required config and secret handles, conflicts in either direction, route overlaps, and the declared resource budget. No operation implicitly installs, upgrades or starts a dependency. Disabled modules reserve their declared resources and routes. The baseline `monitor` subdomain and operator-provided reserved routes also block overlaps. Retiring operations check installed pins and dependents even when the appliance is out of resources. Each effective operation requires verified artifacts.

The site input file is JSON. Use the [test fixture](../internal/lifecycle/testdata/site.json) as a structural example. It declares:

- An `architecture` and `platformVersion` matching the appliance.
- Optional `deploymentProfile` and `resourceProfile` labels from the [profile definitions](deployment-profiles.md#site-input-validation).
- A `capacity` budget in `cpuMillis`, `memoryMiB` and `storageMiB`, available to managed modules after reserving resources for the appliance baseline, backups and retained data.
- Optional `hostHeadroom` in the same dimensions as `capacity`. It supplies explicit reservations for the live advisory assessment.
- Optional per-module `bindings` with `configurationReferences` and `secretReferences`. Values must be opaque `config:handle` and `secret:handle` references. Supply actual settings and credentials to the site's deployment provider separately.
- Optional `reservedRoutes` with a `host` label and `pathPrefix` for additional site routes.

Plans include a deterministic fingerprint, inventory revision and digest, site-input digest, before and expected after states, artifact checksum pins, required approvals, ordered steps, and data and backup impact. Upgrade and remove require a verified backup when persistent data exists. The backup references the currently installed manifest's strategy and recovery guide. Data paths are scoped to `modules/<module-id>/` under appliance state. v0.1 rejects upgrades that rename or remove an existing data reference. If removal leaves retained data, an operator must reconcile it before reinstalling.

Add `--host-check` to request a live advisory assessment alongside an effective install, enable, or upgrade plan. It uses the local host and exact module pins, with the sealed plan and production blockers preserved. See [admission policy](host-inspection.md#admission-policy-and-reservations).

## Durability, interruption and recovery

The Linux store uses shared and exclusive advisory locks on the state-directory descriptor. State updates write and sync a mode-0600 temporary file on the same filesystem, atomically replace the inventory, and sync its directory. Use a local filesystem with locking and rename guarantees and restrict writes to the state directory. The CLI does not create an inventory during reads or planning.

The adapter transaction records a pending plan before requesting an external change. A subsequent successful observation commits the state and clears the journal. Failure or an unexpected observation leaves an unresolved journal and preserves the last successful operation. A journal found on reopen blocks further planning. Inspect it with `export-state` and reconcile the actual runtime with the plan ID before any retry. An interrupted or failed apply may already have changed runtime.

For corrupt state, preserve the original file, inventory backups and module data. Validate a known-good backup in a separate directory with `validate-state --state-dir BACKUP_DIR`, ensuring the backup directory actually contains `modules-state.json`. Reconcile the backup against actual runtime and verified deployment records. With all future adapter writers stopped, an operator can save the corrupt original and replace the inventory by same-filesystem rename of a staged, validated backup with restrictive permissions. Never treat a missing file as evidence that runtime is empty. v0.1 has no automated reset, journal clearing or inventory reconstruction.

## Ploos Deploy adapter contract

The adapter exposes artifact verification for an exact module ID, version and manifest checksum, and applies a reviewed plan keyed by its plan ID. Before handing off, the lifecycle transaction verifies approval, rechecks artifact verification and matches the inventory fingerprint. The real adapter must also confirm the site inputs still match the reviewed digest. The adapter owns local bundle and image provenance, containment and digest verification, resolved reference checks, verification of backup evidence, Compose and Caddy policy checks, deployment actions, and trustworthy runtime observation.

The real adapter must reject privileged services, direct Docker socket mounts and unreviewed hooks. It must preserve the data and configuration identified by the plan and make retries idempotent by plan ID. Site resource measurements and validation of installed dependencies still need real deployment context. The fake adapter exercises the journal in tests without executing deployment artifacts or touching containers. See the [deployment design](deployment.md) and [CLI guide](module-cli.md).
