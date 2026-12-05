// Package deployadapter implements the read-only bridge to the pinned Deploy CLI.
package deployadapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
	"github.com/Ploos-AS/Ploos-Edge/internal/manifest"
)

const Revision = "4771e8f0aa93f200b81cb57c2c552f09486da5f9"
const Version = "0.1.0-dev"

const awarenessRevision = "b784a96b3e9bf0d9a49b70c03132f8f95f1eb901"

var (
	ErrExecutionUnsupported = errors.New("pinned Ploos Deploy cannot apply Edge module bundles")
	ErrStatusUnsupported    = errors.New("pinned Ploos Deploy has no Edge runtime status command; inventory is last recorded state")
	hexDigest               = regexp.MustCompile(`^[a-f0-9]{64}$`)
	safePath                = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	glanceImage             = regexp.MustCompile(`^docker[.]io/glanceapp/glance:v[0-9]+[.][0-9]+[.][0-9]+@sha256:[a-f0-9]{64}$`)
)

type Trust struct {
	Executable       string
	ExecutableSHA256 string
	BundleDirectory  string
	BundleLockSHA256 string
}

type probeManifest struct {
	Name       string `json:"name"`
	Image      string `json:"image"`
	Port       int    `json:"port"`
	HealthPath string `json:"health_path"`
}

func verifiedProbe(trust Trust, pin lifecycle.Artifact) (probeManifest, error) {
	if pin.ModuleID != "ploos.awareness" || pin.Version != "0.1.0" || !hexDigest.MatchString(trust.BundleLockSHA256) {
		return probeManifest{}, fmt.Errorf("only a locally pinned Awareness release is eligible for this preview")
	}
	dir, err := filepath.Abs(trust.BundleDirectory)
	if err != nil || trust.BundleDirectory == "" {
		return probeManifest{}, fmt.Errorf("an explicit staged bundle directory is required")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return probeManifest{}, fmt.Errorf("staged bundle directory is unavailable or symlinked")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return probeManifest{}, err
	}
	defer root.Close()
	lockBytes, err := readBundleFile(root, "artifacts.sha256", 128<<10)
	if err != nil || digest(lockBytes) != trust.BundleLockSHA256 {
		return probeManifest{}, fmt.Errorf("bundle lock does not match the approved checksum")
	}
	files, err := verifyList(root, "", lockBytes)
	if err != nil {
		return probeManifest{}, err
	}
	for _, required := range []string{"module.yaml", "source-revision", "upstream.sha256", "compose.application.yaml",
		"compose.edge.yaml", "compose.feeds-egress.yaml", "proxy/Caddyfile.fragment", "homepage/en.yaml", "homepage/nb.yaml"} {
		if _, ok := files[required]; !ok {
			return probeManifest{}, fmt.Errorf("bundle lock omits %q", required)
		}
	}
	upstream, err := verifyList(root, "upstream/", files["upstream.sha256"])
	if err != nil {
		return probeManifest{}, err
	}
	for _, required := range []string{"upstream/compose.yaml", "upstream/LICENSE", "upstream/config/glance/en/glance.yml",
		"upstream/config/glance/nb/glance.yml", "upstream/config/rss-bridge/config.ini.php", "upstream/config/rss-bridge/whitelist.txt"} {
		if _, ok := upstream[required]; !ok {
			return probeManifest{}, fmt.Errorf("upstream lock omits %q", required)
		}
	}
	if string(files["source-revision"]) != awarenessRevision+"\n" {
		return probeManifest{}, fmt.Errorf("unsupported Awareness source revision")
	}
	if err := fs.WalkDir(root.FS(), ".", func(name string, item fs.DirEntry, err error) error {
		if err != nil || (item != nil && item.IsDir()) {
			return err
		}
		_, inBundle := files[name]
		_, inSource := upstream[name]
		if !item.Type().IsRegular() || (!inBundle && !inSource && name != "artifacts.sha256") {
			return fmt.Errorf("unapproved artifact %q", name)
		}
		return nil
	}); err != nil {
		return probeManifest{}, err
	}

	manifestBytes := files["module.yaml"]
	if digest(manifestBytes) != pin.ManifestSHA256 {
		return probeManifest{}, fmt.Errorf("bundle manifest differs from the Edge registry pin")
	}
	document, err := manifest.Parse(bytes.NewReader(manifestBytes))
	if err != nil {
		return probeManifest{}, err
	}
	if document.ID != pin.ModuleID || document.Version != pin.Version || document.Status != "release" {
		return probeManifest{}, fmt.Errorf("bundle identity does not match the eligible Edge release")
	}
	var selected struct {
		Images       []struct{ Service, Reference string }
		HealthChecks []struct {
			Service, Type, Path string
			Port                int
		}
	}
	if err := json.Unmarshal(document.JSON, &selected); err != nil {
		return probeManifest{}, err
	}
	for _, image := range selected.Images {
		for _, check := range selected.HealthChecks {
			if image.Service == "glance" && glanceImage.MatchString(image.Reference) &&
				check.Service == "glance" && check.Type == "http" && check.Port == 8080 && check.Path == "/" {
				return probeManifest{"awareness-preview", image.Reference, 18083, check.Path}, nil
			}
		}
	}
	return probeManifest{}, fmt.Errorf("the release does not match the documented Glance preview contract")
}

func verifyList(root *os.Root, prefix string, lock []byte) (map[string][]byte, error) {
	lines := strings.Split(strings.TrimSuffix(string(lock), "\n"), "\n")
	if len(lines) > 256 {
		return nil, fmt.Errorf("artifact lock has too many entries")
	}
	files := map[string][]byte{}
	total := 0
	for _, line := range lines {
		sum, name, ok := strings.Cut(line, "  ")
		if !ok || !hexDigest.MatchString(sum) || !safePath.MatchString(name) ||
			!fs.ValidPath(name) || name == "." || name == "artifacts.sha256" || strings.HasPrefix(name, "upstream/") {
			return nil, fmt.Errorf("malformed artifact lock entry")
		}
		name = prefix + name
		if _, exists := files[name]; exists {
			return nil, fmt.Errorf("duplicate locked artifact %q", name)
		}
		data, err := readBundleFile(root, name, 1<<20)
		if err != nil || digest(data) != sum {
			return nil, fmt.Errorf("artifact checksum or file type mismatch for %q", name)
		}
		total += len(data)
		if total > 16<<20 {
			return nil, fmt.Errorf("artifact lock exceeds the byte budget")
		}
		files[name] = data
	}
	return files, nil
}

func readBundleFile(root *os.Root, name string, limit int64) ([]byte, error) {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		info, err := root.Lstat(parent)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("unsafe artifact directory %q", parent)
		}
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular artifact %q", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readVerifiedFile(f, info, limit)
}

func readVerifiedFile(f *os.File, info fs.FileInfo, limit int64) ([]byte, error) {
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("artifact changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("artifact is unreadable or exceeds its byte budget")
	}
	return data, nil
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
