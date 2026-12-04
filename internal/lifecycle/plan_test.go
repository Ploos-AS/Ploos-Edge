package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

var instant = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type fakeAdapter struct {
	verificationError error
	apply             func(Plan) (State, error)
	verified          []Artifact
	applied           []string
}

func (f *fakeAdapter) VerifyArtifact(_ context.Context, artifact Artifact) error {
	f.verified = append(f.verified, artifact)
	return f.verificationError
}

func (f *fakeAdapter) Apply(_ context.Context, p Plan) (State, error) {
	f.applied = append(f.applied, p.ID)
	if f.apply != nil {
		return f.apply(p)
	}
	return p.After.Observed, nil
}

func fixture(t *testing.T) (*registry.Registry, Site) {
	t.Helper()
	catalog, err := registry.Load([]string{"testdata/catalog"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open("testdata/site.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	site, err := ReadSite(file)
	if err != nil {
		t.Fatal(err)
	}
	return catalog, site
}

func plan(t *testing.T, catalog *registry.Registry, site Site, state Inventory, request Request, verifier ArtifactVerifier) Plan {
	t.Helper()
	p, err := BuildPlan(context.Background(), catalog, state, site, request, verifier)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, store Store) Inventory {
	t.Helper()
	state, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func requireError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("got %v, expected an error containing %q", err, text)
	}
}

func pinned(t *testing.T, c *registry.Registry, id, version string, desired, observed State) Module {
	t.Helper()
	entry, err := c.Find(id, version)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := loadBundle(entry)
	if err != nil {
		t.Fatal(err)
	}
	return Module{ID: id, Version: version, ManifestSHA256: entry.SHA256, InstalledAt: instant,
		Desired: desired, Observed: observed, Data: bundle.data(),
		LastSuccessful: SuccessfulOperation{Install, strings.Repeat("a", 64), instant}}
}

func withLibrary(t *testing.T, catalog *registry.Registry, status State) Inventory {
	t.Helper()
	state := empty()
	state.Modules["demo.library"] = pinned(t, catalog, "demo.library", "1.2.0", status, status)
	return state
}

func TestValidAndIdempotentPlans(t *testing.T) {
	c, site := fixture(t)
	state := withLibrary(t, c, Enabled)
	fake := &fakeAdapter{}
	install := plan(t, c, site, state, Request{Install, "demo.app", "1.0.0"}, fake)
	again := plan(t, c, site, state, Request{Install, "demo.app", "1.0.0"}, fake)
	a, _ := json.Marshal(install)
	b, _ := json.Marshal(again)
	if !bytes.Equal(a, b) || install.Before.Desired != Available || install.After.Observed != Installed ||
		len(install.Blockers) > 0 || install.Verify[0].ModuleID != "demo.library" || install.Verify[1].ModuleID != "demo.app" {
		t.Fatalf("unexpected or nondeterministic plan: %s", a)
	}
	if !slices.Equal(install.Steps, []string{"verify-artifacts", "confirm-operation-approval", "stage-verified-bundle", "observe-runtime", "record-inventory"}) ||
		install.Backup.Required || install.Bindings.Secrets["SESSION_SECRET"] != "secret:app-session-key" {
		t.Fatalf("bad install plan: %+v", install)
	}

	app := pinned(t, c, "demo.app", "1.0.0", Installed, Installed)
	app.Configuration, app.Secrets = install.Bindings.Configuration, install.Bindings.Secrets
	state.Modules[app.ID] = app
	p := plan(t, c, site, state, Request{Install, app.ID, ""}, nil)
	if !p.NoOp || len(p.Approvals) != 0 || len(p.Verify) != 0 {
		t.Fatalf("repeated install must be a no-op: %+v", p)
	}
	p = plan(t, c, site, state, Request{Enable, app.ID, ""}, fake)
	if p.After.Desired != Enabled || p.After.Observed != Enabled || p.Before.Desired != Installed {
		t.Fatalf("bad enable transition: %+v", p)
	}
	app.Desired, app.Observed = Enabled, Degraded
	state.Modules[app.ID] = app
	p = plan(t, c, site, state, Request{Enable, app.ID, ""}, fake)
	if p.NoOp || p.Before.Desired != Enabled || p.Before.Observed != Degraded {
		t.Fatalf("desired and observed were collapsed: %+v", p)
	}
	p = plan(t, c, site, state, Request{Disable, app.ID, ""}, fake)
	if p.After.Desired != Disabled || p.After.Observed != Disabled || p.Backup.Required {
		t.Fatalf("bad disable plan: %+v", p)
	}
	app.Desired, app.Observed = Disabled, Disabled
	state.Modules[app.ID] = app
	p = plan(t, c, site, state, Request{Upgrade, app.ID, "2.0.0"}, fake)
	if !p.Backup.Required || p.After.Desired != Disabled || p.After.Version != "2.0.0" ||
		!slices.Contains(p.Approvals, "confirm-backup") || !slices.Equal(p.Data.Before, p.Data.After) {
		t.Fatalf("bad upgrade plan: %+v", p)
	}
	p = plan(t, c, site, state, Request{Remove, app.ID, ""}, fake)
	if !p.Backup.Required || p.Backup.RestoreDocument != "overview" || p.After.Observed != Available ||
		!slices.Equal(p.Data.Before, p.Data.After) || !slices.Contains(p.Steps, "retain-persistent-data") {
		t.Fatalf("bad removal plan: %+v", p)
	}
}

func TestInvalidTransitionsAndDependentProtection(t *testing.T) {
	c, site := fixture(t)
	state := withLibrary(t, c, Enabled)
	state.Modules["demo.app"] = pinned(t, c, "demo.app", "2.0.0", Enabled, Enabled)
	for _, tc := range []struct {
		Request
		want string
	}{
		{Request{Enable, "demo.absent", ""}, "not installed"},
		{Request{Install, "demo.app", "3.0.0"}, "use upgrade"},
		{Request{Upgrade, "demo.app", "1.0.0"}, "newer version"},
		{Request{Upgrade, "demo.app", ""}, "explicit target version"},
		{Request{Upgrade, "demo.app", "3.0.0"}, "explicit migration"},
		{Request{Remove, "demo.app", ""}, "confirm it is inactive"},
		{Request{Disable, "demo.library", ""}, "depends on demo.library"},
		{Request{Enable, "demo.library", "1.2.0"}, "only install and upgrade"},
	} {
		t.Run(fmt.Sprint(tc.Request), func(t *testing.T) {
			_, err := BuildPlan(context.Background(), c, state, site, tc.Request, nil)
			requireError(t, err, tc.want)
		})
	}
	library := state.Modules["demo.library"]
	library.Desired, library.Observed = Disabled, Disabled
	state.Modules[library.ID] = library
	_, err := BuildPlan(context.Background(), c, state, site, Request{Remove, library.ID, ""}, nil)
	requireError(t, err, "would break the installed dependency")
}

func TestPreflight(t *testing.T) {
	c, site := fixture(t)
	request := Request{Install, "demo.app", "1.0.0"}
	_, err := BuildPlan(context.Background(), c, empty(), site, request, nil)
	requireError(t, err, "eligible installed version")

	for _, tc := range []struct {
		name, expected string
		mutate         func(*Inventory, *Site, *Request)
	}{
		{"platform", "requires platform", func(_ *Inventory, site *Site, _ *Request) { site.PlatformVersion = "0.0.1" }},
		{"missing config", "required config reference", func(_ *Inventory, site *Site, _ *Request) { site.Bindings = nil }},
		{"missing secret", "required secret reference", func(_ *Inventory, site *Site, _ *Request) {
			site.Bindings = map[string]Bindings{"demo.app": {Configuration: map[string]string{"DEFAULT_LOCALE": "config:en"}}}
		}},
		{"architecture", "eligible installed version", func(_ *Inventory, site *Site, _ *Request) { site.Architecture = "linux/arm64" }},
		{"insufficient storage", "resource budget exceeded", func(_ *Inventory, site *Site, _ *Request) { site.Capacity.Storage = 63 }},
		{"insufficient budget", "resource budget exceeded", func(_ *Inventory, site *Site, _ *Request) { site.Capacity.CPU = 99 }},
		{"reserve appliance route", "with appliance route", func(_ *Inventory, _ *Site, r *Request) { r.ModuleID = "demo.reserved" }},
		{"reserve custom route", "with appliance route", func(_ *Inventory, site *Site, _ *Request) {
			site.ReservedRoutes = []Route{{"app", "/custom"}}
		}},
		{"reverse conflict", "conflicts with installed module demo.conflict", func(s *Inventory, _ *Site, _ *Request) {
			s.Modules["demo.conflict"] = pinned(t, c, "demo.conflict", "1.0.0", Disabled, Disabled)
		}},
		{"overlapping route", "with demo.overlap route", func(s *Inventory, _ *Site, _ *Request) {
			s.Modules["demo.overlap"] = pinned(t, c, "demo.overlap", "1.0.0", Disabled, Disabled)
		}},
		{"changed manifest", "pin is unavailable or mismatched", func(s *Inventory, _ *Site, _ *Request) {
			m := s.Modules["demo.library"]
			m.ManifestSHA256 = strings.Repeat("b", 64)
			s.Modules[m.ID] = m
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, useSite, req := withLibrary(t, c, Installed), site, request
			tc.mutate(&state, &useSite, &req)
			_, err := BuildPlan(context.Background(), c, state, useSite, req, nil)
			requireError(t, err, tc.expected)
		})
	}

	state := withLibrary(t, c, Disabled)
	state.Modules["demo.app"] = pinned(t, c, "demo.app", "1.0.0", Installed, Installed)
	_, err = BuildPlan(context.Background(), c, state, site, Request{Enable, "demo.app", ""}, nil)
	requireError(t, err, "eligible installed version")

	examples, err := registry.Load([]string{"../../examples/modules"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = BuildPlan(context.Background(), examples, empty(), site, Request{Install, "ploos.awareness", ""}, nil)
	requireError(t, err, "illustrative and non-installable")
}

func TestVerificationFailsClosed(t *testing.T) {
	c, site := fixture(t)
	request := Request{Install, "demo.library", ""}
	p := plan(t, c, site, empty(), request, nil)
	if len(p.Blockers) != 1 || !strings.Contains(p.Blockers[0], "verification unavailable") {
		t.Fatalf("expected verification blocker: %+v", p)
	}
	p = plan(t, c, site, empty(), request, &fakeAdapter{verificationError: fmt.Errorf("operator secret value")})
	if len(p.Blockers) != 1 || !strings.Contains(p.Blockers[0], "verification failed") ||
		strings.Contains(p.Blockers[0], "operator secret value") {
		t.Fatalf("unsafe verifier error: %+v", p)
	}
}

func TestSiteRejectsCredentialValuesAndUnknownKeys(t *testing.T) {
	for _, input := range []string{
		`{"architecture":"linux/amd64","platformVersion":"0.1.0","capacity":{"cpuMillis":1,"memoryMiB":1},"bindings":{"demo.app":{"secretReferences":{"SESSION_SECRET":"literal-value"}}}}`,
		`{"architecture":"linux/amd64","platformVersion":"0.1.0","capacity":{"cpuMillis":1,"memoryMiB":1},"credential":"literal-value"}`,
	} {
		_, err := ReadSite(strings.NewReader(input))
		if err == nil || strings.Contains(err.Error(), "literal-value") {
			t.Fatalf("expected sanitized validation error, got %v", err)
		}
	}
}
