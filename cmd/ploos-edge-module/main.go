// Command ploos-edge-module validates module manifests and queries local registries.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Ploos-AS/Ploos-Edge/internal/manifest"
)

const usage = `Usage: ploos-edge-module validate MANIFEST.yaml [MANIFEST.yaml ...]
       ploos-edge-module list --dir DIR [--category CATEGORY]
       ploos-edge-module inspect --dir DIR ID [VERSION]
       ploos-edge-module versions --dir DIR ID
       ploos-edge-module check-compatibility --dir DIR --arch ARCH --platform VERSION ID [VERSION]
       ploos-edge-module resolve --dir DIR --arch ARCH --platform VERSION ID [VERSION]
       ploos-edge-module validate-registry --dir DIR
       ploos-edge-module export --dir DIR
       ploos-edge-module list-installed [--state-dir DIR]
       ploos-edge-module inspect-state [--state-dir DIR] ID
       ploos-edge-module validate-state [--state-dir DIR]
       ploos-edge-module export-state [--state-dir DIR]
       ploos-edge-module host inspect [--disk-path PATH] [--json]
       ploos-edge-module host assess --dir DIR --site FILE [--disk-path PATH] [--json] ID[@VERSION]...
       ploos-edge-module plan --dir DIR --site FILE [--state-dir DIR] [--json]
                              [--host-check --disk-path PATH] OPERATION ID [VERSION]
       ploos-edge-module deploy-preview --dir DIR --site FILE --bundle DIR --bundle-sha256 HEX
                                  --deploy-bin FILE --deploy-sha256 HEX [--state-dir DIR]
                                  [--expect-sha256 HEX] OPERATION ID [VERSION]

Run ploos-edge-module benchmark --help for resource benchmark commands.

Repeat --dir to combine multiple local registry directories.`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "benchmark":
		return runBenchmark(args[1:], stdout, stderr)
	case "host":
		return runHost(args[1:], stdout, stderr)
	case "list-installed", "inspect-state", "validate-state", "export-state", "plan", "deploy-preview":
		return runLifecycle(args, stdout, stderr)
	case "validate":
	default:
		return runRegistry(args, stdout, stderr)
	}
	if len(args) < 2 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	status := 0
	for _, path := range args[1:] {
		result, err := validateFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "%q: %s\n", path, err)
			status = 1
			continue
		}
		fmt.Fprintf(stdout, "%q: valid %s %s (%s)", path, result.ID, result.Version, result.Status)
		if result.Status == "illustrative" {
			fmt.Fprint(stdout, " — non-installable example")
		}
		fmt.Fprintln(stdout)
	}
	return status
}

func validateFile(path string) (manifest.Result, error) {
	info, err := os.Stat(path)
	if err != nil {
		return manifest.Result{}, err
	}
	if !info.Mode().IsRegular() {
		return manifest.Result{}, fmt.Errorf("expected a regular manifest file")
	}
	file, err := os.Open(path)
	if err != nil {
		return manifest.Result{}, err
	}
	defer file.Close()
	return manifest.Validate(file)
}
