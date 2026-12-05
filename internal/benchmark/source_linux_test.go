//go:build linux

package benchmark

import (
	"testing"
	"time"
)

func TestLinuxSampling(t *testing.T) {
	files := map[string]string{
		"/proc/meminfo": "MemTotal: 1024 kB\nMemAvailable: 512 kB\nSwapTotal: 1024 kB\nSwapFree: 768 kB\n",
		"/proc/stat":    "cpu 2 0 3 1 0 0 1 0 1 1\n",
		"/proc/vmstat":  "pswpin 2\npswpout broken\n",
	}
	s := sampler{disk: t.TempDir(), read: func(path string) string { return files[path] }}
	out := s.take(time.Now(), nil, 0)
	for metric, want := range map[string]float64{"host.memoryUsed": .5, "host.memoryAvailable": .5, "host.swapUsed": .25} {
		if got, ok := out.gauges[metric]; !ok || got != want {
			t.Errorf("%s = %v (present %t), want %v", metric, got, ok, want)
		}
	}
	if out.counters["host.swapIn"] != 2 || len(out.counters) != 1 || len(out.cpu) != 8 {
		t.Fatalf("unexpected CPU or swap counters: %+v", out)
	}
	if out.gauges["filesystem.capacity"] <= 0 {
		t.Fatal("test filesystem capacity unavailable")
	}
	delete(files, "/proc/meminfo")
	if _, ok := s.take(time.Now(), nil, 0).gauges["host.memoryUsed"]; ok {
		t.Fatal("missing memory used reported as measured")
	}
}

func TestCgroupLimits(t *testing.T) {
	limited := parseLimits("10485760\n", "50000 100000")
	if limited.MemoryMiB == nil || *limited.MemoryMiB != 10 || limited.CPU == nil || *limited.CPU != 500 ||
		limited.MemoryUnlimited || limited.CPUUnlimited {
		t.Fatalf("unexpected finite limits: %+v", limited)
	}
	unlimited := parseLimits("max", "max 100000")
	if !unlimited.CPUUnlimited || !unlimited.MemoryUnlimited || unlimited.CPU != nil || unlimited.MemoryMiB != nil {
		t.Fatalf("unexpected unlimited limits: %+v", unlimited)
	}
	unknown := parseLimits("bad", "max 0")
	if unknown != (Limits{}) {
		t.Fatalf("unexpected unreadable limits: %+v", unknown)
	}
	for _, path := range []string{"/sys/fs/cgroup", "/sys/fs/cgroup/../proc", "/sys/fs/cgroup/benchmark-no-such-path", "/tmp/group"} {
		if ValidateCgroupPath(path) {
			t.Errorf("accepted invalid cgroup path %q", path)
		}
	}
}
