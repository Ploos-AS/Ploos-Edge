package benchmark

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
)

func ptr[T any](value T) *T { return &value }

func baseline() Config {
	return Config{Scenario: "host-baseline", DurationMillis: 250, IntervalMillis: 250}
}

func activeConfig(endpoint *Endpoint) Config {
	c := baseline()
	c.Scenario = "http-dashboard"
	c.Active = true
	c.Fixture = "static-v1"
	c.Concurrency, c.RequestLimit, c.RequestIntervalMillis = 1, 1, 250
	c.EndpointFingerprint = endpoint.Fingerprint()
	c.Budget.MinAvailableMiB, c.Budget.MinFreeDiskMiB = ptr(1.0), ptr(1.0)
	return c
}

func TestConfig(t *testing.T) {
	for _, profile := range []string{"extreme-lite", "lite", "standard", "plus", "local-reference", "n150-8g", "n150-32g"} {
		c := baseline()
		c.ResourceProfile = profile
		target, _ := host.TargetForProfile(profile)
		c.DeploymentProfile = "vps"
		if target.Reference != "" {
			c.DeploymentProfile = "local"
		}
		if err := c.Validate(); err != nil {
			t.Errorf("%s: %v", profile, err)
		}
	}
	e, err := NewEndpoint("http://127.0.0.1:12345/static", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*Config)
	}{
		{"scenario", func(c *Config) { c.Scenario = "unknown" }},
		{"hybrid", func(c *Config) { c.DeploymentProfile = "hybrid" }},
		{"wrong target", func(c *Config) { c.DeploymentProfile, c.ResourceProfile = "vps", "local-reference" }},
		{"sample bound", func(c *Config) { c.DurationMillis = time.Hour.Milliseconds() * 72 }},
		{"period", func(c *Config) { c.IntervalMillis = 249 }},
		{"duplicate alias", func(c *Config) { c.Containers = []string{"edge", "edge"} }},
		{"invalid CPU", func(c *Config) { c.Budget.MaxHostCPUPercent = ptr(101.0) }},
		{"missing safety floor", func(c *Config) { c.Budget.MinAvailableMiB = nil }},
		{"invalid fingerprint", func(c *Config) { c.EndpointFingerprint = "http://127.0.0.1" }},
		{"exhaustion load", func(c *Config) { c.Scenario = "resource-exhaustion" }},
		{"feed load", func(c *Config) { c.Scenario = "feed-refresh" }},
		{"too many requests", func(c *Config) { c.RequestLimit = maxRequests + 1 }},
		{"unapproved", func(c *Config) { c.Active = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := activeConfig(e)
			tc.edit(&c)
			if err := c.Validate(); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	if err := activeConfig(e).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{`{} {}`, `{} trailing`, `{"unknown":1}`} {
		if decode(strings.NewReader(input), new(Config), 1024) == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestCounterDeltasAndAggregation(t *testing.T) {
	start := time.Unix(0, 0)
	first := snapshot{at: start,
		cpu:      parseCPU("cpu 10 5 10 100 10 0 0 4 100 200"),
		counters: map[string]uint64{"host.swapIn": 2, "cgroup.cpu": 500000, "cgroup.oomKills": 1},
		identity: map[string]uint64{"cgroup": 5, "filesystem": 3},
		gauges:   map[string]float64{"filesystem.used": 10, "filesystem.capacity": 100},
	}
	second := snapshot{at: start.Add(time.Second),
		cpu:      parseCPU("cpu 40 5 20 145 15 0 0 14 101 201"),
		counters: map[string]uint64{"host.swapIn": 4, "cgroup.cpu": 2000000, "cgroup.oomKills": 1},
		identity: map[string]uint64{"cgroup": 5, "filesystem": 3},
		gauges:   map[string]float64{"filesystem.used": 8, "filesystem.capacity": 100},
	}
	out := computeSample(&first, &first, second)
	for metric, want := range map[string]float64{"host.cpu": 40, "host.cpuSteal": 10,
		"host.swapIn": 2, "cgroup.cpu": 150, "cgroup.oomKills": 0, "filesystem.growth": -2} {
		if got, ok := out[metric]; !ok || got != want {
			t.Errorf("%s = %v (present %t), want %v", metric, got, ok, want)
		}
	}
	second.identity["cgroup"], second.identity["filesystem"] = 6, 4
	second.counters["host.swapIn"] = 1
	out = computeSample(&first, &first, second)
	for _, metric := range []string{"cgroup.cpu", "filesystem.growth", "host.swapIn", "network.rx"} {
		if _, ok := out[metric]; ok {
			t.Errorf("unexpected evidence for %s", metric)
		}
	}
	var a accumulator
	a.add(0)
	a.add(4)
	s := a.summary(metricSpec{unit: "events", sum: true}, 3)
	if s.Missing != 1 || *s.Min != 0 || *s.Max != 4 || *s.Total != 4 || *s.Average != 2 {
		t.Fatalf("bad summary %+v", s)
	}
	if empty := (accumulator{}).summary(metricSpec{unit: "events", sum: true}, 2); empty.Total != nil || empty.Missing != 2 || empty.Average != nil {
		t.Fatalf("bad missing summary %+v", empty)
	}
}

func TestQualification(t *testing.T) {
	r := Report{Config: baseline(), SampleCount: 2, Metrics: map[string]Summary{}}
	assert := func(want string) {
		t.Helper()
		if got := evaluate(r); got.Status != want {
			t.Fatalf("evaluation = %+v, want %s", got, want)
		}
	}
	assert("observed")
	r.Config.Budget.MaxCgroupOOMKills = ptr(0.0)
	assert("incomplete")
	r.Metrics["cgroup.oomKills"] = Summary{Total: ptr(1.0)}
	assert("budget-violated")
	r.Metrics["cgroup.oomKills"] = Summary{Total: ptr(0.0)}
	assert("within-budget")
	r.Config.Budget.MaxFailures = ptr(0.0)
	assert("incomplete")
	r.Config.Budget.MaxFailures = nil
	r.Config.SiteCapacity = &lifecycle.Resources{CPU: 100, Memory: 200, Storage: 100}
	r.Config.Headroom = &lifecycle.Resources{Memory: 20}
	r.Host = host.Report{EffectiveCPUMillis: ptr(int64(100)), EffectiveAvailable: ptr(int64(200 << 20))}
	r.Config.Declared = []DeclaredModule{
		{ID: "one", Version: "1", Minimum: lifecycle.Resources{CPU: 60, Memory: 90}},
		{ID: "two", Version: "1", Minimum: lifecycle.Resources{CPU: 60, Memory: 90}},
	}
	assert("budget-violated")
	r.Config.Declared = r.Config.Declared[:1]
	assert("within-budget")
	r.Interrupted = true
	assert("incomplete")
}

type fakeSource struct {
	gauges map[string]float64
}

func (s fakeSource) take(at time.Time, _ []string, _ time.Duration) snapshot {
	return snapshot{at: at, gauges: s.gauges}
}

func (fakeSource) limits() map[string]Limits { return nil }

func comparisonHost() host.Report {
	return host.Report{Architecture: ptr("amd64"), OS: ptr("debian"), OSVersion: ptr("13"), Kernel: ptr("6.12"),
		CgroupVersion: ptr(2), EffectiveCPUMillis: ptr(int64(1000)), EffectiveMemoryBytes: ptr(int64(1 << 30)),
		LogicalCPUs: ptr(int64(1)), TotalMemoryBytes: ptr(int64(1 << 30)),
		Filesystem: host.Filesystem{TotalBytes: ptr(int64(10 << 30))}}
}

func TestReportRoundTripAndComparison(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := run(ctx, baseline(), comparisonHost(), fakeSource{map[string]float64{"host.memoryUsed": 5}}, nil)
	var out bytes.Buffer
	if err := HumanReport(&out, r); err != nil || !strings.Contains(out.String(), "unknown") {
		t.Fatalf("human report: %v %s", err, out.String())
	}
	path, err := WriteReport(t.TempDir(), r)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("invalid report permissions: %v %v", info, err)
	}
	if _, err := WriteReport(filepath.Dir(path), r); err == nil {
		t.Fatal("overwrote existing report")
	}
	s, err := ReadReport(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Metrics["host.memoryUsed"] = Summary{Unit: "MiB", Average: ptr(7.0)}
	c := Compare(r, s)
	if !c.Compatible {
		t.Fatalf("unexpected mismatch: %+v", c.Warnings)
	}
	for _, change := range c.Changes {
		switch change.Metric {
		case "host.memoryUsed":
			if change.Delta == nil || *change.Delta != 2 {
				t.Fatalf("bad delta %+v", change)
			}
		case "host.cpu":
			if change.Delta != nil || change.Before != nil || change.After != nil {
				t.Fatalf("unexpected CPU evidence %+v", change)
			}
		}
	}
	s.Host.OSVersion = nil
	c = Compare(r, s)
	if c.Compatible {
		t.Fatal("OS mismatch was ignored")
	}
	for _, change := range c.Changes {
		if change.Delta != nil {
			t.Fatal("incompatible reports emitted a delta")
		}
	}
	raw, err := EncodeReport(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{
		append(bytes.Clone(raw), []byte("{}")...),
		bytes.Replace(raw, []byte(`"schemaVersion": "0.1"`), []byte(`"schemaVersion": "9"`), 1),
		bytes.Replace(raw, []byte(`"unit": "MiB"`), []byte(`"unit": "invalid"`), 1),
	} {
		if _, err := ValidateReport(invalid); err == nil {
			t.Fatal("malformed report accepted")
		}
	}
}

func TestWorkloadBoundaries(t *testing.T) {
	for _, raw := range []string{
		"http://localhost:1234/", "http://192.0.2.1:1234/", "http://127.0.0.1/",
		"http://user@127.0.0.1:1234/", "http://127.0.0.1:1234/?data=1",
		"http://127.0.0.1:1234/#secret", "http://127.0.0.1:1234/a/../b",
	} {
		if _, err := NewEndpoint(raw, "", nil); err == nil {
			t.Errorf("unsafe endpoint accepted: %q", raw)
		}
	}
	var hits atomic.Int32
	endpoint, err := NewEndpoint("http://127.0.0.1:12345/fixture", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	endpoint.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/fixture" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		hits.Add(1)
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"/never"}},
			Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	config := activeConfig(endpoint)
	result := executeWorkload(context.Background(), time.Now(), config, endpoint)
	if hits.Load() != 1 || result.Attempts != 1 || result.Failures["http-status"] != 1 || result.Latency.P95 != nil {
		t.Fatalf("unexpected workload results: %+v", result)
	}
	stopped := run(context.Background(), config, host.Report{}, fakeSource{}, endpoint)
	if stopped.StopReason == "" || hits.Load() != 1 {
		t.Fatalf("safety floor did not prevent requests: %+v", stopped.Workload)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := run(ctx, baseline(), host.Report{}, fakeSource{}, nil)
	if !report.Interrupted || report.SampleCount != 0 || report.Evaluation.Status != "incomplete" {
		t.Fatalf("canceled run: %+v", report)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRequestCancellationAndTimeout(t *testing.T) {
	endpoint := &Endpoint{url: "http://127.0.0.1:1", client: &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}),
		Timeout: 20 * time.Millisecond,
	}}
	if got := endpoint.request(context.Background()).error; got != "timeout" {
		t.Fatalf("client timeout classified as %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := endpoint.request(ctx).error; got != "window-ended" {
		t.Fatalf("cancellation classified as %q", got)
	}
	endpoint.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("test transport")
	})
	if got := endpoint.request(context.Background()).error; got != "transport" {
		t.Fatalf("transport error classified as %q", got)
	}
	endpoint.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	config := activeConfig(endpoint)
	config.Scenario = "recovery"
	result := executeWorkload(context.Background(), time.Now(), config, endpoint)
	if result.Successes != 1 || result.ReadyMillis == nil || result.Latency.P95 == nil {
		t.Fatalf("missing recovery evidence: %+v", result)
	}
}

func TestLoopbackFixture(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("loopback listener denied: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/fixture" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
			w.WriteHeader(http.StatusNoContent)
		}),
	}}
	server.Start()
	defer server.Close()
	endpoint, err := NewEndpoint(server.URL+"/fixture", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	config := activeConfig(endpoint)
	config.DurationMillis = 1000
	config.Budget.MaxFailures = ptr(0.0)
	got := run(context.Background(), config, host.Report{}, fakeSource{map[string]float64{
		"host.memoryAvailable": 10, "filesystem.free": 10,
	}}, endpoint)
	if got.Workload.Successes != 1 || got.Evaluation.Status != "within-budget" {
		t.Fatalf("isolated workload failed: %+v, %+v", got.Workload, got.Evaluation)
	}
}
