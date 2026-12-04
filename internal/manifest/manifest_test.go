package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkInvalid(t *testing.T, manifest, expected string) string {
	t.Helper()
	_, err := Validate(strings.NewReader(manifest))
	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("expected an error containing %q, got %v", expected, err)
	}
	return err.Error()
}

func TestValidManifests(t *testing.T) {
	cases := []struct{ file, id, version, status string }{
		{"testdata/valid/minimal.yaml", "test.sample", "1.2.3", "release"},
		{"../../examples/modules/awareness.yaml", "ploos.awareness", "0.1.0", "illustrative"},
		{"../../examples/modules/knowledge.yaml", "ploos.knowledge", "0.1.0", "illustrative"},
		{"../../examples/modules/signage.yaml", "ploos.signage", "0.1.0", "illustrative"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			got, err := Validate(strings.NewReader(fixture(t, tc.file)))
			if err != nil || got != (Result{ID: tc.id, Version: tc.version, Status: tc.status}) {
				t.Fatalf("unexpected result %+v, %v", got, err)
			}
		})
	}
}

func TestValidExtendedManifest(t *testing.T) {
	base := fixture(t, "testdata/valid/minimal.yaml")
	input := strings.Replace(base, "docker.io/example/worker@", "registry.local:5000/example/my.worker:1.0.0@", 1)
	input = strings.Replace(input, "version: 1.2.3", "version: 1.2.3-rc.1+build.12", 1)
	input = strings.Replace(input, "networkAccess: {egress: []}", `
networkAccess:
  egress:
    - {scope: local, host: "fd00::41", port: 53, protocol: udp, required: true, purpose: Local resolver}
    - {scope: internet, host: updates.example.invalid, port: 443, protocol: tcp, required: false, purpose: Optional updates}
dependencies:
  - {id: test.shared, minimumVersion: 1.0.0}
conflicts: [test.other]
healthChecks:
  - {service: worker, type: tcp, port: 3000, intervalSeconds: 30, timeoutSeconds: 2}
`, 1)
	if result, err := Validate(strings.NewReader(input)); err != nil || result.Version != "1.2.3-rc.1+build.12" {
		t.Fatalf("unexpected result %+v, %v", result, err)
	}
}

func TestInvalidFixtures(t *testing.T) {
	cases := []struct{ name, expected string }{
		{"unknown-version", "/schemaVersion: unsupported version"},
		{"embedded-credential", "possible embedded credential"},
		{"unsafe-path", "/documentation/0/path"},
		{"unpinned-image", "/images/0/reference"},
		{"duplicate-route", "duplicate declaration"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join("testdata", "invalid", tc.name+".yaml")
			err := checkInvalid(t, fixture(t, path), tc.expected)
			if strings.Contains(err, "fixture-value") {
				t.Fatal("diagnostic echoed credential")
			}
		})
	}
}

func TestStrictSchemaAndYAML(t *testing.T) {
	base := fixture(t, "testdata/valid/minimal.yaml")
	for _, tc := range []struct{ name, input, expected string }{
		{"invalid identifier", strings.Replace(base, "test.sample", "Ploos/Awareness", 1), "/id"},
		{"invalid prerelease", strings.Replace(base, "1.2.3", "1.2.3-01", 1), "/version"},
		{"wrong numeric type", strings.Replace(base, "cpuMillis: 50", "cpuMillis: \"50\"", 1), "/resources/cpuMillis"},
		{"missing Norwegian metadata", strings.Replace(base, "nb: {name: Eksempel, description: En lokal testmodul.}", "", 1), "missing property"},
		{"unknown field", base + "installHook: run something\n", "unknown properties"},
		{"secret value", base + "secrets: [{id: API_TOKEN, required: true, value: demo}]\n", "unknown properties"},
		{"configuration default", base + "configuration: [{id: LOCALE, required: false, type: string, default: nb}]\n", "unknown properties"},
		{"duplicate key", base + "version: 2.0.0\n", "duplicate mapping key"},
		{"multiple documents", base + "---\nid: extra\n", "exactly one YAML document"},
		{"invalid YAML", "metadata: [", "invalid YAML syntax"},
		{"empty YAML", "# no manifest\n", "expected one YAML document"},
		{"array schema version", strings.Replace(base, "\"0.1\"", "[0, 1]", 1), "unsupported version"},
		{"anchor", strings.Replace(base, "publisher: Test publisher", "publisher: &p Test publisher", 1), "anchors and aliases"},
		{"merge key", "mapping: {<<: {id: example}}", "without merge keys"},
		{"untrusted tag", strings.Replace(base, "publisher: Test publisher", "publisher: !read Test publisher", 1), "unsupported YAML type"},
		{"absolute data path", strings.Replace(base, "persistentData: []", "persistentData: [{id: state, service: worker, path: /etc}]", 1), "/persistentData/0/path"},
		{"backslash path", strings.Replace(base, "docs/guide.md", `docs\guide.md`, 1), "/documentation/0/path"},
		{"escaped route", base + "routes: [{id: web, host: demo, pathPrefix: /%2e%2e, service: worker, port: 8080}]\n", "/routes/0/pathPrefix"},
		{"health command", base + "healthChecks: [{service: worker, type: exec, port: 80, intervalSeconds: 30, timeoutSeconds: 2}]\n", "/healthChecks/0/type"},
		{"large input", strings.Repeat("x", maxBytes+1), "exceeds"},
		{"deep input", strings.Repeat("[", maxDepth+2) + "null" + strings.Repeat("]", maxDepth+2), "nested too deeply"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkInvalid(t, tc.input, tc.expected) })
	}
}

func TestSemanticValidation(t *testing.T) {
	base := fixture(t, "testdata/valid/minimal.yaml")
	awareness := fixture(t, "../../examples/modules/awareness.yaml")
	for _, tc := range []struct{ name, input, expected string }{
		{"latest with digest", strings.Replace(base, "worker@sha256", "worker:latest@sha256", 1), "/images/0/reference"},
		{"ambiguous registry", strings.Replace(base, "docker.io/", "", 1), "/images/0/reference"},
		{"duplicate services", strings.Replace(base, "composeFiles:", "  - service: worker\n    reference: docker.io/example/worker@sha256:"+strings.Repeat("a", 64)+"\ncomposeFiles:", 1), "/images/1/service"},
		{"compose extension", strings.Replace(base, "compose.yaml", "scripts/install.sh", 1), "/composeFiles/0"},
		{"self dependency", base + "dependencies: [{id: test.sample, minimumVersion: 1.0.0}]\n", "cannot depend on itself"},
		{"dependency conflict", base + "dependencies: [{id: test.other, minimumVersion: 1.0.0}]\nconflicts: [test.other]\n", "/conflicts/0"},
		{"credential configuration", base + "configuration: [{id: ADMIN_PASSWORD, required: true, type: string}]\n", "under secrets"},
		{"missing route", strings.Replace(awareness, "route: web", "route: missing", 1), "unknown route ID"},
		{"missing service", strings.Replace(awareness, "    service: app\n    port: 8080", "    service: missing\n    port: 8080", 1), "unknown image service"},
		{"health timeout", strings.Replace(awareness, "timeoutSeconds: 5", "timeoutSeconds: 31", 1), "must not exceed"},
		{"backup data", strings.Replace(awareness, "data: [app-state]", "data: [missing]", 1), "unknown persistent data ID"},
		{"backup coverage", strings.Replace(awareness, "backup:\n", "  - {id: other, service: app, path: other}\nbackup:\n", 1), "list every"},
		{"overlapping data", strings.Replace(awareness, "backup:\n", "  - {id: other, service: app, path: app}\nbackup:\n", 1), "overlaps an earlier"},
		{"missing recovery document", strings.Replace(awareness, "restoreDocument: recovery", "restoreDocument: missing", 1), "unknown documentation ID"},
		{"invalid egress", strings.Replace(base, "egress: []", "egress: [{scope: local, host: example.test/path, port: 443, protocol: tcp, required: true, purpose: Local API}]", 1), "/networkAccess/egress/0/host"},
		{"mandatory internet", strings.Replace(base, "egress: []", "egress: [{scope: internet, host: example.test, port: 443, protocol: tcp, required: true, purpose: Remote API}]", 1), "/networkAccess/egress/0/required"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkInvalid(t, tc.input, tc.expected) })
	}
}

func TestDiagnosticsAreDeterministic(t *testing.T) {
	base := fixture(t, "testdata/valid/minimal.yaml")
	input := strings.Replace(base, "cpuMillis: 50, memoryMiB: 64", "cpuMillis: 0, memoryMiB: 0", 1) +
		"zzz: true\naaa: false\nmmm: null\n"
	first := checkInvalid(t, input, "unknown properties")
	for range 30 {
		if again := checkInvalid(t, input, "unknown properties"); again != first {
			t.Fatalf("diagnostics changed:\n%s\n%s", first, again)
		}
	}
}
