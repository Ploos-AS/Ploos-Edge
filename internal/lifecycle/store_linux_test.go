package lifecycle

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func approvals(p Plan) map[string]bool {
	result := map[string]bool{}
	for _, approval := range p.Approvals {
		result[approval] = true
	}
	return result
}

func clock() time.Time { return instant }

func testDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFakeLifecyclePreservesDataAndRecordsHistory(t *testing.T) {
	c, site := fixture(t)
	store := Store{Directory: testDirectory(t)}
	fake := &fakeAdapter{}
	apply := func(request Request) Plan {
		t.Helper()
		p := plan(t, c, site, read(t, store), request, fake)
		if err := execute(context.Background(), store, p, approvals(p), fake, clock); err != nil {
			t.Fatal(err)
		}
		return p
	}
	apply(Request{Install, "demo.library", ""})
	apply(Request{Enable, "demo.library", ""})
	app := apply(Request{Install, "demo.app", "1.0.0"})
	initial := read(t, store).Modules[app.ModuleID]
	if initial.InstalledAt != instant || initial.LastSuccessful.PlanID != app.ID ||
		initial.ManifestSHA256 != app.Artifact.ManifestSHA256 || initial.Desired != Installed || initial.Observed != Installed {
		t.Fatalf("incorrect installed inventory: %+v", initial)
	}
	data := filepath.Join(store.Directory, filepath.FromSlash(app.Data.After[0].Path), "customer.txt")
	if err := os.MkdirAll(filepath.Dir(data), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte("customer data"), 0o600); err != nil {
		t.Fatal(err)
	}

	apply(Request{Enable, app.ModuleID, ""})
	apply(Request{Disable, app.ModuleID, ""})
	upgrade := apply(Request{Upgrade, app.ModuleID, "2.0.0"})
	updated := read(t, store).Modules[app.ModuleID]
	if updated.Version != "2.0.0" || updated.Desired != Disabled ||
		updated.InstalledAt != initial.InstalledAt || updated.LastSuccessful.PlanID != upgrade.ID ||
		updated.ManifestSHA256 != upgrade.Artifact.ManifestSHA256 {
		t.Fatalf("incorrect upgraded inventory: %+v", updated)
	}
	apply(Request{Remove, app.ModuleID, ""})
	state := read(t, store)
	if state.Pending != nil || len(state.RetainedData[app.ModuleID]) != 1 || len(state.Modules) != 1 ||
		len(fake.applied) != 7 || state.Revision != 14 {
		t.Fatalf("bad final inventory: %+v", state)
	}
	if data, err := os.ReadFile(data); err != nil || string(data) != "customer data" {
		t.Fatalf("persistent data changed: %q, %v", data, err)
	}
	_, err := BuildPlan(context.Background(), c, state, site, Request{Install, app.ModuleID, ""}, fake)
	requireError(t, err, "has retained data")
	remove := apply(Request{Remove, app.ModuleID, ""})
	if !remove.NoOp || read(t, store).Revision != state.Revision {
		t.Fatal("repeated removal changed the inventory")
	}
}

func TestApplyRequiresApprovalsVerificationAndFreshState(t *testing.T) {
	c, site := fixture(t)
	store := Store{Directory: testDirectory(t)}
	fake := &fakeAdapter{}
	p := plan(t, c, site, read(t, store), Request{Install, "demo.library", ""}, fake)
	requireError(t, execute(context.Background(), store, p, nil, fake, clock), "missing approval")
	requireError(t, execute(context.Background(), store, p, approvals(p), nil, clock), "blocked")
	fake.verificationError = fmt.Errorf("no current evidence")
	requireError(t, execute(context.Background(), store, p, approvals(p), fake, clock), "re-verification failed")
	fake.verificationError = nil
	if len(fake.applied) != 0 || read(t, store).Revision != 0 {
		t.Fatal("failed preflight performed an operation")
	}
	tampered := p
	tampered.After.Observed = Failed
	requireError(t, execute(context.Background(), store, tampered, approvals(tampered), fake, clock), "fingerprint mismatch")
	if err := store.update(func(*Inventory) error { return nil }); err != nil {
		t.Fatal(err)
	}
	requireError(t, execute(context.Background(), store, p, approvals(p), fake, clock), "inventory changed since planning")
}

func TestFailedDeploymentLeavesJournalAndPreviousDesiredState(t *testing.T) {
	c, site := fixture(t)
	store := Store{Directory: testDirectory(t)}
	fake := &fakeAdapter{}
	p := plan(t, c, site, empty(), Request{Install, "demo.library", ""}, fake)
	if err := execute(context.Background(), store, p, approvals(p), fake, clock); err != nil {
		t.Fatal(err)
	}
	prior := read(t, store).Modules["demo.library"].LastSuccessful
	p = plan(t, c, site, read(t, store), Request{Enable, "demo.library", ""}, fake)
	fake.apply = func(Plan) (State, error) {
		return Degraded, fmt.Errorf("sensitive adapter data")
	}
	err := execute(context.Background(), store, p, approvals(p), fake, clock)
	requireError(t, err, "deployment failed")
	if strings.Contains(err.Error(), "sensitive adapter data") {
		t.Fatal("adapter error leaked")
	}
	state := read(t, store)
	m := state.Modules["demo.library"]
	if state.Pending == nil || state.Pending.Phase != "failed" || m.Desired != Installed ||
		m.Observed != Degraded || m.LastSuccessful != prior {
		t.Fatalf("failed operation was recorded as a success: %+v", state)
	}
	_, err = BuildPlan(context.Background(), c, state, site, Request{Enable, "demo.library", ""}, fake)
	requireError(t, err, "interrupted operation")
}

func TestUnexpectedObservationRecordsFailure(t *testing.T) {
	c, site := fixture(t)
	store := Store{Directory: testDirectory(t)}
	state := withLibrary(t, c, Installed)
	if err := store.update(func(inventory *Inventory) error {
		inventory.Modules = state.Modules
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	fake := &fakeAdapter{apply: func(Plan) (State, error) { return Installed, nil }}
	p := plan(t, c, site, read(t, store), Request{Enable, "demo.library", ""}, fake)
	err := execute(context.Background(), store, p, approvals(p), fake, clock)
	requireError(t, err, "unexpected observation")
	state = read(t, store)
	if module := state.Modules[p.ModuleID]; module.Desired != Installed || module.Observed != Failed || state.Pending.Phase != "failed" {
		t.Fatalf("unexpected failed state: %+v", state)
	}
}

func TestInterruptedOperationSurvivesReopen(t *testing.T) {
	c, site := fixture(t)
	store := Store{Directory: testDirectory(t)}
	fake := &fakeAdapter{apply: func(Plan) (State, error) { panic("simulated process interruption") }}
	p := plan(t, c, site, empty(), Request{Install, "demo.library", ""}, fake)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected simulated interruption")
			}
		}()
		if err := execute(context.Background(), store, p, approvals(p), fake, clock); err != nil {
			t.Errorf("adapter was not entered: %v", err)
		}
	}()
	fresh := read(t, Store{Directory: store.Directory})
	if fresh.Pending == nil || fresh.Pending.Phase != "applying" || fresh.Pending.PlanID != p.ID || len(fresh.Modules) != 0 {
		t.Fatalf("bad persisted journal after interruption: %+v", fresh)
	}
	requireError(t, fresh.CheckReady(), "interrupted operation")
}

func TestConcurrentStateAccess(t *testing.T) {
	store := Store{Directory: testDirectory(t)}
	const workers, iterations = 8, 10
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iterations {
				if err := store.update(func(*Inventory) error { return nil }); err != nil {
					t.Error(err)
					return
				}
				if _, err := store.Read(); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if got := read(t, store).Revision; got != workers*iterations {
		t.Fatalf("updates lost: revision %d", got)
	}
	fi, err := os.Stat(filepath.Join(store.Directory, stateFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("inventory mode: %v, %v", fi, err)
	}
}

func TestPendingApplyPreventsConcurrentExecution(t *testing.T) {
	c, site := fixture(t)
	store := Store{Directory: testDirectory(t)}
	started, release := make(chan struct{}), make(chan struct{})
	first := &fakeAdapter{apply: func(p Plan) (State, error) {
		close(started)
		<-release
		return p.After.Observed, nil
	}}
	p := plan(t, c, site, empty(), Request{Install, "demo.library", ""}, first)
	done := make(chan error, 1)
	go func() { done <- execute(context.Background(), store, p, approvals(p), first, clock) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("first adapter did not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("first adapter did not start")
	}
	defer close(release)
	state := read(t, store)
	requireError(t, state.CheckReady(), "interrupted operation")
	second := &fakeAdapter{}
	requireError(t, execute(context.Background(), store, p, approvals(p), second, clock), "interrupted operation")
	if len(second.applied) != 0 {
		t.Fatal("second operation reached the adapter")
	}
	// Let the first operation finish before the temporary inventory is removed.
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

func TestInvalidStateIsNotOverwritten(t *testing.T) {
	stateDir := testDirectory(t)
	store := Store{Directory: stateDir}
	path := filepath.Join(stateDir, stateFile)
	invalid, err := os.ReadFile("testdata/invalid/" + stateFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, invalid, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = store.Read()
	requireError(t, err, "duplicate JSON key")
	err = store.update(func(*Inventory) error { t.Fatal("invalid state must never be mutated"); return nil })
	requireError(t, err, "restore a validated backup")
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, invalid) {
		t.Fatalf("invalid file did not survive: %v", err)
	}
}

func TestOperatorRecoveryPreservesCorruptFile(t *testing.T) {
	store := Store{Directory: testDirectory(t)}
	backup := Store{Directory: testDirectory(t)}
	corrupt := []byte(`{"schemaVersion":"0.2"}`)
	current := filepath.Join(store.Directory, stateFile)
	if err := os.WriteFile(current, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/valid-state/" + stateFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup.Directory, stateFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	validated := read(t, backup)
	if err := validated.CheckReady(); err != nil {
		t.Fatal(err)
	}
	// An operator preserves the damaged file and atomically replaces it with
	// the checked backup after making sure no adapter is active.
	preserved := current + ".invalid"
	staged := current + ".restore"
	if err := os.WriteFile(preserved, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, current); err != nil {
		t.Fatal(err)
	}
	if state := read(t, store); state.Revision != validated.Revision || len(state.Modules) != 1 {
		t.Fatalf("validated backup was not recovered: %+v", state)
	}
	if data, err := os.ReadFile(preserved); err != nil || !bytes.Equal(data, corrupt) {
		t.Fatalf("corrupt bytes were lost: %v", err)
	}
}

func TestRejectsStateFileSymlink(t *testing.T) {
	store := Store{Directory: testDirectory(t)}
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside.json"), filepath.Join(store.Directory, stateFile)); err != nil {
		t.Fatal(err)
	}
	_, err := store.Read()
	requireError(t, err, "open module inventory")
}
