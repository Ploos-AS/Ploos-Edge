package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func runHost(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if len(args) == 0 || (args[0] != "inspect" && args[0] != "assess") {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	command := args[0]
	flags := flag.NewFlagSet("host "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, usage) }
	asJSON := flags.Bool("json", false, "render versioned JSON")
	path := flags.String("disk-path", "", "existing local data filesystem path")
	var roots []string
	var sitePath string
	if command == "assess" {
		flags.Func("dir", "local registry directory (repeatable)", func(value string) error {
			roots = append(roots, value)
			return nil
		})
		flags.StringVar(&sitePath, "site", "", "site inputs JSON")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	var err error
	if command == "inspect" && flags.NArg() == 0 {
		report := host.Inspect(context.Background(), dataPath(*path))
		if *asJSON {
			err = writeJSON(stdout, report)
		} else {
			err = writeHost(stdout, report)
		}
	} else if command == "assess" && len(roots) > 0 && sitePath != "" && flags.NArg() > 0 && flags.NArg() <= 128 {
		err = assessHost(sitePath, *path, roots, flags.Args(), *asJSON, stdout)
	} else {
		flags.Usage()
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func dataPath(path string) string {
	if path == "" {
		return "/var/lib/ploos-edge"
	}
	return path
}

func readSiteFile(path string) (lifecycle.Site, error) {
	info, err := os.Stat(path)
	if err != nil {
		return lifecycle.Site{}, err
	}
	if !info.Mode().IsRegular() {
		return lifecycle.Site{}, fmt.Errorf("site inputs must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return lifecycle.Site{}, err
	}
	defer file.Close()
	return lifecycle.ReadSite(file)
}

func assessHost(sitePath, path string, roots, modules []string, asJSON bool, out io.Writer) error {
	site, err := readSiteFile(sitePath)
	if err != nil {
		return err
	}
	catalog, err := registry.Load(roots)
	if err != nil {
		return err
	}
	requests := make([]registry.Selection, 0, len(modules))
	for _, module := range modules {
		id, version, exact := strings.Cut(module, "@")
		if exact && version == "" {
			return fmt.Errorf("module version must follow @")
		}
		requests = append(requests, registry.Selection{ID: id, Version: version})
	}
	assessment, err := lifecycle.Assess(catalog, site, host.Inspect(context.Background(), dataPath(path)), requests)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(out, assessment)
	}
	return writeAssessment(out, assessment)
}

func show[T any](p *T) string {
	if p == nil {
		return "unknown"
	}
	return fmt.Sprint(*p)
}

func writeHost(w io.Writer, r host.Report) error {
	var out strings.Builder
	fmt.Fprintf(&out, "OS: %s %s\nKernel: %s\nArchitecture: %s\nLogical CPUs: %s\n",
		show(r.OS), show(r.OSVersion), show(r.Kernel), show(r.Architecture), show(r.LogicalCPUs))
	fmt.Fprintf(&out, "RAM (bytes): total=%s available=%s; swap=%s\n",
		show(r.TotalMemoryBytes), show(r.AvailableMemoryBytes), show(r.SwapBytes))
	fmt.Fprintf(&out, "Effective CPU (millicores): %s\nEffective RAM (bytes): total=%s available=%s\n",
		show(r.EffectiveCPUMillis), show(r.EffectiveMemoryBytes), show(r.EffectiveAvailable))
	fmt.Fprintf(&out, "Filesystem %q (bytes): total=%s available=%s\n", r.Filesystem.Path,
		show(r.Filesystem.TotalBytes), show(r.Filesystem.FreeBytes))
	fmt.Fprintf(&out, "Virtualization: %s\nCgroups: v%s (scope %s)\nDocker API: %s (%s)\nCompose discovery: %s\n",
		show(r.Virtualization), show(r.CgroupVersion), r.CgroupScope, r.Docker, show(r.DockerVersion), r.Compose)
	for _, name := range slices.Sorted(maps.Keys(r.Capabilities)) {
		fmt.Fprintf(&out, "  %s: %s\n", name, r.Capabilities[name])
	}
	fmt.Fprintf(&out, "Suggested resource profile: %s\n", show(r.SuggestedProfile))
	_, err := io.WriteString(w, out.String())
	return err
}

func writeAssessment(w io.Writer, a lifecycle.Assessment) error {
	var out strings.Builder
	fmt.Fprintf(&out, "Host assessment: %s (declared requirements and host snapshot)\n", a.Status)
	fmt.Fprintf(&out, "Deployment profile: %s\nSelected resource profile: %s\nSuggested resource profile: %s\n",
		label(a.DeploymentProfile), label(a.SelectedResourceProfile), show(a.Host.SuggestedProfile))
	for _, requested := range a.Requested {
		version := requested.Version
		if version == "" {
			version = "any eligible"
		}
		fmt.Fprintf(&out, "Requested %s (%s)\n", requested.ID, version)
	}
	for _, module := range a.Modules {
		fmt.Fprintf(&out, "  %s@%s: %s; recommended memory %s MiB\n", module.ID, module.Version,
			resourceText(&module.Minimum), show(module.RecommendedMemoryMiB))
		for _, dependency := range module.Dependencies {
			fmt.Fprintf(&out, "    Requires %s >= %s\n", dependency.ID, dependency.MinimumVersion)
		}
		for _, dependency := range module.OptionalDependencies {
			fmt.Fprintf(&out, "    Optional %s >= %s\n", dependency.ID, dependency.MinimumVersion)
		}
		for _, endpoint := range module.OptionalEgress {
			fmt.Fprintf(&out, "    Optional egress %s\n", endpoint)
		}
	}
	fmt.Fprintf(&out, "Combined minimum: %s\nCombined recommended memory: %s MiB\nSite capacity: %s\nReserved headroom: %s\n",
		resourceText(a.Minimum), show(a.RecommendedMemoryMiB), resourceText(&a.SiteCapacity), resourceText(a.Headroom))
	fmt.Fprintf(&out, "Observed: %s\nAvailable after reservations and site budget: %s\n", availableText(a.Observed), availableText(a.Available))
	for _, group := range []struct {
		label string
		items []string
	}{{"Resource conflict", a.ResourceConflicts}, {"Unsupported", a.Unsupported}, {"Condition", a.Conditions}, {"Unknown", a.Unknown}} {
		for _, item := range group.items {
			fmt.Fprintf(&out, "  %s: %s\n", group.label, item)
		}
	}
	fmt.Fprintln(&out, "Runtime qualification requires measured workload tests.")
	_, err := io.WriteString(w, out.String())
	return err
}

func label(name string) string {
	if name == "" {
		return "unspecified"
	}
	return name
}

func availableText(r lifecycle.AvailableResources) string {
	return fmt.Sprintf("%s millicores, %s MiB RAM, %s MiB disk", show(r.CPU), show(r.Memory), show(r.Storage))
}

func resourceText(r *lifecycle.Resources) string {
	if r == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d millicores, %d MiB RAM, %d MiB disk", r.CPU, r.Memory, r.Storage)
}
