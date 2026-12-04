package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func runRegistry(args []string, stdout, stderr io.Writer) int {
	command := args[0]
	minArgs, maxArgs := 0, 0
	switch command {
	case "list", "validate-registry", "export":
	case "inspect", "check-compatibility", "resolve":
		minArgs, maxArgs = 1, 2
	case "versions":
		minArgs, maxArgs = 1, 1
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, usage) }
	var directories []string
	flags.Func("dir", "local registry directory (repeatable)", func(dir string) error {
		if dir == "" {
			return errors.New("registry directory must not be empty")
		}
		directories = append(directories, dir)
		return nil
	})
	var category, arch, platform string
	if command == "list" {
		flags.StringVar(&category, "category", "", "module category")
	}
	targeted := command == "check-compatibility" || command == "resolve"
	if targeted {
		flags.StringVar(&arch, "arch", "", "target architecture")
		flags.StringVar(&platform, "platform", "", "target platform version")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() < minArgs || flags.NArg() > maxArgs || len(directories) == 0 {
		flags.Usage()
		return 2
	}
	var target registry.Target
	if targeted {
		var err error
		target, err = registry.NewTarget(arch, platform)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}

	catalog, err := registry.Load(directories)
	if err == nil {
		err = query(catalog, command, flags.Arg(0), flags.Arg(1), category, target, stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func query(catalog *registry.Registry, command, id, version, category string, target registry.Target, out io.Writer) error {
	switch command {
	case "list":
		return writeEntries(out, catalog.List(category))
	case "versions":
		entries, err := catalog.Versions(id)
		if err != nil {
			return err
		}
		return writeEntries(out, entries)
	case "inspect", "check-compatibility":
		entry, err := catalog.Find(id, version)
		if err != nil {
			return err
		}
		if command == "inspect" {
			return writeJSON(out, entry)
		}
		if err := entry.Compatibility(target); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s@%s: compatible with %s on platform %s (status=%s, installable=%t)\n",
			entry.ID, entry.Version, target.Architecture, target.PlatformVersion, entry.Status, entry.Installable)
		return err
	case "resolve":
		plan, err := catalog.Resolve(id, version, target)
		if err != nil {
			return err
		}
		return writeEntries(out, plan)
	case "validate-registry":
		if err := catalog.Validate(); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "valid registry: %d module versions\n", len(catalog.Export().Modules))
		return err
	case "export":
		return writeJSON(out, catalog.Export())
	}
	return fmt.Errorf("unsupported registry command %q", command)
}

func writeEntries(out io.Writer, entries []*registry.Entry) error {
	for _, entry := range entries {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\tinstallable=%t\n",
			entry.ID, entry.Version, entry.Category, entry.Status, entry.Installable); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
