package registry

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func load(t *testing.T, roots ...string) *Registry {
	t.Helper()
	r, err := Load(roots)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func entryRefs(entries []*Entry) []string {
	refs := make([]string, len(entries))
	for i, entry := range entries {
		refs[i] = entry.ref()
	}
	return refs
}

func assertRefs(t *testing.T, entries []*Entry, expected ...string) {
	t.Helper()
	if got := entryRefs(entries); !slices.Equal(got, expected) {
		t.Fatalf("got %v, want %v", got, expected)
	}
}

func assertError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want an error containing %q", err, want)
	}
}

func target(t *testing.T, architecture, platform string) Target {
	t.Helper()
	parsed, err := NewTarget(architecture, platform)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func fixtureBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func putFile(t *testing.T, root, name string, data []byte) {
	t.Helper()
	full := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverSortAndExport(t *testing.T) {
	a, b := "testdata/catalog-a", "testdata/catalog-b"
	r := load(t, b, a)
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	assertRefs(t, r.List(""), "demo.automation@1.2.3", "demo.library@2.0.0-rc.1+test", "demo.viewer@1.0.0")
	assertRefs(t, r.List("knowledge"), "demo.library@2.0.0-rc.1+test")
	assertRefs(t, r.List("media"))

	versions, err := r.Versions("demo.library")
	if err != nil {
		t.Fatal(err)
	}
	assertRefs(t, versions, "demo.library@2.0.0-rc.1+test", "demo.library@1.10.0", "demo.library@1.2.0")
	entry, err := r.Find("demo.library", "1.10.0")
	if err != nil {
		t.Fatal(err)
	}
	wantHash := fmt.Sprintf("%x", sha256.Sum256(fixtureBytes(t, filepath.Join(b, entry.Path))))
	if entry.SHA256 != wantHash || !entry.Installable || versions[0].Installable {
		t.Fatalf("unexpected checksum or eligibility: %+v", entry)
	}
	if !strings.Contains(string(entry.Manifest), `"nb"`) {
		t.Fatal("export lost original localized metadata")
	}
	exported, err := json.Marshal(r.Export())
	if err != nil {
		t.Fatal(err)
	}
	reversed, err := json.Marshal(load(t, a, b).Export())
	if err != nil || string(exported) != string(reversed) || strings.Contains(string(exported), "testdata/catalog-") {
		t.Fatalf("export changed with root order or includes local directory names: %v", err)
	}
	if !strings.Contains(string(exported), `"schemaVersion":"0.1","modules":[`) {
		t.Fatalf("unexpected export shape: %s", exported)
	}
	_, err = r.Find("demo.library", "0.0.1")
	assertError(t, err, "unknown version")
	_, err = r.Versions("demo.absent")
	assertError(t, err, "unknown module")
}

func TestEqualPrecedenceKeepsExactVersions(t *testing.T) {
	root := t.TempDir()
	base := string(fixtureBytes(t, "testdata/catalog-a/library.module.yaml"))
	for _, version := range []string{"1.2.0+z", "1.2.0", "1.2.0+a", "1.2.0-rc.10", "1.2.0-rc.2"} {
		putFile(t, root, strings.ReplaceAll(version, "+", "_")+".yaml", []byte(strings.Replace(base, "1.2.0", version, 1)))
	}
	r := load(t, root)
	versions, err := r.Versions("demo.library")
	if err != nil {
		t.Fatal(err)
	}
	assertRefs(t, versions, "demo.library@1.2.0", "demo.library@1.2.0+a", "demo.library@1.2.0+z",
		"demo.library@1.2.0-rc.10", "demo.library@1.2.0-rc.2")
}

func TestDiscoveryRejectsDuplicateAndInvalidManifests(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	data := fixtureBytes(t, "testdata/catalog-a/library.module.yaml")
	putFile(t, first, "first.yaml", data)
	putFile(t, second, "nested/module.yaml", data)
	putFile(t, second, "broken.yaml", []byte("schemaVersion: \"0.2\"\n"))
	catalog, err := Load([]string{first, second})
	if catalog != nil {
		t.Fatal("published a partial catalog")
	}
	assertError(t, err, "duplicate module/version demo.library@1.2.0")
	assertError(t, err, "unsupported version")
	_, err = Load([]string{first, first})
	assertError(t, err, "duplicate registry directory")
	_, err = Load(nil)
	assertError(t, err, "at least one")
	_, err = Load([]string{filepath.Join(first, "missing")})
	assertError(t, err, "registry directory")
	_, err = Load([]string{filepath.Join(first, "first.yaml")})
	assertError(t, err, "registry directory")
}

func TestEmptyRegistry(t *testing.T) {
	r := load(t, t.TempDir())
	data, err := json.Marshal(r.Export())
	if err != nil || string(data) != `{"schemaVersion":"0.1","modules":[]}` {
		t.Fatalf("unexpected empty export: %s, %v", data, err)
	}
}

func TestDiscoveryRejectsUnsafePaths(t *testing.T) {
	data := fixtureBytes(t, "testdata/catalog-a/library.module.yaml")
	root, outside := t.TempDir(), t.TempDir()
	putFile(t, outside, "module.yaml", data)
	link := func(src, dst string) {
		t.Helper()
		if err := os.Symlink(src, dst); err != nil {
			t.Fatal(err)
		}
	}

	link(outside, filepath.Join(root, "escape"))
	link(filepath.Join(outside, "module.yaml"), filepath.Join(root, "escaped.yaml"))
	link("missing.yaml", filepath.Join(root, "dangling.yml"))
	putFile(t, root, "real.yml", data)
	link("real.yml", filepath.Join(root, "inside.yml"))
	putFile(t, root, "bad name/module.yaml", data)
	_, err := Load([]string{root})
	for _, name := range []string{"escape", "escaped.yaml", "dangling.yml", "inside.yml"} {
		assertError(t, err, fmt.Sprintf("%q in registry", name))
	}
	assertError(t, err, "symbolic links are not allowed")
	assertError(t, err, "unsafe manifest path")
	_, err = Load([]string{filepath.Join(root, "escape")})
	assertError(t, err, "symbolic links are not allowed in registry roots")

	if err := os.Mkdir(filepath.Join(outside, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = Load([]string{filepath.Join(root, "escape/child")})
	assertError(t, err, "symbolic links are not allowed in registry roots")
}

func TestReferenceCatalog(t *testing.T) {
	r := load(t, "../../examples/modules")
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	assertRefs(t, r.List(""), "ploos.awareness@0.1.0", "ploos.knowledge@0.1.0", "ploos.signage@0.1.0")
	for _, entry := range r.Export().Modules {
		if entry.Installable || entry.Status != "illustrative" {
			t.Fatalf("example %s must be non-installable", entry.ref())
		}
	}
	_, err := r.Resolve("ploos.awareness", "", target(t, "linux/amd64", "0.1.0"))
	assertError(t, err, "illustrative and non-installable")
}
