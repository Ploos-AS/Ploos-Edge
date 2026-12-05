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

	"github.com/Ploos-AS/Ploos-Edge/internal/deployadapter"
	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func runLifecycle(args []string, stdout, stderr io.Writer) int {
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, usage) }
	directory := flags.String("state-dir", "/var/lib/ploos-edge", "local inventory directory")
	var roots []string
	var sitePath string
	var jsonOutput bool
	var trust deployadapter.Trust
	var expected string
	planning := command == "plan" || command == "deploy-preview"
	if planning {
		flags.Func("dir", "local registry directory (repeatable)", func(value string) error {
			roots = append(roots, value)
			return nil
		})
		flags.StringVar(&sitePath, "site", "", "site inputs JSON")
		if command == "plan" {
			flags.BoolVar(&jsonOutput, "json", false, "render JSON plan")
		}
	}
	if command == "deploy-preview" {
		flags.StringVar(&trust.BundleDirectory, "bundle", "", "staged Awareness bundle directory")
		flags.StringVar(&trust.BundleLockSHA256, "bundle-sha256", "", "independently approved artifact-lock SHA-256")
		flags.StringVar(&trust.Executable, "deploy-bin", "", "absolute path to the pinned Deploy executable")
		flags.StringVar(&trust.ExecutableSHA256, "deploy-sha256", "", "independently approved Deploy executable SHA-256")
		flags.Func("expect-sha256", "review checksum to revalidate", func(value string) error {
			if value == "" {
				return errors.New("expected review checksum must not be empty")
			}
			expected = value
			return nil
		})
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	required, maximum := 0, 0
	if command == "inspect-state" {
		required, maximum = 1, 1
	} else if planning {
		required, maximum = 2, 3
	}
	request := lifecycle.Request{Operation: lifecycle.Operation(flags.Arg(0)), ModuleID: flags.Arg(1), Version: flags.Arg(2)}
	if flags.NArg() < required || flags.NArg() > maximum || *directory == "" ||
		(planning && (len(roots) == 0 || sitePath == "" || !request.Operation.Valid())) ||
		(command == "deploy-preview" && (trust.BundleDirectory == "" || trust.BundleLockSHA256 == "" ||
			trust.Executable == "" || trust.ExecutableSHA256 == "")) {
		flags.Usage()
		return 2
	}

	state, err := (lifecycle.Store{Directory: *directory}).Read()
	if err == nil {
		switch command {
		case "plan":
			err = planLifecycle(state, sitePath, roots, request, jsonOutput, stdout)
		case "deploy-preview":
			var plan lifecycle.Plan
			plan, err = buildLifecyclePlan(state, sitePath, roots, request)
			if err == nil {
				var review deployadapter.Review
				review, err = (deployadapter.Adapter{Trust: trust}).Preview(context.Background(), plan, expected)
				if err == nil {
					err = writeJSON(stdout, review)
				}
			}
		default:
			err = queryState(state, command, flags.Arg(0), stdout)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func queryState(state lifecycle.Inventory, command, id string, out io.Writer) error {
	switch command {
	case "list-installed":
		for _, id := range slices.Sorted(maps.Keys(state.Modules)) {
			m := state.Modules[id]
			if _, err := fmt.Fprintf(out, "%s\t%s\tdesired=%s\tobserved=%s\n", id, m.Version, m.Desired, m.Observed); err != nil {
				return err
			}
		}
		return state.CheckReady()
	case "inspect-state":
		m, ok := state.Modules[id]
		if !ok {
			return fmt.Errorf("module %q is not installed", id)
		}
		return writeJSON(out, m)
	case "validate-state":
		if err := state.CheckReady(); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "valid inventory: %d installed modules (revision %d)\n", len(state.Modules), state.Revision)
		return err
	case "export-state":
		return writeJSON(out, state)
	}
	return fmt.Errorf("unsupported state command %q", command)
}

func buildLifecyclePlan(state lifecycle.Inventory, sitePath string, roots []string, request lifecycle.Request) (lifecycle.Plan, error) {
	if err := state.CheckReady(); err != nil {
		return lifecycle.Plan{}, err
	}
	info, err := os.Stat(sitePath)
	if err != nil {
		return lifecycle.Plan{}, err
	}
	if !info.Mode().IsRegular() {
		return lifecycle.Plan{}, fmt.Errorf("site inputs must be a regular file")
	}
	file, err := os.Open(sitePath)
	if err != nil {
		return lifecycle.Plan{}, err
	}
	defer file.Close()
	site, err := lifecycle.ReadSite(file)
	if err != nil {
		return lifecycle.Plan{}, err
	}
	catalog, err := registry.Load(roots)
	if err != nil {
		return lifecycle.Plan{}, err
	}
	return lifecycle.BuildPlan(context.Background(), catalog, state, site, request, nil)
}

func planLifecycle(state lifecycle.Inventory, sitePath string, roots []string, request lifecycle.Request, asJSON bool, out io.Writer) error {
	p, err := buildLifecyclePlan(state, sitePath, roots, request)
	if err != nil {
		return err
	}
	if asJSON {
		err = writeJSON(out, p)
	} else {
		err = writePlan(out, p)
	}
	if err != nil {
		return err
	}
	if len(p.Blockers) > 0 {
		return fmt.Errorf("plan blocked; production Ploos Deploy verification is unavailable")
	}
	return nil
}

func writePlan(w io.Writer, p lifecycle.Plan) error {
	var out []string
	out = append(out, fmt.Sprintf("%s %s (plan %s, inventory revision %d)\n", p.Operation, p.ModuleID, p.ID, p.Revision),
		fmt.Sprintf("  Before: version=%q desired=%s observed=%s\n", p.Before.Version, p.Before.Desired, p.Before.Observed),
		fmt.Sprintf("  After:  version=%q desired=%s observed=%s\n", p.After.Version, p.After.Desired, p.After.Observed))
	if p.NoOp {
		out = append(out, "  No change needed.\n")
	}
	out = append(out, fmt.Sprintf("  Persistent data: %s\n", p.Data.Policy))
	for _, ref := range p.Data.After {
		out = append(out, fmt.Sprintf("    %s\n", ref.Path))
	}
	if p.Backup.Required {
		out = append(out, fmt.Sprintf("  Backup required: %s (restore guide %s)\n", p.Backup.Strategy, p.Backup.RestoreDocument))
	} else {
		out = append(out, "  Backup required: no\n")
	}
	for _, artifact := range p.Verify {
		out = append(out, fmt.Sprintf("  Artifact: %s@%s sha256:%s\n", artifact.ModuleID, artifact.Version, artifact.ManifestSHA256))
	}
	for _, approval := range p.Approvals {
		out = append(out, fmt.Sprintf("  Approval required: %s\n", approval))
	}
	for i, step := range p.Steps {
		out = append(out, fmt.Sprintf("  %d. %s\n", i+1, step))
	}
	for _, blocker := range p.Blockers {
		out = append(out, fmt.Sprintf("  Blocked: %s\n", blocker))
	}
	for _, line := range out {
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
	}
	return nil
}
