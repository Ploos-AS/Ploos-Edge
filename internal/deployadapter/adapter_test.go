package deployadapter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
)

func wantError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("expected %q, got %v", text, err)
	}
}

func TestApplyAndStatusRemainUnavailable(t *testing.T) {
	a := Adapter{}
	ctx := context.Background()
	if err := a.VerifyArtifact(ctx, lifecycle.Artifact{}); !errors.Is(err, ErrExecutionUnsupported) {
		t.Fatal(err)
	}
	state, err := a.Apply(ctx, lifecycle.Plan{})
	if state != lifecycle.Failed || !errors.Is(err, ErrExecutionUnsupported) {
		t.Fatalf("unsupported apply reported %q, %v", state, err)
	}
	state, err = a.RuntimeStatus(ctx, lifecycle.Artifact{})
	if state != "" || !errors.Is(err, ErrStatusUnsupported) {
		t.Fatalf("unsupported status reported %q, %v", state, err)
	}
	_, err = a.Preview(ctx, lifecycle.Plan{ID: strings.Repeat("a", 64)}, "")
	wantError(t, err, "plan fingerprint mismatch")
}

func TestVersionAndArgvBoundaryWithFakeExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	t.Setenv("DOCKER_HOST", "never-forward-this-value")
	t.Setenv("HOME", "never-forward-this-value")
	marker := filepath.Join(t.TempDir(), "injected")
	fake := "#!/bin/sh\n" + `
test "${DOCKER_HOST-unset}" = unset || exit 40
test "${HOME-unset}" = unset || exit 41
test "$PATH" = /nonexistent || exit 42
case "$1" in
  version) test "$#" = 1 && printf 'ploos-deploy 0.1.0-dev\n' ;;
  plan|render)
    test "$#" = 2 && test -f "$2" || exit 43
    printf '%s:' "$1"
    /bin/cat "$2"
    ;;
  *) exit 44 ;;
esac
`
	probe := probeManifest{"$(touch " + marker + "); --apply", "image", 18083, "/"}
	dry, render, err := runProbe(context.Background(), []byte(fake), probe)
	if err != nil || !strings.HasPrefix(dry, "plan:") || !strings.HasPrefix(render, "render:") ||
		!strings.Contains(dry, probe.Name) {
		t.Fatalf("unexpected fake CLI result: %q %q %v", dry, render, err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("probe data reached a shell interpreter")
	}
}

func TestFailedAndInterruptedExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	version := "#!/bin/sh\nif [ \"$1\" = version ]; then printf 'ploos-deploy 0.1.0-dev\\n'; exit 0; fi\n"
	for _, tc := range []struct{ body, message string }{
		{"printf 'sensitive diagnostic'; exit 7", "Deploy plan failed"},
		{"if [ \"$1\" = plan ]; then printf 'review'; else exit 4; fi", "Deploy render failed"},
		{"exec /usr/bin/head -c 65537 /dev/zero", "Deploy plan failed"},
	} {
		_, _, err := runProbe(context.Background(), []byte(version+tc.body+"\n"), probeManifest{})
		wantError(t, err, tc.message)
		if strings.Contains(err.Error(), "sensitive diagnostic") {
			t.Fatal("failed subprocess output was disclosed")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, _, err := runProbe(ctx, []byte(version+"exec /bin/sleep 30\n"), probeManifest{})
	wantError(t, err, "interrupted")
}

func writeFixture(t *testing.T, root, name string, data []byte, mode os.FileMode) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, mode); err != nil {
		t.Fatal(err)
	}
}

func staging(t *testing.T) (Trust, lifecycle.Artifact) {
	t.Helper()
	root := t.TempDir()
	manifest, err := os.ReadFile("../../modules/awareness/0.1.0/module.yaml")
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("synthetic upstream fixture\n")
	var upstream strings.Builder
	for _, name := range []string{"compose.yaml", "LICENSE", "config/glance/en/glance.yml", "config/glance/nb/glance.yml",
		"config/rss-bridge/config.ini.php", "config/rss-bridge/whitelist.txt"} {
		writeFixture(t, root, "upstream/"+name, content, 0o600)
		fmt.Fprintf(&upstream, "%s  %s\n", digest(content), name)
	}
	files := []struct {
		name string
		data []byte
	}{
		{"module.yaml", manifest}, {"source-revision", []byte(awarenessRevision + "\n")}, {"upstream.sha256", []byte(upstream.String())},
		{"compose.application.yaml", content}, {"compose.edge.yaml", content}, {"compose.feeds-egress.yaml", content},
		{"proxy/Caddyfile.fragment", content}, {"homepage/en.yaml", content}, {"homepage/nb.yaml", content},
	}
	var lock strings.Builder
	for _, file := range files {
		writeFixture(t, root, file.name, file.data, 0o600)
		fmt.Fprintf(&lock, "%s  %s\n", digest(file.data), file.name)
	}
	data := []byte(lock.String())
	writeFixture(t, root, "artifacts.sha256", data, 0o600)
	return Trust{BundleDirectory: root, BundleLockSHA256: digest(data)},
		lifecycle.Artifact{ModuleID: "ploos.awareness", Version: "0.1.0", ManifestSHA256: digest(manifest)}
}

func TestArtifactVerification(t *testing.T) {
	trust, pin := staging(t)
	probe, err := verifiedProbe(trust, pin)
	if err != nil || probe.Port != 18083 || probe.HealthPath != "/" ||
		!strings.HasPrefix(probe.Image, "docker.io/glanceapp/glance:") {
		t.Fatalf("unexpected probe %+v, %v", probe, err)
	}
	for _, tc := range []struct {
		name string
		mess string
		edit func(Trust, *lifecycle.Artifact)
	}{
		{"upstream drift", "checksum", func(trust Trust, _ *lifecycle.Artifact) {
			writeFixture(t, trust.BundleDirectory, "upstream/compose.yaml", []byte("changed"), 0o600)
		}},
		{"manifest mismatch", "registry pin", func(_ Trust, pin *lifecycle.Artifact) {
			pin.ManifestSHA256 = strings.Repeat("a", 64)
		}},
		{"unexpected file", "unapproved artifact", func(trust Trust, _ *lifecycle.Artifact) {
			writeFixture(t, trust.BundleDirectory, "upstream/config/extra.yaml", []byte("unexpected"), 0o600)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trust, pin := staging(t)
			tc.edit(trust, &pin)
			_, err := verifiedProbe(trust, pin)
			wantError(t, err, tc.mess)
		})
	}
	trust.BundleLockSHA256 = strings.Repeat("a", 64)
	_, err = verifiedProbe(trust, pin)
	wantError(t, err, "approved checksum")
}

func TestRejectsTraversalAndSymlink(t *testing.T) {
	trust, pin := staging(t)
	if runtime.GOOS != "windows" {
		target := filepath.Join(trust.BundleDirectory, "upstream/compose.yaml")
		if err := os.Rename(target, target+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target+".saved", target); err != nil {
			t.Fatal(err)
		}
		_, err := verifiedProbe(trust, pin)
		wantError(t, err, "file type mismatch")
	}
	payload := []byte(strings.Repeat("a", 64) + "  ../outside\n")
	writeFixture(t, trust.BundleDirectory, "artifacts.sha256", payload, 0o600)
	trust.BundleLockSHA256 = digest(payload)
	_, err := verifiedProbe(trust, pin)
	wantError(t, err, "malformed artifact lock entry")
}

func TestExecutableTrustAndReviewDrift(t *testing.T) {
	root := t.TempDir()
	binary := []byte("#!/bin/sh\nexit 0\n")
	path := filepath.Join(root, "ploos-deploy")
	writeFixture(t, root, "ploos-deploy", binary, 0o500)
	_, err := approvedBinary(Trust{Executable: path, ExecutableSHA256: strings.Repeat("b", 64)})
	wantError(t, err, "checksum")
	_, err = approvedBinary(Trust{Executable: path, ExecutableSHA256: digest(binary)})
	wantError(t, err, "unexpected Go build identity")

	input := Review{DeployPlan: "dry run", DeployRender: "preview", EdgePlan: lifecycle.Plan{
		SiteSHA256: strings.Repeat("1", 64), InventorySHA256: strings.Repeat("2", 64),
	}}
	first, err := fingerprint(input, "")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := fingerprint(input, first.ReviewSHA256); err != nil || again.ReviewSHA256 != first.ReviewSHA256 {
		t.Fatalf("unchanged review failed revalidation: %v", err)
	}
	input.EdgePlan.SiteSHA256 = strings.Repeat("3", 64)
	_, err = fingerprint(input, first.ReviewSHA256)
	wantError(t, err, "review drift")
}
