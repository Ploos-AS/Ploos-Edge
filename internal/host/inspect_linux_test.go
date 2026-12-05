package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(memoryMiB, cpus, diskGiB int64, arch, product string) (probes, map[string]string) {
	files := map[string]string{
		"/etc/os-release":                          "ID=debian\nVERSION_ID=\"13\"\n",
		"/proc/sys/kernel/osrelease":               "6.12.0-fixture\n",
		"/sys/class/dmi/id/product_name":           product,
		"/sys/devices/system/cpu/online":           fmt.Sprintf("0-%d", cpus-1),
		"/proc/meminfo":                            fmt.Sprintf("MemTotal: %d kB\nMemAvailable: %d kB\nSwapTotal: 1024 kB\n", memoryMiB*1024, (memoryMiB-128)*1024),
		"/proc/self/cgroup":                        "0::/tenant/session\n",
		"/proc/self/mountinfo":                     "24 23 0:26 / /sys/fs/cgroup rw - cgroup2 cgroup rw\n",
		"/sys/fs/cgroup/tenant/cpu.max":            "max 100000",
		"/sys/fs/cgroup/tenant/memory.max":         "max",
		"/sys/fs/cgroup/tenant/session/cpu.max":    "max 100000",
		"/sys/fs/cgroup/tenant/session/memory.max": "max",
	}
	return probes{
		read: func(path string) (string, bool) { text, ok := files[path]; return text, ok },
		filesystem: func(path string) Filesystem {
			return Filesystem{Path: path, TotalBytes: value(diskGiB << 30), FreeBytes: value((diskGiB - 2) << 30)}
		},
		docker:     func(_ context.Context, r *Report) { r.Docker = Available },
		namespaces: func() Status { return Available },
		compose:    func() Status { return Available },
		affinity:   int(cpus), arch: arch,
	}, files
}

func TestInspectionProfiles(t *testing.T) {
	for _, tt := range []struct {
		name, arch, product, suggested string
		ram, cpu, disk                 int64
	}{
		{"768 MiB KVM", "amd64", "KVM", "extreme-lite", 768, 1, 10},
		{"1 GiB KVM", "amd64", "KVM", "lite", 1024, 1, 15},
		{"2 GiB KVM", "amd64", "KVM", "standard", 2048, 2, 25},
		{"4 GiB KVM", "amd64", "KVM", "plus", 4096, 4, 40},
		{"N150 reference", "amd64", "Reference physical system", "plus", 16384, 4, 256},
		{"native ARM", "arm64", "", "standard", 2048, 2, 25},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := fixture(tt.ram, tt.cpu, tt.disk, tt.arch, tt.product)
			r := inspect(t.Context(), "/data", p)
			if r.SuggestedProfile == nil || *r.SuggestedProfile != tt.suggested ||
				*r.TotalMemoryBytes != tt.ram<<20 || *r.LogicalCPUs != tt.cpu || *r.SwapBytes != 1<<20 ||
				*r.EffectiveAvailable != (tt.ram-128)<<20 || *r.Architecture != "linux/"+tt.arch ||
				*r.OSVersion != "13" || r.Filesystem.Path != "/data" {
				t.Fatalf("unexpected inspection: %+v", r)
			}
			if tt.product == "KVM" && (r.Virtualization == nil || *r.Virtualization != "kvm") {
				t.Fatal("missing KVM evidence")
			}
			if tt.product != "KVM" && r.Virtualization != nil {
				t.Fatal("fabricated virtualization evidence")
			}
			first, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			second, err := json.Marshal(inspect(t.Context(), "/data", p))
			if err != nil || !bytes.Equal(first, second) || !bytes.Contains(first, []byte(`"schemaVersion":"0.1"`)) {
				t.Fatalf("unexpected JSON: %s, %s, %v", first, second, err)
			}
		})
	}
}

func TestAncestorCgroupRestrictions(t *testing.T) {
	p, files := fixture(4096, 4, 40, "amd64", "KVM")
	p.affinity = 2
	files["/sys/fs/cgroup/tenant/cpu.max"] = "75000 100000"
	files["/sys/fs/cgroup/tenant/memory.max"] = "1073741824"
	files["/sys/fs/cgroup/tenant/memory.current"] = "536870912"
	files["/sys/fs/cgroup/tenant/session/cpu.max"] = "150000 100000"
	files["/sys/fs/cgroup/tenant/session/memory.max"] = "2147483648"
	files["/sys/fs/cgroup/tenant/session/memory.current"] = "268435456"
	r := inspect(t.Context(), "/data", p)
	if *r.EffectiveCPUMillis != 750 || *r.EffectiveMemoryBytes != 1<<30 ||
		*r.EffectiveAvailable != 512<<20 || r.SuggestedProfile != nil {
		t.Fatalf("ignored ancestor: %+v", r)
	}
	delete(files, "/sys/fs/cgroup/tenant/memory.current")
	r = inspect(t.Context(), "/data", p)
	if r.EffectiveMemoryBytes == nil || r.EffectiveAvailable != nil {
		t.Fatalf("unknown ancestor memory usage was treated as known: %+v", r)
	}
	files["/proc/self/mountinfo"] = "24 23 0:26 /tenant /sys/fs/cgroup rw - cgroup2 cgroup rw"
	r = inspect(t.Context(), "/data", p)
	if r.EffectiveMemoryBytes != nil || r.EffectiveCPUMillis != nil {
		t.Fatalf("partial hierarchy reported as complete: %+v", r)
	}
	files["/proc/self/cgroup"] = "5:cpu,cpuacct:/limited\n"
	r = inspect(t.Context(), "/data", p)
	if r.CgroupVersion == nil || *r.CgroupVersion != 1 || r.EffectiveCPUMillis != nil {
		t.Fatalf("legacy hierarchy reported as unrestricted: %+v", r)
	}
}

func TestLowDiskAndMissingRuntime(t *testing.T) {
	p, _ := fixture(768, 1, 10, "amd64", "KVM")
	p.filesystem = func(path string) Filesystem {
		return Filesystem{Path: path, TotalBytes: value(int64(10 << 30)), FreeBytes: value(int64(8 << 20))}
	}
	path := filepath.Join(t.TempDir(), "missing.sock")
	p.docker = func(ctx context.Context, r *Report) { probeDocker(ctx, path, r) }
	p.compose = func() Status { return Unknown }
	r := inspect(t.Context(), "/data", p)
	if *r.Filesystem.FreeBytes != 8<<20 || r.Docker != Unavailable || r.Compose != Unknown ||
		r.DockerVersion != nil || r.Capabilities["memory-limits"] != Unknown {
		t.Fatalf("unexpected degraded report: %+v", r)
	}
}

type runtimeResponse func(*http.Request) (*http.Response, error)

func (f runtimeResponse) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDockerSocketEvidence(t *testing.T) {
	for _, tt := range []struct {
		name    string
		code    int
		body    string
		want    Status
		memory  Status
		seccomp Status
	}{
		{"socket permission denied", 0, "", Unknown, Unknown, Unknown},
		{"API access refused", 403, "", Unknown, Unknown, Unknown},
		{"redirect refused", 307, "", Unknown, Unknown, Unknown},
		{"unrecognized response", 200, "{}", Unknown, Unknown, Unknown},
		{"partial evidence", 200, `{"ServerVersion":"28.0.0","MemoryLimit":true,"SecurityOptions":[]}`, Available, Available, Unavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			r := emptyReport("/data")
			queryDocker(t.Context(), runtimeResponse(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != "GET" || req.URL.String() != "http://docker/info" {
					t.Errorf("unexpected request: %s %s", req.Method, req.URL)
				}
				if tt.code == 0 {
					return nil, os.ErrPermission
				}
				return &http.Response{
					StatusCode: tt.code, Body: io.NopCloser(strings.NewReader(tt.body)),
					Header: http.Header{"Location": {"http://external.invalid/"}},
				}, nil
			}), &r)
			if calls != 1 || r.Docker != tt.want || r.Capabilities["memory-limits"] != tt.memory ||
				r.Capabilities["seccomp"] != tt.seccomp || r.Capabilities["cpu-limits"] != Unknown {
				t.Fatalf("unexpected runtime report: %+v", r)
			}
		})
	}
}
