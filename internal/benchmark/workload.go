package benchmark

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	route = regexp.MustCompile(`^/[a-zA-Z0-9_./~-]*$`)
	dns   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)
)

type Endpoint struct {
	url         string
	authority   string
	fingerprint string
	client      *http.Client
}

func NewEndpoint(raw, authority string, ca []byte) (*Endpoint, error) {
	if len(raw) > 1024 || len(authority) > 253 || (authority != "" && !dns.MatchString(authority)) {
		return nil, invalid("invalid synthetic endpoint")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || u.Opaque != "" || u.RawPath != "" {
		return nil, invalid("use a numeric loopback HTTP(S) endpoint without credentials, query or fragment")
	}
	address, ipErr := netip.ParseAddr(u.Hostname())
	port, portErr := strconv.ParseUint(u.Port(), 10, 16)
	if ipErr != nil || !address.IsLoopback() || address.Zone() != "" || portErr != nil || port == 0 {
		return nil, invalid("endpoint requires a numeric loopback address and explicit port")
	}
	if u.Path == "" {
		u.Path = "/"
	}
	if !route.MatchString(u.Path) || path.Clean(u.Path) != u.Path {
		return nil, invalid("endpoint path must be a plain synthetic fixture or dashboard path")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: authority}
	if len(ca) > 0 {
		tlsConfig.RootCAs = x509.NewCertPool()
		if u.Scheme != "https" || !tlsConfig.RootCAs.AppendCertsFromPEM(ca) {
			return nil, invalid("expected a valid TLS CA for an HTTPS endpoint")
		}
	}
	socket := net.JoinHostPort(address.String(), strconv.FormatUint(port, 10))
	transport := &http.Transport{
		DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 16 << 10,
		TLSClientConfig: tlsConfig,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", socket)
		},
	}
	caDigest := sha256.Sum256(ca)
	fingerprint := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%x", u.String(), authority, caDigest)))
	client := &http.Client{
		Transport: transport, Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Endpoint{u.String(), authority, fmt.Sprintf("sha256:%x", fingerprint), client}, nil
}

func (e *Endpoint) Fingerprint() string { return e.fingerprint }

type Workload struct {
	Attempts    int            `json:"attempts"`
	Successes   int            `json:"successes"`
	Failures    map[string]int `json:"failures"`
	Latency     Summary        `json:"httpLatency"`
	ReadyMillis *float64       `json:"readinessMillis"`
}

type requestResult struct {
	start time.Time
	end   time.Time
	error string
}

func (e *Endpoint) request(ctx context.Context) requestResult {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.url, nil)
	if err != nil {
		return requestResult{start, time.Now(), "transport"}
	}
	if e.authority != "" {
		req.Host = e.authority
	}
	response, err := e.client.Do(req)
	end := time.Now()
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return requestResult{start, end, "window-ended"}
		case isTimeout(err):
			return requestResult{start, end, "timeout"}
		default:
			return requestResult{start, end, "transport"}
		}
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return requestResult{start, end, "http-status"}
	}
	return requestResult{start, end, ""}
}

func isTimeout(err error) bool {
	timeout, ok := err.(net.Error)
	return ok && timeout.Timeout()
}

func executeWorkload(ctx context.Context, start time.Time, config Config, endpoint *Endpoint) Workload {
	out := Workload{Failures: map[string]int{}, Latency: Summary{Unit: "ms"}}
	if !config.Active {
		return out
	}
	ticker := time.NewTicker(time.Duration(config.RequestIntervalMillis) * time.Millisecond)
	defer ticker.Stop()
	defer endpoint.client.CloseIdleConnections()
	readiness := readinessScenario(config.Scenario)
	var latencies []float64
	var stats accumulator
	for ctx.Err() == nil && out.Attempts < config.RequestLimit {
		results := make([]requestResult, min(config.Concurrency, config.RequestLimit-out.Attempts))
		var group sync.WaitGroup
		for i := range results {
			group.Add(1)
			go func() {
				defer group.Done()
				results[i] = endpoint.request(ctx)
			}()
		}
		group.Wait()
		for _, result := range results {
			out.Attempts++
			if result.error != "" {
				out.Failures[result.error]++
				continue
			}
			out.Successes++
			ms := milliseconds(result.end.Sub(result.start))
			stats.add(ms)
			latencies = append(latencies, ms)
			if readiness {
				ready := milliseconds(result.end.Sub(start))
				out.ReadyMillis = &ready
			}
		}
		if out.ReadyMillis != nil || out.Attempts == config.RequestLimit {
			break
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	out.Latency = stats.summary(metricSpec{unit: "ms"}, out.Attempts)
	if len(latencies) > 0 {
		slices.Sort(latencies)
		p50, p95 := nearestRank(latencies, 50), nearestRank(latencies, 95)
		out.Latency.P50, out.Latency.P95 = &p50, &p95
	}
	return out
}

func readinessScenario(scenario string) bool {
	return scenario == "startup" || scenario == "restart" || scenario == "recovery"
}

func nearestRank(sorted []float64, percentile int) float64 {
	return sorted[(len(sorted)*percentile+99)/100-1]
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
