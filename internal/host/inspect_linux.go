//go:build linux

package host

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

const maxRead = 1 << 20

type probes struct {
	read       fileReader
	filesystem func(string) Filesystem
	docker     func(context.Context, *Report)
	namespaces func() Status
	compose    func() Status
	affinity   int
	arch       string
}

func Inspect(ctx context.Context, path string) Report {
	return inspect(ctx, path, localProbes(inspectDocker))
}

// InspectLocal reads host metadata without connecting to the container runtime.
func InspectLocal(ctx context.Context, path string) Report {
	return inspect(ctx, path, localProbes(func(context.Context, *Report) {}))
}

func localProbes(docker func(context.Context, *Report)) probes {
	return probes{
		read: readBounded, filesystem: InspectFilesystem, docker: docker, namespaces: namespaces,
		compose: composePlugin, affinity: runtime.NumCPU(), arch: kernelArchitecture(),
	}
}

func inspect(ctx context.Context, path string, p probes) Report {
	r := emptyReport(path)
	if p.arch != "" {
		r.Architecture = value("linux/" + p.arch)
	}
	release := p.read.text("/etc/os-release")
	if release == "" {
		release = p.read.text("/usr/lib/os-release")
	}
	for _, line := range strings.Split(release, "\n") {
		key, raw, _ := strings.Cut(line, "=")
		text := strings.Trim(strings.TrimSpace(raw), `"'`)
		if text == "" {
			continue
		}
		switch key {
		case "ID":
			r.OS = value(text)
		case "VERSION_ID":
			r.OSVersion = value(text)
		}
	}
	if kernel := strings.TrimSpace(p.read.text("/proc/sys/kernel/osrelease")); kernel != "" {
		r.Kernel = value(kernel)
	}
	r.Virtualization = virtualization(p.read.text)
	r.LogicalCPUs = onlineCPUs(p.read.text("/sys/devices/system/cpu/online"))
	if p.affinity > 0 {
		r.EffectiveCPUMillis = value(int64(p.affinity) * 1000)
	}
	for _, line := range strings.Split(p.read.text("/proc/meminfo"), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		size := number(fields[1])
		if size == nil || *size > math.MaxInt64/1024 {
			continue
		}
		bytes := value(*size * 1024)
		switch fields[0] {
		case "MemTotal:":
			r.TotalMemoryBytes = bytes
		case "MemAvailable:":
			r.AvailableMemoryBytes = bytes
		case "SwapTotal:":
			r.SwapBytes = bytes
		}
	}
	r.EffectiveMemoryBytes = r.TotalMemoryBytes
	if r.AvailableMemoryBytes != nil {
		r.EffectiveAvailable = minimum(r.TotalMemoryBytes, r.AvailableMemoryBytes)
	}
	inspectCgroup(&r, p.read)
	r.Filesystem = p.filesystem(path)
	r.Compose = p.compose()
	r.Capabilities["namespaces"] = p.namespaces()
	p.docker(ctx, &r)
	r.SuggestedProfile = suggest(r)
	return r
}

type fileReader func(string) (string, bool)

func (read fileReader) text(path string) string {
	text, _ := read(path)
	return text
}

func readBounded(path string) (string, bool) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxRead+1))
	if err != nil || len(data) > maxRead {
		return "", false
	}
	return string(data), true
}

func InspectFilesystem(path string) Filesystem {
	result := Filesystem{Path: path}
	var stat syscall.Statfs_t
	if syscall.Statfs(path, &stat) == nil && stat.Bsize > 0 {
		blockSize := uint64(stat.Bsize)
		if stat.Blocks <= uint64(math.MaxInt64)/blockSize && stat.Bavail <= stat.Blocks {
			result.TotalBytes = value(int64(stat.Blocks * blockSize))
			result.FreeBytes = value(int64(stat.Bavail * blockSize))
			if stat.Bfree <= stat.Blocks {
				result.UsedBytes = value(int64((stat.Blocks - stat.Bfree) * blockSize))
			}
		}
	}
	return result
}

func virtualization(read func(string) string) *string {
	evidence := strings.ToLower(read("/sys/hypervisor/type") + " " +
		read("/sys/class/dmi/id/sys_vendor") + " " + read("/sys/class/dmi/id/product_name"))
	switch {
	case strings.Contains(evidence, "kvm"):
		return value("kvm")
	case strings.Contains(evidence, "qemu"):
		return value("qemu")
	case strings.Contains(evidence, "xen"):
		return value("xen")
	case strings.Contains(evidence, "vmware"):
		return value("vmware")
	}
	if identifier := strings.TrimSpace(read("/run/systemd/container")); identifier != "" {
		return value("container")
	}
	if strings.Contains(read("/proc/cpuinfo"), "hypervisor") {
		return value("virtualized")
	}
	return nil
}

func onlineCPUs(raw string) *int64 {
	var count, previous int64 = 0, -1
	for _, part := range strings.Split(strings.TrimSpace(raw), ",") {
		first, last, span := strings.Cut(part, "-")
		start, end := number(first), number(first)
		if span {
			end = number(last)
		}
		if start == nil || end == nil || *start <= previous || *end < *start || *end > 1<<20 {
			return nil
		}
		count += *end - *start + 1
		previous = *end
	}
	return value(count)
}

func number(raw string) *int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return value(n)
}

func minimum(a, b *int64) *int64 {
	if a == nil || (b != nil && *b < *a) {
		return b
	}
	return a
}

func composePlugin() Status {
	// A plugin file is evidence of installation only. It is never executed.
	var directories []string
	if home, err := os.UserHomeDir(); err == nil {
		directories = append(directories, filepath.Join(home, ".docker", "cli-plugins"))
	}
	directories = append(directories, "/usr/local/lib/docker/cli-plugins", "/usr/local/libexec/docker/cli-plugins",
		"/usr/lib/docker/cli-plugins", "/usr/libexec/docker/cli-plugins")
	for _, dir := range directories {
		info, err := os.Stat(filepath.Join(dir, "docker-compose"))
		if err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
			return Available
		}
	}
	return Unknown
}

func namespaces() Status {
	for _, namespace := range []string{"mnt", "net", "pid", "ipc", "uts"} {
		if _, err := os.Readlink("/proc/self/ns/" + namespace); err != nil {
			return Unknown
		}
	}
	return Available
}

func kernelArchitecture() string {
	var name syscall.Utsname
	if syscall.Uname(&name) != nil {
		return ""
	}
	var machine []byte
	for _, c := range name.Machine {
		if c == 0 {
			break
		}
		machine = append(machine, byte(c))
	}
	switch string(machine) {
	case "x86_64":
		return "amd64"
	case "aarch64":
		return "arm64"
	default:
		return string(machine)
	}
}
