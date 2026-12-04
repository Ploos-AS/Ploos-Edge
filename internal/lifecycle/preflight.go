package lifecycle

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func installedBundles(catalog *registry.Registry, state Inventory) (map[string]bundle, error) {
	if catalog == nil {
		return nil, fmt.Errorf("no registry snapshot")
	}
	result := map[string]bundle{}
	for _, id := range slices.Sorted(maps.Keys(state.Modules)) {
		module := state.Modules[id]
		entry, err := catalog.Find(id, module.Version)
		if err != nil || !entry.Installable || module.ManifestSHA256 != entry.SHA256 {
			return nil, fmt.Errorf("installed manifest pin is unavailable or mismatched for %s@%s", id, module.Version)
		}
		b, err := loadBundle(entry)
		if err != nil {
			return nil, err
		}
		data := slices.Clone(module.Data)
		slices.SortFunc(data, compareData)
		if !slices.Equal(data, b.data()) {
			return nil, fmt.Errorf("installed data references do not match the manifest for %s@%s", id, module.Version)
		}
		result[id] = b
	}
	return result, nil
}

func checkDependents(installed map[string]bundle, state Inventory, request Request) error {
	for _, id := range slices.Sorted(maps.Keys(installed)) {
		module := state.Modules[id]
		potentiallyActive := module.Desired == Enabled || module.Observed == Enabled ||
			module.Observed == Degraded || module.Observed == Failed
		if request.Operation == Disable && !potentiallyActive {
			continue
		}
		for _, dep := range installed[id].Dependencies {
			if dep.ID == request.ModuleID {
				return fmt.Errorf("%s depends on %s; %s would break the installed dependency", id, request.ModuleID, request.Operation)
			}
		}
	}
	return nil
}

func prepareActivation(p *Plan, catalog *registry.Registry, state Inventory, installed map[string]bundle, site Site, target registry.Target, r Request) error {
	fixed := make(map[string]string, len(state.Modules))
	for id, module := range state.Modules {
		if module.Desired == module.Observed && (p.After.Desired != Enabled || module.Observed == Enabled) {
			fixed[id] = module.Version
		}
	}
	version := r.Version
	if r.Operation == Enable {
		version = p.Before.Version
	}
	entries, err := catalog.ResolveInstalled(r.ModuleID, version, target, fixed)
	if err != nil {
		return err
	}
	// The resolver returns dependencies before the selected root.
	entry := entries[len(entries)-1]
	selected, err := loadBundle(entry)
	if err != nil {
		return err
	}
	p.After.Version = entry.Version
	pinned := artifact(entry)
	p.Artifact = &pinned
	if r.Operation == Upgrade {
		p.Verify = append(p.Verify, artifact(installed[r.ModuleID].entry))
	}
	for _, item := range entries {
		p.Verify = append(p.Verify, artifact(item))
	}
	p.Data.After = selected.data()
	for _, ref := range p.Data.Before {
		if !slices.Contains(p.Data.After, ref) {
			return fmt.Errorf("upgrade would change or remove data reference %s; explicit migration is required", ref.ID)
		}
	}

	bindings := site.Bindings[r.ModuleID]
	p.Bindings.Configuration, err = useReferences(p.Bindings.Configuration, bindings.Configuration, selected.Configuration, "config", r.ModuleID)
	if err != nil {
		return err
	}
	p.Bindings.Secrets, err = useReferences(p.Bindings.Secrets, bindings.Secrets, selected.Secrets, "secret", r.ModuleID)
	if err != nil {
		return err
	}
	for _, dependency := range entries[:len(entries)-1] {
		m := state.Modules[dependency.ID]
		b := installed[dependency.ID]
		if _, err := useReferences(m.Configuration, nil, b.Configuration, "config", dependency.ID); err != nil {
			return err
		}
		if _, err := useReferences(m.Secrets, nil, b.Secrets, "secret", dependency.ID); err != nil {
			return err
		}
	}
	return checkSite(selected, installed, site)
}

func checkSite(selected bundle, installed map[string]bundle, site Site) error {
	id := selected.entry.ID
	total := selected.Resources
	for _, otherID := range slices.Sorted(maps.Keys(installed)) {
		if otherID == id {
			continue
		}
		other := installed[otherID]
		total.add(other.Resources)
		if slices.Contains(selected.Conflicts, otherID) || slices.Contains(other.Conflicts, id) {
			return fmt.Errorf("%s conflicts with installed module %s", id, otherID)
		}
		if err := routeConflicts(selected.Routes, other.Routes, otherID); err != nil {
			return err
		}
	}
	reserved := append([]Route{{Host: "monitor", PathPrefix: "/"}}, site.ReservedRoutes...)
	if err := routeConflicts(selected.Routes, reserved, "appliance"); err != nil {
		return err
	}
	limit := site.Capacity
	if total.CPU > limit.CPU || total.Memory > limit.Memory || total.Storage > limit.Storage {
		return fmt.Errorf("resource budget exceeded: need %d millicores, %d MiB memory, %d MiB storage",
			total.CPU, total.Memory, total.Storage)
	}
	return nil
}

func routeConflicts(proposed, existing []Route, owner string) error {
	for _, route := range proposed {
		for _, other := range existing {
			if route.Host == other.Host && overlaps(route.PathPrefix, other.PathPrefix) {
				return fmt.Errorf("route conflict for %s%s with %s route %s%s", route.Host, route.PathPrefix,
					owner, other.Host, other.PathPrefix)
			}
		}
	}
	return nil
}
