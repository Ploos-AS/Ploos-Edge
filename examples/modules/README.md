# Reference module registry

This local catalog contains three illustrative, non-installable manifests with placeholder artifacts.

- [Ploos Awareness](awareness.yaml)
- [Ploos Knowledge](knowledge.yaml)
- [Ploos Signage](signage.yaml)

From the repository root, use the module CLI to validate the complete catalog.

```sh
go run ./cmd/ploos-edge-module validate-registry --dir examples/modules
```

See the [registry specification](../../docs/module-registry.md) for the directory format and the [CLI guide](../../docs/module-cli.md) for querying the catalog.
