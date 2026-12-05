# Module CLI

Build the validator with Go 1.24 or newer.

```sh
go build -o /tmp/ploos-edge-module ./cmd/ploos-edge-module
/tmp/ploos-edge-module validate examples/modules/awareness.yaml examples/modules/knowledge.yaml
```

During development, run the CLI directly and run the test suite.

```sh
go run ./cmd/ploos-edge-module validate examples/modules/*.yaml
go test ./...
```

The binary reads one regular UTF-8 YAML file per argument, up to 256 KiB per file. It validates every argument in order and prints valid module IDs, versions and status to stdout. Diagnostics go to stderr and identify the file and a JSON Pointer or YAML source location where available. Valid illustrative manifests are reported as non-installable examples.

| Binary exit code | Meaning |
| --- | --- |
| `0` | All inputs passed, or help was requested. |
| `1` | At least one file could not be read or failed validation. |
| `2` | Invalid command or missing arguments. |

Use the built binary when a script needs to distinguish exit codes. `go run` can return its own status. The schema is embedded. Validation requires no Docker daemon, network, schema downloads, or access to referenced bundle files. Go may download pinned build dependencies when building from source.

The validator checks structure and consistency within each manifest. Credential-shaped text patterns provide an additional guard against common accidental disclosure. Review manifests and scan release artifacts since arbitrary free text can contain secrets that pattern checks cannot identify.

## Local registry commands

Registry commands accept one or more `--dir DIR` options before positional arguments. The [registry specification](module-registry.md) describes discovery, ordering, resolution and eligibility.

| Command | Purpose |
| --- | --- |
| `list --dir DIR [--category CATEGORY]` | Newest matching version per module ID. |
| `inspect --dir DIR ID [VERSION]` | Complete manifest and registry metadata as JSON. Omit the version for the newest record. |
| `versions --dir DIR ID` | All versions of a module in descending SemVer order. |
| `check-compatibility --dir DIR --arch ARCH --platform PLATFORM ID [VERSION]` | Check one exact or newest version against the target. |
| `resolve --dir DIR --arch ARCH --platform PLATFORM ID [VERSION]` | Produce a dependency-first plan of eligible releases. |
| `validate-registry --dir DIR` | Check all manifests and every version's dependency graph. |
| `export --dir DIR` | Export all versions and their checksums as JSON. |

Listing and resolution print tab-separated module IDs, versions, categories, statuses and installable flags. A query error, incompatibility or unsatisfiable plan returns exit code 1. Invalid options or missing arguments return exit code 2.

Use the reference catalog from the repository root.

```sh
/tmp/ploos-edge-module list --dir examples/modules --category awareness
/tmp/ploos-edge-module inspect --dir examples/modules ploos.knowledge 0.1.0
/tmp/ploos-edge-module versions --dir examples/modules ploos.signage
/tmp/ploos-edge-module check-compatibility --dir examples/modules --arch linux/amd64 --platform 0.1.0 ploos.awareness
/tmp/ploos-edge-module validate-registry --dir examples/modules
/tmp/ploos-edge-module export --dir examples/modules
```

A compatible illustrative declaration still reports `installable=false`. The `resolve` command requires release declarations for the requested module and its dependencies.

## Host commands

Use `host inspect [--disk-path PATH] [--json]` to inspect a Linux host and `host assess --dir DIR --site FILE [--disk-path PATH] [--json] ID[@VERSION]...` to assess a module set. See [host inspection and admission](host-inspection.md) for inputs, report states, and exit codes.

## Lifecycle commands

Store queries read the Linux inventory directory. Planning also takes the repeatable registry `--dir` flag and a site input file.

| Command | Purpose |
| --- | --- |
| `list-installed [--state-dir DIR]` | List module versions with both desired and observed state. |
| `inspect-state [--state-dir DIR] ID` | Inspect a single installed module as JSON. |
| `validate-state [--state-dir DIR]` | Check inventory structure and report interrupted operations. |
| `export-state [--state-dir DIR]` | Write the complete inventory and journal as JSON. |
| `plan --dir DIR --site FILE [--state-dir DIR] [--json] OPERATION ID [VERSION]` | Print a read-only operation plan. |

Use `install`, `enable`, `disable`, `upgrade` or `remove` for `OPERATION`. Install accepts an optional exact version. Upgrade requires one. The default state directory is `/var/lib/ploos-edge`. A blocked draft is printed to stdout and returns exit 1. Invalid transitions or preflight failures return exit 1 with a diagnostic. A no-op returns exit 0.

The following command previews enablement from the local release fixture. It reports an artifact-verification blocker and leaves the fixture untouched.

```sh
state_dir=$(mktemp -d)
install -m 0600 internal/lifecycle/testdata/valid-state/modules-state.json "$state_dir/modules-state.json"
/tmp/ploos-edge-module plan --dir internal/lifecycle/testdata/catalog \
  --state-dir "$state_dir" \
  --site internal/lifecycle/testdata/site.json --json enable demo.library
```

See [Module Lifecycle v0.1](module-lifecycle.md) for transition rules, state recovery and the Ploos Deploy boundary.

## Ploos Deploy preview

Use `deploy-preview` to combine an effective Awareness lifecycle plan with a diagnostic from the pinned Deploy CLI. It always emits JSON. Pass the approved bundle lock and executable checksums, and optionally `--expect-sha256` with an earlier review checksum to revalidate the same inputs. A matching review does not authorize any runtime operation. See the [adapter and pilot workflow](ploos-deploy-adapter.md).
