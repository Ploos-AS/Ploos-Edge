// Command ploos-edge-module validates Ploos Edge module manifests.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Ploos-AS/Ploos-Edge/internal/manifest"
)

const usage = "Usage: ploos-edge-module validate MANIFEST.yaml [MANIFEST.yaml ...]"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if len(args) < 2 || args[0] != "validate" {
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
