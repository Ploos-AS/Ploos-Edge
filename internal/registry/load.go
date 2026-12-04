package registry

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Ploos-AS/Ploos-Edge/internal/manifest"
)

var safeManifestPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)

// Load scans each explicitly configured directory and validates all discovered
// manifests. Any error prevents publishing a partial registry.
func Load(directories []string) (*Registry, error) {
	if len(directories) == 0 {
		return nil, fmt.Errorf("configure at least one registry directory")
	}
	var roots []string
	for _, dir := range directories {
		if dir == "" {
			return nil, fmt.Errorf("registry directory must not be empty")
		}
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return nil, fmt.Errorf("registry directory %q: %w", dir, err)
		}
		roots = append(roots, absolute)
	}
	slices.Sort(roots)

	registry := &Registry{entries: []*Entry{}, byID: map[string][]*Entry{}}
	seen := map[string]string{}
	var problems []error
	for i, dir := range roots {
		if i > 0 && roots[i-1] == dir {
			problems = append(problems, fmt.Errorf("duplicate registry directory %q", dir))
			continue
		}
		if err := scan(dir, func(entry *Entry) error {
			location := filepath.Join(dir, filepath.FromSlash(entry.Path))
			key := entry.ref()
			if previous, found := seen[key]; found {
				return fmt.Errorf("duplicate module/version %s (also discovered at %q)", key, previous)
			}
			seen[key] = location
			registry.entries = append(registry.entries, entry)
			return nil
		}); err != nil {
			problems = append(problems, err)
		}
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	slices.SortFunc(registry.entries, func(a, b *Entry) int {
		if result := strings.Compare(a.ID, b.ID); result != 0 {
			return result
		}
		if result := compareVersion(b.Version, a.Version); result != 0 {
			return result
		}
		return strings.Compare(a.Version, b.Version)
	})
	for _, entry := range registry.entries {
		registry.byID[entry.ID] = append(registry.byID[entry.ID], entry)
	}
	return registry, nil
}

// Open each component relative to an already secured descriptor. Checking the
// inode after opening prevents a replaced component from changing the root.
func openRegistryRoot(dir string) (*os.Root, error) {
	volumeRoot := filepath.VolumeName(dir) + string(os.PathSeparator)
	root, err := os.OpenRoot(volumeRoot)
	if err != nil {
		return nil, err
	}
	remainder := strings.TrimPrefix(dir, volumeRoot)
	if remainder == "" {
		return root, nil
	}
	for component := range strings.SplitSeq(remainder, string(os.PathSeparator)) {
		next, err := openDirectory(root, component)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func openDirectory(parent *os.Root, component string) (*os.Root, error) {
	expected, err := parent.Lstat(component)
	if err != nil {
		return nil, err
	}
	if expected.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symbolic links are not allowed in registry roots (component %q)", component)
	}
	if !expected.IsDir() {
		return nil, fmt.Errorf("component %q is not a directory", component)
	}
	child, err := parent.OpenRoot(component)
	if err != nil {
		return nil, err
	}
	current, err := child.Stat(".")
	if err != nil || !os.SameFile(expected, current) {
		child.Close()
		return nil, fmt.Errorf("directory component %q changed during discovery", component)
	}
	return child, nil
}

func scan(dir string, register func(*Entry) error) error {
	root, err := openRegistryRoot(dir)
	if err != nil {
		return fmt.Errorf("registry directory %q: %w", dir, err)
	}
	defer root.Close()

	var problems []error
	fs.WalkDir(root.FS(), ".", func(name string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			problems = append(problems, fmt.Errorf("%q in registry %q: %w", name, dir, walkErr))
			return nil
		}
		if item.Type()&os.ModeSymlink != 0 {
			problems = append(problems, fmt.Errorf("%q in registry %q: symbolic links are not allowed", name, dir))
			return nil
		}
		if !item.IsDir() && isManifest(name) {
			entry, err := readEntry(root, name)
			if err == nil {
				err = register(entry)
			}
			if err != nil {
				problems = append(problems, fmt.Errorf("%q in registry %q: %w", name, dir, err))
			}
		}
		return nil
	})
	return errors.Join(problems...)
}

func isManifest(name string) bool {
	base := path.Base(name)
	return (base == name && (strings.HasSuffix(base, ".yaml") || strings.HasSuffix(base, ".yml"))) ||
		base == "module.yaml" || base == "module.yml" ||
		strings.HasSuffix(base, ".module.yaml") || strings.HasSuffix(base, ".module.yml")
}

func readEntry(root *os.Root, name string) (*Entry, error) {
	if !safeManifestPath.MatchString(name) {
		return nil, fmt.Errorf("unsafe manifest path")
	}
	localName := filepath.FromSlash(name)
	expected, err := root.Lstat(localName)
	if err != nil {
		return nil, err
	}
	if !expected.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular manifest file")
	}
	file, err := root.Open(localName)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !os.SameFile(expected, current) {
		return nil, fmt.Errorf("manifest changed during discovery")
	}

	hash := sha256.New()
	document, err := manifest.Parse(io.TeeReader(file, hash))
	if err != nil {
		return nil, err
	}
	var fields struct {
		Category               string
		Architectures          []string
		MinimumPlatformVersion string
		Dependencies           []dependency
		Conflicts              []string
	}
	if err := json.Unmarshal(document.JSON, &fields); err != nil {
		return nil, err
	}
	return &Entry{
		ID: document.ID, Version: document.Version, Category: fields.Category,
		Status: document.Status, Installable: document.Status == "release",
		SHA256: fmt.Sprintf("%x", hash.Sum(nil)), Path: name, Manifest: document.JSON,
		architectures: fields.Architectures, minimum: fields.MinimumPlatformVersion,
		dependencies: fields.Dependencies, conflicts: fields.Conflicts,
	}, nil
}
