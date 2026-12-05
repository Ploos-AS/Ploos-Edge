package registry

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const maxResolutionAttempts = 100_000

var ErrResolutionLimit = errors.New("dependency resolution exceeded the search limit")

// Resolve finds a compatible release and its dependency closure. Entries are
// in dependency-first order. An empty version permits trying older releases.
func (r *Registry) Resolve(id, version string, target Target) ([]*Entry, error) {
	return r.resolve(id, version, target, nil)
}

// ResolveInstalled limits dependencies to the supplied installed versions. The
// root is selected as usual. No dependency is implicitly installed or upgraded.
func (r *Registry) ResolveInstalled(id, version string, target Target, installed map[string]string) ([]*Entry, error) {
	if installed == nil {
		installed = map[string]string{}
	}
	return r.resolve(id, version, target, installed)
}

func (r *Registry) resolve(id, version string, target Target, fixed map[string]string) ([]*Entry, error) {
	var candidates []*Entry
	if version != "" {
		entry, err := r.Find(id, version)
		if err != nil {
			return nil, err
		}
		candidates = []*Entry{entry}
	} else {
		var err error
		candidates, err = r.Versions(id)
		if err != nil {
			return nil, err
		}
	}
	resolver := solver{registry: r, target: target, releasesOnly: true, fixed: fixed}
	var firstFailure, firstUnavailable error
	for _, entry := range candidates {
		if !entry.Installable {
			if firstUnavailable == nil {
				firstUnavailable = fmt.Errorf("%s is illustrative and non-installable", entry.ref())
			}
			continue
		}
		if err := entry.Compatibility(target); err != nil {
			if firstUnavailable == nil {
				firstUnavailable = err
			}
			continue
		}
		plan, err := resolver.plan(entry)
		if err == nil {
			return plan, nil
		}
		if errors.Is(err, ErrResolutionLimit) {
			return nil, err
		}
		if firstFailure == nil {
			firstFailure = fmt.Errorf("%s: %w", entry.ref(), err)
		}
	}
	if firstFailure != nil {
		return nil, firstFailure
	}
	return nil, firstUnavailable
}

// Validate checks that every version has a resolvable dependency closure for
// every architecture it declares. Architecture is fixed and platform version
// is unbounded because no deployment target has been selected yet.
func (r *Registry) Validate() error {
	var problems []error
	for _, entry := range r.entries {
		architectures := slices.Clone(entry.architectures)
		slices.Sort(architectures)
		for _, architecture := range architectures {
			resolver := solver{
				registry: r, target: Target{Architecture: architecture},
				releasesOnly: entry.Installable,
			}
			if _, err := resolver.plan(entry); err != nil {
				problems = append(problems, fmt.Errorf("%s (%s): %w", entry.ref(), architecture, err))
			}
		}
	}
	return errors.Join(problems...)
}

// Selection requests an exact version or permits any eligible version.
type Selection struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
}

// ResolveSet selects one version per ID across all roots and their dependencies.
// It applies the same release, target and conflict rules as Resolve.
func (r *Registry) ResolveSet(requests []Selection, target Target) ([]*Entry, error) {
	resolver := solver{registry: r, target: target, releasesOnly: true}
	choices := make([][]*Entry, len(requests))
	roots := make([]string, len(requests))
	seen := make(map[string]bool, len(requests))
	for i, request := range requests {
		if seen[request.ID] {
			return nil, fmt.Errorf("duplicate requested module %q", request.ID)
		}
		seen[request.ID] = true
		roots[i] = request.ID
		versions, err := r.Versions(request.ID)
		if err != nil {
			return nil, err
		}
		for _, entry := range versions {
			if (request.Version == "" || request.Version == entry.Version) && entry.Installable && entry.Compatibility(target) == nil {
				choices[i] = append(choices[i], entry)
			}
		}
		if len(choices[i]) == 0 {
			return nil, fmt.Errorf("no eligible release for requested module %q", request.ID)
		}
	}
	selected := make(map[string]*Entry, len(requests))
	var selectRoots func(int) ([]*Entry, error)
	selectRoots = func(index int) ([]*Entry, error) {
		if index == len(roots) {
			return resolver.search(roots, selected)
		}
		var firstFailure error
		ids := slices.Sorted(maps.Keys(selected))
		for _, candidate := range choices[index] {
			resolver.attempts++
			if resolver.attempts > maxResolutionAttempts {
				return nil, ErrResolutionLimit
			}
			err := conflict(candidate, ids, selected)
			if err == nil {
				selected[candidate.ID] = candidate
				var entries []*Entry
				entries, err = selectRoots(index + 1)
				delete(selected, candidate.ID)
				if err == nil || errors.Is(err, ErrResolutionLimit) {
					return entries, err
				}
			}
			if firstFailure == nil {
				firstFailure = err
			}
		}
		return nil, firstFailure
	}
	return selectRoots(0)
}

type solver struct {
	registry     *Registry
	target       Target
	releasesOnly bool
	fixed        map[string]string
	attempts     int
}

func (s *solver) plan(root *Entry) ([]*Entry, error) {
	return s.search([]string{root.ID}, map[string]*Entry{root.ID: root})
}

func (s *solver) search(roots []string, selected map[string]*Entry) ([]*Entry, error) {
	s.attempts++
	if s.attempts > maxResolutionAttempts {
		return nil, ErrResolutionLimit
	}

	ids := slices.Sorted(maps.Keys(selected))
	pending := map[string]string{}
	for _, id := range ids {
		for _, requirement := range selected[id].dependencies {
			if entry, ok := selected[requirement.ID]; ok {
				if compareVersion(entry.Version, requirement.MinimumVersion) < 0 {
					return nil, fmt.Errorf("%s requires %s >= %s, but selected %s", selected[id].ref(),
						requirement.ID, requirement.MinimumVersion, entry.Version)
				}
				continue
			}
			if minimum := pending[requirement.ID]; minimum == "" || compareVersion(requirement.MinimumVersion, minimum) > 0 {
				pending[requirement.ID] = requirement.MinimumVersion
			}
		}
	}
	if len(pending) == 0 {
		return orderedPlan(roots, selected)
	}

	id := slices.Sorted(maps.Keys(pending))[0]
	minimum := pending[id]
	var firstFailure error
	for _, candidate := range s.registry.byID[id] {
		if (s.fixed != nil && s.fixed[id] != candidate.Version) || compareVersion(candidate.Version, minimum) < 0 || (s.releasesOnly && !candidate.Installable) ||
			candidate.Compatibility(s.target) != nil {
			continue
		}

		err := conflict(candidate, ids, selected)
		if err == nil {
			selected[id] = candidate
			var plan []*Entry
			plan, err = s.search(roots, selected)
			delete(selected, id)
			if err == nil {
				return plan, nil
			}
			if errors.Is(err, ErrResolutionLimit) {
				return nil, err
			}
		}
		if firstFailure == nil {
			firstFailure = err
		}
	}
	if firstFailure != nil {
		return nil, firstFailure
	}
	if s.fixed != nil {
		return nil, fmt.Errorf("dependency %s requires an eligible installed version >= %s for %s", id, minimum, s.target.Architecture)
	}
	return nil, fmt.Errorf("no eligible version of %s >= %s for %s", id, minimum, s.target.Architecture)
}

func conflict(candidate *Entry, ids []string, selected map[string]*Entry) error {
	for _, id := range ids {
		other := selected[id]
		if slices.Contains(candidate.conflicts, id) || slices.Contains(other.conflicts, candidate.ID) {
			return fmt.Errorf("conflict between %s and %s", candidate.ref(), other.ref())
		}
	}
	return nil
}

func orderedPlan(roots []string, selected map[string]*Entry) ([]*Entry, error) {
	var plan []*Entry
	var stack []string
	active, done := map[string]int{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if start, ok := active[id]; ok {
			cycle := append(slices.Clone(stack[start:]), id)
			return fmt.Errorf("dependency cycle: %s", strings.Join(cycle, " -> "))
		}
		if done[id] {
			return nil
		}
		entry := selected[id]
		active[id] = len(stack)
		stack = append(stack, id)
		children := slices.Clone(entry.dependencies)
		slices.SortFunc(children, func(a, b dependency) int { return strings.Compare(a.ID, b.ID) })
		for _, child := range children {
			if err := visit(child.ID); err != nil {
				return err
			}
		}
		delete(active, id)
		stack = stack[:len(stack)-1]
		done[id] = true
		plan = append(plan, entry)
		return nil
	}
	for _, root := range roots {
		if err := visit(root); err != nil {
			return nil, err
		}
	}
	return plan, nil
}
