package deployadapter

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
)

type Adapter struct{ Trust Trust }

// Review contains the Edge plan and a representative, read-only Deploy
// transcript. The Deploy render is a single-service preview, never a bundle.
type Review struct {
	ReviewSHA256       string         `json:"reviewSha256"`
	DeployRevision     string         `json:"deployRevision"`
	DeployVersion      string         `json:"deployVersion"`
	ExecutableSHA256   string         `json:"executableSha256"`
	BundleLockSHA256   string         `json:"bundleLockSha256"`
	EdgePlan           lifecycle.Plan `json:"edgePlan"`
	Scope              string         `json:"scope"`
	DeployPlan         string         `json:"deployPlan,omitempty"`
	DeployRender       string         `json:"deployRender,omitempty"`
	ExecutionSupported bool           `json:"executionSupported"`
	Reason             string         `json:"reason"`
}

var _ lifecycle.DeploymentAdapter = Adapter{}

// VerifyArtifact cannot attest that the pinned CLI can verify an executable
// Edge deployment. Preview integrity checks never fulfill this interface.
func (Adapter) VerifyArtifact(context.Context, lifecycle.Artifact) error {
	return ErrExecutionUnsupported
}

func (Adapter) Apply(context.Context, lifecycle.Plan) (lifecycle.State, error) {
	return lifecycle.Failed, ErrExecutionUnsupported
}

func (Adapter) RuntimeStatus(context.Context, lifecycle.Artifact) (lifecycle.State, error) {
	return "", ErrStatusUnsupported
}

// Preview rebuilds the review. Passing an expected checksum makes it a
// revalidation of an operator-reviewed snapshot rather than a new review.
func (a Adapter) Preview(ctx context.Context, edge lifecycle.Plan, expectedSHA256 string) (Review, error) {
	if err := edge.CheckFingerprint(); err != nil {
		return Review{}, err
	}
	if expectedSHA256 != "" && !hexDigest.MatchString(expectedSHA256) {
		return Review{}, fmt.Errorf("review checksum must be 64 lowercase hex digits")
	}
	if edge.NoOp || edge.Artifact == nil || !edge.Operation.Valid() ||
		edge.ModuleID != edge.Artifact.ModuleID || len(edge.Blockers) == 0 {
		return Review{}, fmt.Errorf("expected an effective, blocked Edge lifecycle plan")
	}
	probe, err := verifiedProbe(a.Trust, *edge.Artifact)
	if err != nil {
		return Review{}, err
	}
	binary, err := approvedBinary(a.Trust)
	if err != nil {
		return Review{}, err
	}
	dryRun, rendered, err := runProbe(ctx, binary, probe)
	if err != nil {
		return Review{}, err
	}
	result := Review{
		DeployRevision: Revision, DeployVersion: Version,
		ExecutableSHA256: a.Trust.ExecutableSHA256, BundleLockSHA256: a.Trust.BundleLockSHA256,
		EdgePlan: edge, Scope: "read-only Glance sample; excludes Awareness bundle and shared Edge services",
		DeployPlan: dryRun, DeployRender: rendered, Reason: ErrExecutionUnsupported.Error(),
	}
	return fingerprint(result, expectedSHA256)
}

func fingerprint(result Review, expectedSHA256 string) (Review, error) {
	result.ReviewSHA256 = ""
	data, err := json.Marshal(result)
	if err != nil {
		return Review{}, err
	}
	result.ReviewSHA256 = digest(data)
	if expectedSHA256 != "" && result.ReviewSHA256 != expectedSHA256 {
		return Review{}, fmt.Errorf("review drift: regenerate the preview and obtain a new approval")
	}
	return result, nil
}

func approvedBinary(trust Trust) ([]byte, error) {
	if !filepath.IsAbs(trust.Executable) || !hexDigest.MatchString(trust.ExecutableSHA256) {
		return nil, fmt.Errorf("require an absolute executable path and explicit SHA-256 pin")
	}
	resolved, err := filepath.EvalSymlinks(trust.Executable)
	if err != nil || resolved != trust.Executable {
		return nil, fmt.Errorf("Deploy executable is unavailable or symlinked")
	}
	info, err := os.Lstat(trust.Executable)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 ||
		info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 || info.Mode().Perm()&0o111 == 0 {
		return nil, fmt.Errorf("Deploy executable must be a regular executable without group/world write or set-ID permissions")
	}
	file, err := os.Open(trust.Executable)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := readVerifiedFile(file, info, 64<<20)
	if err != nil || digest(data) != trust.ExecutableSHA256 {
		return nil, fmt.Errorf("Deploy executable checksum does not match the approved pin")
	}
	meta, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil || meta.Path != "github.com/Ploos-AS/Ploos-Deploy/cmd/ploos-deploy" {
		return nil, fmt.Errorf("Deploy executable has unexpected Go build identity")
	}
	settings := map[string]string{}
	for _, setting := range meta.Settings {
		settings[setting.Key] = setting.Value
	}
	if settings["vcs"] != "git" || settings["vcs.revision"] != Revision ||
		settings["vcs.modified"] != "false" || settings["CGO_ENABLED"] != "0" {
		return nil, fmt.Errorf("Deploy executable must be built from the clean pinned Git revision with cgo disabled")
	}
	return data, nil
}

func runProbe(ctx context.Context, binary []byte, probe probeManifest) (plan, render string, err error) {
	dir, err := os.MkdirTemp("/tmp", "ploos-deploy-preview-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	// Run a private copy of the exact verified bytes rather than reopening the
	// original path. The JSON is generated from fixed and validated values.
	executable := filepath.Join(dir, "ploos-deploy")
	config := filepath.Join(dir, "preview.json")
	if err := os.WriteFile(executable, binary, 0o500); err != nil {
		return "", "", err
	}
	data, err := json.Marshal(probe)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(config, data, 0o400); err != nil {
		return "", "", err
	}
	version, err := call(ctx, dir, executable, "version")
	if err != nil {
		return "", "", err
	}
	if version != "ploos-deploy "+Version+"\n" {
		return "", "", fmt.Errorf("unexpected Deploy CLI version response")
	}
	plan, err = call(ctx, dir, executable, "plan", config)
	if err != nil {
		return "", "", err
	}
	render, err = call(ctx, dir, executable, "render", config)
	return plan, render, err
}

func call(ctx context.Context, dir, executable string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/nonexistent", "LANG=C", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	var out boundedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		// Never relay arbitrary subprocess output on failure.
		if ctx.Err() != nil {
			return "", fmt.Errorf("Deploy %s interrupted: %w", args[0], ctx.Err())
		}
		return "", fmt.Errorf("Deploy %s failed", args[0])
	}
	if out.data.Len() == 0 {
		return "", fmt.Errorf("Deploy %s returned no output", args[0])
	}
	return out.data.String(), nil
}

type boundedOutput struct{ data bytes.Buffer }

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.data.Len()+len(data) > 64<<10 {
		return 0, fmt.Errorf("Deploy output exceeds preview budget")
	}
	return b.data.Write(data)
}
