package lifecycle

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func pointer[T any](value T) *T { return &value }

func assessmentHost() host.Report {
	return host.Report{
		SchemaVersion: host.SchemaVersion,
		OS:            pointer("debian"), OSVersion: pointer("13"), Architecture: pointer("linux/amd64"),
		Docker: host.Available, DockerVersion: pointer("28.0.1"), Compose: host.Available,
		EffectiveCPUMillis: pointer(int64(1000)), EffectiveAvailable: pointer(int64(640 << 20)),
		SwapBytes:  pointer(int64(1024 << 20)),
		Filesystem: host.Filesystem{Path: "/data", FreeBytes: pointer(int64(4096 << 20))},
		Capabilities: map[string]host.Status{
			"bridge-networking": host.Available, "cpu-limits": host.Available, "memory-limits": host.Available,
			"namespaces": host.Available, "seccomp": host.Available,
		},
	}
}

func writeAdmissionFixture(t *testing.T, dir, file, old, replacement, extension string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "catalog", file))
	if err != nil {
		t.Fatal(err)
	}
	content := strings.Replace(string(data), old, replacement, 1) + extension
	if err := os.WriteFile(filepath.Join(dir, replacement+".yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAssessmentAdmission(t *testing.T) {
	dir := t.TempDir()
	const admission = `admission:
  deploymentProfiles: [vps]
  requiredHostCapabilities: []
  recommendedMemoryMiB: 128
`
	writeAdmissionFixture(t, dir, "library.yaml", "demo.library", "demo.library", admission)
	writeAdmissionFixture(t, dir, "app-1.0.0.yaml", "demo.app", "demo.app", admission+`  optionalDependencies: [{id: demo.extra, minimumVersion: 1.0.0}]
`)
	writeAdmissionFixture(t, dir, "app-1.0.0.yaml", "demo.app", "demo.second", admission)
	catalog, err := registry.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	site := Site{
		Architecture: "linux/amd64", PlatformVersion: "0.1.0",
		DeploymentProfile: "vps", ResourceProfile: "extreme-lite",
		Capacity: Resources{CPU: 700, Memory: 384, Storage: 1280},
		Headroom: &Resources{CPU: 100, Memory: 128, Storage: 1024},
	}
	requests := []registry.Selection{{ID: "demo.app"}, {ID: "demo.second", Version: "1.0.0"}}
	for _, tt := range []struct {
		name, want string
		change     func(*Site, *host.Report)
	}{
		{"compatible aggregate", "compatible", func(*Site, *host.Report) {}},
		{"below recommendation", "conditional", func(_ *Site, r *host.Report) { r.EffectiveAvailable = pointer(int64(401 << 20)) }},
		{"combined memory exhaustion despite swap", "insufficient-resources", func(s *Site, _ *host.Report) { s.Headroom.Memory = 500 }},
		{"aggregate exceeds explicit capacity", "insufficient-resources", func(s *Site, _ *host.Report) { s.Capacity.CPU = 100 }},
		{"disk exhausted", "insufficient-resources", func(_ *Site, r *host.Report) { r.Filesystem.FreeBytes = pointer(int64(1100 << 20)) }},
		{"undeclared reserve", "unknown", func(s *Site, _ *host.Report) { s.Headroom = nil }},
		{"disk unknown", "unknown", func(_ *Site, r *host.Report) { r.Filesystem.FreeBytes = nil }},
		{"Docker inaccessible", "unknown", func(_ *Site, r *host.Report) { r.Docker = host.Unknown }},
		{"Docker version too old", "conditional", func(_ *Site, r *host.Report) { r.DockerVersion = pointer("27.0.0") }},
		{"unsupported environment", "unsupported", func(s *Site, _ *host.Report) { s.DeploymentProfile = "local" }},
		{"unsupported capability", "unsupported", func(_ *Site, r *host.Report) { r.Capabilities["seccomp"] = host.Unavailable }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := site
			reserve := *site.Headroom
			input.Headroom = &reserve
			report := assessmentHost()
			tt.change(&input, &report)
			a, err := Assess(catalog, input, report, requests)
			if err != nil {
				t.Fatal(err)
			}
			if a.Status != tt.want || a.Minimum == nil || *a.Minimum != (Resources{150, 192, 128}) ||
				a.RecommendedMemoryMiB == nil || *a.RecommendedMemoryMiB != 384 || len(a.Modules) != 3 ||
				a.Modules[0].ID != "demo.library" || len(a.Modules[1].OptionalDependencies) != 1 {
				t.Fatalf("unexpected assessment: %+v", a)
			}
			if tt.name == "compatible aggregate" {
				returnedAgain, err := Assess(catalog, input, report, requests)
				if err != nil {
					t.Fatal(err)
				}
				first, _ := json.Marshal(a)
				second, _ := json.Marshal(returnedAgain)
				if !bytes.Equal(first, second) {
					t.Fatal("assessment JSON differs for identical inputs")
				}
			}
		})
	}
	for _, tt := range []struct {
		id, version, want string
	}{
		{"demo.unknown", "", "unknown"},
		{"demo.app", "5.0.0", "unknown"},
	} {
		a, err := Assess(catalog, site, assessmentHost(), []registry.Selection{{ID: tt.id, Version: tt.version}})
		if err != nil || a.Status != tt.want || a.Minimum != nil || len(a.Unknown) == 0 {
			t.Fatalf("unexpected unknown-module result: %+v, %v", a, err)
		}
	}
}

func TestAssessmentLegacyAndInvalidDeclarations(t *testing.T) {
	site := Site{
		Architecture: "linux/amd64", PlatformVersion: "0.1.0", DeploymentProfile: "vps",
		Capacity: Resources{CPU: 100, Memory: 100, Storage: 100}, Headroom: &Resources{},
	}
	catalog, err := registry.Load([]string{"testdata/catalog"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := Assess(catalog, site, assessmentHost(), []registry.Selection{{ID: "demo.library"}})
	if err != nil || a.Status != "unknown" || a.Minimum == nil || a.RecommendedMemoryMiB != nil {
		t.Fatalf("legacy requirements were invented or dropped: %+v, %v", a, err)
	}
	for _, extension := range []string{
		"admission: {recommendedMemoryMiB: 63}\n",
		"admission: {deploymentProfiles: [cloud]}\n",
		"admission: {requiredHostCapabilities: [CPU]}\n",
		"admission: {optionalDependencies: [{id: demo.library, minimumVersion: 1.0.0}]}\n",
	} {
		dir := t.TempDir()
		writeAdmissionFixture(t, dir, "app-1.0.0.yaml", "demo.app", "demo.app", extension)
		if _, err := registry.Load([]string{dir}); err == nil {
			t.Errorf("invalid requirements accepted: %s", extension)
		}
	}
	if _, err := ReadSite(strings.NewReader(`{"architecture":"linux/amd64","platformVersion":"0.1.0","capacity":{"cpuMillis":100,"memoryMiB":100},"hostHeadroom":{"memoryMiB":-1}}`)); err == nil {
		t.Fatal("negative headroom accepted")
	}
}

func TestAssessmentRejectsConflictingRequestedRoots(t *testing.T) {
	site := Site{
		Architecture: "linux/amd64", PlatformVersion: "0.1.0",
		Capacity: Resources{CPU: 500, Memory: 512, Storage: 512}, Headroom: &Resources{},
	}
	catalog, err := registry.Load([]string{"testdata/catalog"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := Assess(catalog, site, assessmentHost(), []registry.Selection{
		{ID: "demo.app", Version: "1.0.0"}, {ID: "demo.conflict"},
	})
	if err != nil || a.Status != "unsupported" || a.Minimum != nil || len(a.Unsupported) != 1 ||
		!strings.Contains(a.Unsupported[0], "conflict between") {
		t.Fatalf("unexpected conflicting set result: %+v, %v", a, err)
	}
}
