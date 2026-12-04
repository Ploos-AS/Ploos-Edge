# Manifest validator CLI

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
