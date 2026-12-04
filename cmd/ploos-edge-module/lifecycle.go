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
	if command == "plan" {
		flags.Func("dir", "local registry directory (repeatable)", func(value string) error {
			roots = append(roots, value)
			return nil
		})
		flags.StringVar(&sitePath, "site", "", "site inputs JSON")
		flags.BoolVar(&jsonOutput, "json", false, "render JSON plan")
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
	} else if command == "plan" {
		required, maximum = 2, 3
	}
	request := lifecycle.Request{Operation: lifecycle.Operation(flags.Arg(0)), ModuleID: flags.Arg(1), Version: flags.Arg(2)}
	if flags.NArg() < required || flags.NArg() > maximum || *directory == "" ||
		(command == "plan" && (len(roots) == 0 || sitePath == "" || !request.Operation.Valid())) {
		flags.Usage()
		return 2
	}

	state, err := (lifecycle.Store{Directory: *directory}).Read()
	if err == nil {
		if command == "plan" {
			err = planLifecycle(state, sitePath, roots, request, jsonOutput, stdout)
		} else {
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

func planLifecycle(state lifecycle.Inventory, sitePath string, roots []string, request lifecycle.Request, asJSON bool, out io.Writer) error {
	if err := state.CheckReady(); err != nil {
		return err
	}
	info, err := os.Stat(sitePath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("site inputs must be a regular file")
	}
	file, err := os.Open(sitePath)
	if err != nil {
		return err
	}
	defer file.Close()
	site, err := lifecycle.ReadSite(file)
	if err != nil {
		return err
	}
	catalog, err := registry.Load(roots)
	if err != nil {
		return err
	}
	p, err := lifecycle.BuildPlan(context.Background(), catalog, state, site, request, nil)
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
