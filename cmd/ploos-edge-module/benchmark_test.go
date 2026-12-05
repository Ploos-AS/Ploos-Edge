package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ploos-AS/Ploos-Edge/internal/benchmark"
)

func TestBenchmarkCLI(t *testing.T) {
	for _, args := range [][]string{
		{"benchmark"}, {"benchmark", "unexpected"}, {"benchmark", "compare", "before"},
		{"benchmark", "run"}, {"benchmark", "run", "--config", "test.json", "--approve-workload"},
		{"benchmark", "run", "--config", "test.json", "--endpoint", "http://127.0.0.1:3456"},
		{"benchmark", "run", "--config", "test.json", "--cgroup", "missing-path"},
		{"benchmark", "fingerprint", "--authority", "edge.test"},
	} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 || out.Len() != 0 {
			t.Errorf("%v returned %d, stdout %q stderr %q", args, code, &out, &errOut)
		}
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"benchmark", "fingerprint", "--endpoint", "http://127.0.0.1:3456"}, &out, &errOut); code != 0 ||
		!strings.HasPrefix(out.String(), "sha256:") {
		t.Fatalf("fingerprint exited %d: %s %s", code, &out, &errOut)
	}
}

func TestBenchmarkCLILocalObservation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux runtime integration")
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	if err := os.WriteFile(config, []byte(`{"scenario":"host-baseline","durationMillis":250,"intervalMillis":250}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"benchmark", "run", "--config", config, "--disk-path", dir, "--json", "--output-dir", dir}, &out, &errOut); code != 0 {
		t.Fatalf("run exited %d: %s", code, &errOut)
	}
	report, err := benchmark.ValidateReport(out.Bytes())
	if err != nil || report.SampleCount < 2 || report.Host.Filesystem.Path != "" {
		t.Fatalf("bad observation: %+v, %v", report, err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "ploos-benchmark-*.json"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("saved report missing: %v %v", paths, err)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil || !bytes.Equal(raw, out.Bytes()) {
		t.Fatalf("saved report differs from stdout: %v", err)
	}
	out.Reset()
	if code := run([]string{"benchmark", "compare", "--json", paths[0], paths[0]}, &out, &errOut); code != 0 ||
		!strings.Contains(out.String(), `"changes"`) {
		t.Fatalf("compare exited %d: %s", code, &errOut)
	}
}
