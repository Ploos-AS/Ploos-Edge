package manifest

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Only fields used by cross-field rules are projected here. The schema
// validates the full document before it reaches this stage.
type declarations struct {
	ID           string
	Version      string
	Status       string
	Dependencies []struct{ ID string }
	Resources    struct{ MemoryMiB int64 }
	Admission    struct {
		RecommendedMemoryMiB int64
		OptionalDependencies []struct{ ID string }
	}
	Conflicts      []string
	Images         []struct{ Service, Reference string }
	ComposeFiles   []string
	Configuration  []struct{ ID string }
	Secrets        []struct{ ID string }
	PersistentData []struct{ ID, Service, Path string }
	Backup         struct {
		Strategy        string
		Data            []string
		RestoreDocument string
	}
	HealthChecks []struct {
		Service                         string
		IntervalSeconds, TimeoutSeconds int
	}
	Routes        []struct{ ID, Host, PathPrefix, Service string }
	NetworkAccess struct {
		Egress []struct {
			Host, Protocol string
			Port           int
		}
	}
	Homepage      *struct{ Route string }
	Documentation []struct{ ID string }
}

var (
	dnsLabel      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	secretSetting = regexp.MustCompile(`(^|_)(PASSWORD|PASSWD|PWD|SECRET|TOKEN|API_KEY|PRIVATE_KEY)$`)
)

func (m declarations) validate() error {
	dependencies := names{}
	for i, dependency := range m.Dependencies {
		if dependency.ID == m.ID {
			return fmt.Errorf("/dependencies/%d/id: a module cannot depend on itself", i)
		}
		if err := dependencies.add(dependency.ID, field("dependencies", i, "id")); err != nil {
			return err
		}
	}
	for i, conflict := range m.Conflicts {
		if conflict == m.ID || dependencies[conflict] {
			return fmt.Errorf("/conflicts/%d: cannot conflict with this module or a declared dependency", i)
		}
	}

	if m.Admission.RecommendedMemoryMiB != 0 && m.Admission.RecommendedMemoryMiB < m.Resources.MemoryMiB {
		return fmt.Errorf("/admission/recommendedMemoryMiB: must be at least resources.memoryMiB")
	}
	for i, dep := range m.Admission.OptionalDependencies {
		if dep.ID == m.ID || slices.Contains(m.Conflicts, dep.ID) {
			return fmt.Errorf("/admission/optionalDependencies/%d/id: cannot reference this module or a conflict", i)
		}
		if err := dependencies.add(dep.ID, field("admission/optionalDependencies", i, "id")); err != nil {
			return err
		}
	}

	services := names{}
	for i, image := range m.Images {
		if !validImage(image.Reference) {
			return fmt.Errorf("/images/%d/reference: use an explicit registry and immutable SHA-256 digest; latest tags are forbidden", i)
		}
		if err := services.add(image.Service, field("images", i, "service")); err != nil {
			return err
		}
	}
	for i, file := range m.ComposeFiles {
		if !strings.HasSuffix(file, ".yaml") && !strings.HasSuffix(file, ".yml") {
			return fmt.Errorf("/composeFiles/%d: expected a relative .yaml or .yml file", i)
		}
	}

	settings := names{}
	for i, setting := range m.Configuration {
		if secretSetting.MatchString(setting.ID) {
			return fmt.Errorf("/configuration/%d/id: declare credential settings under secrets", i)
		}
		if err := settings.add(setting.ID, field("configuration", i, "id")); err != nil {
			return err
		}
	}
	for i, secret := range m.Secrets {
		if err := settings.add(secret.ID, field("secrets", i, "id")); err != nil {
			return err
		}
	}

	if err := m.validateData(services); err != nil {
		return err
	}
	return m.validateNetwork(services)
}

func (m declarations) validateData(services names) error {
	dataIDs := names{}
	for i, data := range m.PersistentData {
		if err := services.require(data.Service, field("persistentData", i, "service"), "image service"); err != nil {
			return err
		}
		if err := dataIDs.add(data.ID, field("persistentData", i, "id")); err != nil {
			return err
		}
		for _, prior := range m.PersistentData[:i] {
			if data.Path == prior.Path || strings.HasPrefix(data.Path, prior.Path+"/") ||
				strings.HasPrefix(prior.Path, data.Path+"/") {
				return fmt.Errorf("/persistentData/%d/path: overlaps an earlier data path", i)
			}
		}
	}
	for i, id := range m.Backup.Data {
		if err := dataIDs.require(id, fmt.Sprintf("/backup/data/%d", i), "persistent data ID"); err != nil {
			return err
		}
	}
	if len(m.Backup.Data) != len(dataIDs) {
		return fmt.Errorf("/backup/data: list every declared persistent data ID")
	}
	documents := names{}
	for i, document := range m.Documentation {
		if err := documents.add(document.ID, field("documentation", i, "id")); err != nil {
			return err
		}
	}
	if m.Backup.Strategy != "none" {
		return documents.require(m.Backup.RestoreDocument, "/backup/restoreDocument", "documentation ID")
	}
	return nil
}

func (m declarations) validateNetwork(services names) error {
	checks := names{}
	for i, check := range m.HealthChecks {
		if err := services.require(check.Service, field("healthChecks", i, "service"), "image service"); err != nil {
			return err
		}
		if err := checks.add(check.Service, field("healthChecks", i, "service")); err != nil {
			return err
		}
		if check.TimeoutSeconds > check.IntervalSeconds {
			return fmt.Errorf("/healthChecks/%d/timeoutSeconds: must not exceed intervalSeconds", i)
		}
	}
	routeIDs, routeAddresses := names{}, names{}
	for i, route := range m.Routes {
		if err := routeAddresses.add(route.Host+route.PathPrefix, field("routes", i, "pathPrefix")); err != nil {
			return fmt.Errorf("%w (host and path prefix)", err)
		}
		if err := routeIDs.add(route.ID, field("routes", i, "id")); err != nil {
			return err
		}
		if err := services.require(route.Service, field("routes", i, "service"), "image service"); err != nil {
			return err
		}
	}
	if m.Homepage != nil {
		if err := routeIDs.require(m.Homepage.Route, "/homepage/route", "route ID"); err != nil {
			return err
		}
	}
	targets := names{}
	for i, target := range m.NetworkAccess.Egress {
		host := target.Host
		if address, err := netip.ParseAddr(host); err == nil && address.Zone() == "" {
			host = address.Unmap().String()
		} else if !validDNS(host) {
			return fmt.Errorf("/networkAccess/egress/%d/host: expected a lowercase DNS name or an IP address without a zone", i)
		}
		key := fmt.Sprintf("%s/%s/%d", host, target.Protocol, target.Port)
		if err := targets.add(key, field("networkAccess/egress", i, "host")); err != nil {
			return fmt.Errorf("%w (host, protocol and port)", err)
		}
	}
	return nil
}

func validImage(reference string) bool {
	repo, _, _ := strings.Cut(reference, "@")
	registry, image, _ := strings.Cut(repo, "/")
	name, tag, _ := strings.Cut(image, ":")
	if len(registry)+1+len(name) > 255 || strings.EqualFold(tag, "latest") {
		return false
	}
	host := registry
	if strings.Contains(registry, ":") {
		var port string
		var err error
		host, port, err = net.SplitHostPort(registry)
		number, parseErr := strconv.Atoi(port)
		if err != nil || parseErr != nil || number < 1 || number > 65535 || strconv.Itoa(number) != port {
			return false
		}
	} else if host != "localhost" && !strings.Contains(host, ".") {
		return false
	}
	address, err := netip.ParseAddr(host)
	return (err == nil && address.Is4()) || validDNS(host)
}

func validDNS(host string) bool {
	if len(host) > 253 || !strings.ContainsAny(host, "abcdefghijklmnopqrstuvwxyz") {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func field(group string, index int, key string) string {
	return fmt.Sprintf("/%s/%d/%s", group, index, key)
}

type names map[string]bool

func (n names) add(value, location string) error {
	if n[value] {
		return fmt.Errorf("%s: duplicate declaration of %q", location, value)
	}
	n[value] = true
	return nil
}

func (n names) require(value, location, kind string) error {
	if !n[value] {
		return fmt.Errorf("%s: unknown %s %q", location, kind, value)
	}
	return nil
}
