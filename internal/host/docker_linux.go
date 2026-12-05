//go:build linux

package host

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

const dockerSocket = "/var/run/docker.sock"

func inspectDocker(ctx context.Context, r *Report) {
	probeDocker(ctx, dockerSocket, r)
}

func probeDocker(ctx context.Context, path string, r *Report) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		r.Docker = Unavailable
		return
	}
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return
	}
	transport := &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		},
	}
	queryDocker(ctx, transport, r)
}

func queryDocker(ctx context.Context, transport http.RoundTripper, r *Report) {
	client := http.Client{
		Transport: transport, Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/info", nil)
	if err != nil {
		return
	}
	response, err := client.Do(request)
	if err != nil {
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return
	}
	var details struct {
		ServerVersion   string
		MemoryLimit     *bool
		CPUCfsQuota     *bool
		SecurityOptions []string
		Plugins         *struct{ Network []string }
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxRead+1))
	if err != nil || len(data) > maxRead || json.Unmarshal(data, &details) != nil || details.ServerVersion == "" {
		return
	}
	r.Docker = Available
	r.DockerVersion = value(details.ServerVersion)
	r.Capabilities["memory-limits"] = reported(details.MemoryLimit)
	r.Capabilities["cpu-limits"] = reported(details.CPUCfsQuota)
	if details.Plugins != nil && details.Plugins.Network != nil {
		r.Capabilities["bridge-networking"] = reported(value(slices.Contains(details.Plugins.Network, "bridge")))
	}
	if details.SecurityOptions != nil {
		r.Capabilities["seccomp"] = reported(value(slices.ContainsFunc(details.SecurityOptions, func(s string) bool {
			return s == "name=seccomp" || strings.HasPrefix(s, "name=seccomp,")
		})))
	}
}

func reported(v *bool) Status {
	if v == nil {
		return Unknown
	}
	if *v {
		return Available
	}
	return Unavailable
}
