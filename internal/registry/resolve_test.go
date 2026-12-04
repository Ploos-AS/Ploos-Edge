package registry

import (
	"fmt"
	"strings"
	"testing"
)

func TestTargetAndCompatibility(t *testing.T) {
	r := load(t, "testdata/catalog-a", "testdata/catalog-b")
	entry, err := r.Find("demo.library", "1.10.0")
	if err != nil {
		t.Fatal(err)
	}
	assertError(t, entry.Compatibility(target(t, "linux/arm64", "9.0.0")), "does not support architecture")
	assertError(t, entry.Compatibility(target(t, "linux/amd64", "2.0.0-rc.2")), "requires platform >= 2.0.0")
	if err := entry.Compatibility(target(t, "linux/amd64", "2.0.0+site")); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"1", "1.2", "v1.2.3", "1.02.3", "1.2.3-01", ""} {
		_, err := NewTarget("linux/amd64", invalid)
		assertError(t, err, "full SemVer")
	}
	_, err = NewTarget("amd64", "1.2.3")
	assertError(t, err, "architecture")
}

func TestResolveTargetAndDependencyOrder(t *testing.T) {
	r := load(t, "testdata/catalog-a", "testdata/catalog-b")
	for _, tc := range []struct{ arch, platform, libraryVersion string }{
		{"linux/amd64", "2.0.0", "1.10.0"},
		{"linux/amd64", "0.1.0", "1.2.0"},
		{"linux/arm64", "3.0.0", "1.2.0"},
	} {
		plan, err := r.Resolve("demo.automation", "", target(t, tc.arch, tc.platform))
		if err != nil {
			t.Fatal(err)
		}
		assertRefs(t, plan, "demo.library@"+tc.libraryVersion, "demo.viewer@1.0.0", "demo.automation@1.2.3")
	}
	_, err := r.Resolve("demo.library", "2.0.0-rc.1+test", target(t, "linux/amd64", "3.0.0"))
	assertError(t, err, "non-installable")
	_, err = r.Resolve("demo.library", "1.10.0", target(t, "linux/amd64", "1.0.0"))
	assertError(t, err, "requires platform")
}

type graphModule struct {
	id, version, annotations string
}

func graph(t *testing.T, modules ...graphModule) *Registry {
	t.Helper()
	base := string(fixtureBytes(t, "testdata/catalog-a/library.module.yaml"))
	root := t.TempDir()
	for i, module := range modules {
		data := strings.NewReplacer("demo.library", module.id, "version: 1.2.0", "version: "+module.version).
			Replace(base) + module.annotations
		putFile(t, root, fmt.Sprintf("module-%d.yaml", i), []byte(data))
	}
	return load(t, root)
}

func TestResolveBacktracksOnReverseConflict(t *testing.T) {
	r := graph(t,
		graphModule{"demo.root", "2.0.0", "dependencies: [{id: demo.a, minimumVersion: 1.0.0}, {id: demo.z, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.a", "1.0.0", "dependencies: [{id: demo.b, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.b", "2.0.0", "conflicts: [demo.z]\n"},
		graphModule{"demo.b", "1.0.0", ""},
		graphModule{"demo.z", "1.0.0", "dependencies: [{id: demo.b, minimumVersion: 1.0.0}]\n"},
	)
	plan, err := r.Resolve("demo.root", "", target(t, "linux/amd64", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	assertRefs(t, plan, "demo.b@1.0.0", "demo.a@1.0.0", "demo.z@1.0.0", "demo.root@2.0.0")
}

func TestResolveEnforcesTransitiveVersionAndTriesOlderRoot(t *testing.T) {
	r := graph(t,
		graphModule{"demo.root", "2.0.0", "dependencies: [{id: demo.a, minimumVersion: 1.0.0}, {id: demo.z, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.root", "1.0.0", "dependencies: [{id: demo.a, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.a", "1.0.0", ""},
		graphModule{"demo.z", "1.0.0", "dependencies: [{id: demo.a, minimumVersion: 2.0.0}]\n"},
	)
	target := target(t, "linux/amd64", "1.0.0")
	_, err := r.Resolve("demo.root", "2.0.0", target)
	assertError(t, err, "requires demo.a >= 2.0.0")
	plan, err := r.Resolve("demo.root", "", target)
	if err != nil {
		t.Fatal(err)
	}
	assertRefs(t, plan, "demo.a@1.0.0", "demo.root@1.0.0")
	assertError(t, r.Validate(), "demo.root@2.0.0")
}

func TestResolveDetectsUnavoidableConflict(t *testing.T) {
	r := graph(t,
		graphModule{"demo.root", "1.0.0", "dependencies: [{id: demo.a, minimumVersion: 1.0.0}, {id: demo.z, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.a", "1.0.0", "conflicts: [demo.z]\n"},
		graphModule{"demo.z", "1.0.0", ""},
	)
	_, err := r.Resolve("demo.root", "", target(t, "linux/amd64", "1.0.0"))
	assertError(t, err, "conflict between demo.z@1.0.0 and demo.a@1.0.0")
	assertError(t, r.Validate(), "conflict between")
	plan, err := r.Resolve("demo.a", "", target(t, "linux/amd64", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	assertRefs(t, plan, "demo.a@1.0.0")
}

func TestCyclesAndAcyclicAlternative(t *testing.T) {
	r := load(t, "testdata/invalid/cycle")
	_, err := r.Resolve("demo.a", "", target(t, "linux/amd64", "1.0.0"))
	assertError(t, err, "dependency cycle: demo.a -> demo.b -> demo.a")
	err = r.Validate()
	assertError(t, err, "demo.a@1.0.0 (linux/amd64)")
	assertError(t, err, "demo.b@1.0.0 (linux/amd64)")

	r = graph(t,
		graphModule{"demo.a", "1.0.0", "dependencies: [{id: demo.b, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.b", "2.0.0", "dependencies: [{id: demo.a, minimumVersion: 1.0.0}]\n"},
		graphModule{"demo.b", "1.0.0", ""},
	)
	plan, err := r.Resolve("demo.a", "", target(t, "linux/amd64", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	assertRefs(t, plan, "demo.b@1.0.0", "demo.a@1.0.0")
	assertError(t, r.Validate(), "demo.b@2.0.0 (linux/amd64): dependency cycle")
}

func TestMissingAndIllustrativeDependencies(t *testing.T) {
	r := graph(t, graphModule{"demo.root", "1.0.0", "dependencies: [{id: demo.missing, minimumVersion: 1.0.0}]\n"})
	_, err := r.Resolve("demo.root", "", target(t, "linux/amd64", "1.0.0"))
	assertError(t, err, "no eligible version of demo.missing >= 1.0.0")
	assertError(t, r.Validate(), "demo.missing")

	base := string(fixtureBytes(t, "testdata/catalog-a/library.module.yaml"))
	root := t.TempDir()
	putFile(t, root, "a.yml", []byte(base+"dependencies: [{id: demo.preview, minimumVersion: 1.0.0}]\n"))
	preview := strings.NewReplacer("demo.library", "demo.preview", "status: release", "status: illustrative").Replace(base)
	putFile(t, root, "b.yml", []byte(preview))
	r = load(t, root)
	_, err = r.Resolve("demo.library", "", target(t, "linux/amd64", "1.0.0"))
	assertError(t, err, "no eligible version of demo.preview")
	assertError(t, r.Validate(), "no eligible version of demo.preview")
}

func TestValidateRequiresDependenciesForEveryArchitecture(t *testing.T) {
	r := load(t, "testdata/catalog-a", "testdata/catalog-b")
	entry, err := r.Find("demo.library", "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	entry.architectures = []string{"linux/amd64"}
	assertError(t, r.Validate(), "demo.viewer@1.0.0 (linux/arm64): no eligible version of demo.library")
}
