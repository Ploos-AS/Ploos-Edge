package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func TestAwarenessReleaseLifecycle(t *testing.T) {
	root := "../../modules"
	catalog, err := registry.Load([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	_, err = registry.Load([]string{root, "../../examples/modules"})
	requireError(t, err, "duplicate module/version ploos.awareness@0.1.0")
	id := "ploos.awareness"
	site := Site{
		Architecture: "linux/amd64", PlatformVersion: "0.1.0",
		Capacity: Resources{CPU: 2500, Memory: 2500, Storage: 6000},
		Bindings: map[string]Bindings{id: {
			Configuration: map[string]string{
				"AWARENESS_LOCALE": "config:locale", "AWARENESS_TZ": "config:timezone",
				"AWARENESS_PROFILE": "config:profile", "AWARENESS_PROXY_USER": "config:proxy-user",
				"AWARENESS_FEED_EGRESS": "config:feed-policy",
			},
			Secrets: map[string]string{"AWARENESS_PROXY_HASH": "secret:proxy-hash"},
		}},
	}
	state := empty()
	install := plan(t, catalog, site, state, Request{Install, id, "0.1.0"}, nil)
	if len(install.Blockers) != 1 || len(install.Verify) != 1 || len(install.Data.After) != 2 ||
		install.After.Observed != Installed || !slices.Contains(install.Approvals, "approve-install") {
		t.Fatalf("unexpected Awareness install plan: %+v", install)
	}

	m := pinned(t, catalog, id, "0.1.0", Installed, Installed)
	m.Configuration, m.Secrets = install.Bindings.Configuration, install.Bindings.Secrets
	state.Modules[id] = m
	enable := plan(t, catalog, site, state, Request{Enable, id, ""}, nil)
	if enable.After.Observed != Enabled || len(enable.Blockers) != 1 {
		t.Fatalf("unexpected Awareness enable plan: %+v", enable)
	}
	m.Desired, m.Observed = Enabled, Enabled
	state.Modules[id] = m
	disable := plan(t, catalog, site, state, Request{Disable, id, ""}, nil)
	if disable.After.Observed != Disabled || len(disable.Blockers) != 1 {
		t.Fatalf("unexpected Awareness disable plan: %+v", disable)
	}
	m.Desired, m.Observed = Disabled, Disabled
	state.Modules[id] = m
	remove := plan(t, catalog, site, state, Request{Remove, id, ""}, nil)
	if !remove.Backup.Required || remove.Backup.Strategy != "stopped-filesystem" || len(remove.Blockers) != 1 ||
		remove.Data.Policy != "preserve" || !slices.Equal(remove.Data.Before, remove.Data.After) {
		t.Fatalf("unexpected Awareness removal plan: %+v", remove)
	}

	// A synthetic successor exercises planning without publishing an upgrade.
	manifest, err := os.ReadFile(filepath.Join(root, "awareness/0.1.0/module.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	successor := t.TempDir()
	updated := strings.Replace(string(manifest), "version: 0.1.0", "version: 0.1.1", 1)
	if err := os.WriteFile(filepath.Join(successor, "module.yaml"), []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	upgradeCatalog, err := registry.Load([]string{root, successor})
	if err != nil {
		t.Fatal(err)
	}
	upgrade := plan(t, upgradeCatalog, site, state, Request{Upgrade, id, "0.1.1"}, nil)
	if upgrade.After.Desired != Disabled || !upgrade.Backup.Required || len(upgrade.Blockers) != 2 ||
		!slices.Equal(upgrade.Data.Before, upgrade.Data.After) {
		t.Fatalf("unexpected Awareness upgrade plan: %+v", upgrade)
	}

	site.ReservedRoutes = []Route{{Host: "freshrss", PathPrefix: "/archive"}}
	_, err = BuildPlan(context.Background(), catalog, empty(), site, Request{Install, id, ""}, nil)
	requireError(t, err, "route conflict for freshrss/")
}
