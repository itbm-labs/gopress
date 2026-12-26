package plugins

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const CMSVersion = "1.0.0"

// Manifest mirrors the GoPress plugin manifest.json specification.
type Manifest struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	MinCMSVersion string            `json:"min_cms_version"`
	Description   string            `json:"description,omitempty"`
	Author        string            `json:"author,omitempty"`
	Executables   map[string]string `json:"executables"`
	Checksums     map[string]string `json:"checksums,omitempty"` // optional sha256 keyed by os-arch
	Permissions   []string          `json:"permissions"`
	Capabilities  []string          `json:"capabilities,omitempty"`
	PostTypes     []PostTypeDef     `json:"post_types,omitempty"`
	Taxonomies    []TaxonomyDef     `json:"taxonomies,omitempty"`
	AdminPages    []AdminPageDef    `json:"admin_pages,omitempty"`
	Hooks         HooksDef          `json:"hooks"`

	// Dir is the resolved directory on disk containing manifest.json (not serialized).
	Dir string `json:"-"`
}

type PostTypeDef struct {
	Slug        string `json:"slug"`
	Label       string `json:"label"`
	Public      bool   `json:"public"`
	HasArchive  bool   `json:"has_archive"`
	RewriteSlug string `json:"rewrite_slug"`
}

// rewriteBase returns the first URL segment of the post type's permalinks.
func (pt PostTypeDef) rewriteBase() string {
	if pt.RewriteSlug != "" {
		return pt.RewriteSlug
	}
	return pt.Slug
}

type TaxonomyDef struct {
	Slug         string   `json:"slug"`
	Label        string   `json:"label"`
	PostTypes    []string `json:"post_types"`
	Hierarchical bool     `json:"hierarchical"`
}

type AdminPageDef struct {
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Capability string `json:"capability"`
	Icon       string `json:"icon,omitempty"`
	Bundle     string `json:"bundle,omitempty"`
}

type FilterDef struct {
	Name     string `json:"name"`
	Priority int    `json:"priority"`
}

type HooksDef struct {
	Blocks     []string    `json:"blocks,omitempty"`
	Shortcodes []string    `json:"shortcodes,omitempty"`
	Filters    []FilterDef `json:"filters,omitempty"`
	Actions    []string    `json:"actions,omitempty"`
}

// ParseManifest reads and validates a plugin's manifest.json from dir.
func ParseManifest(dir string) (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("read manifest.json: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode manifest.json: %w", err)
	}
	m.Dir = dir
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks required fields, ID syntax, and CMS version compatibility.
func (m *Manifest) Validate() error {
	// The ID names the plugin's directory, so it must not be "." or ".." or hidden from discovery.
	if m.ID == "" || strings.HasPrefix(m.ID, ".") || strings.ContainsAny(m.ID, `/\ `) {
		return errors.New("manifest: invalid or empty plugin id")
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("manifest: name is required")
	}
	if strings.TrimSpace(m.Version) == "" {
		return errors.New("manifest: version is required")
	}
	if m.MinCMSVersion != "" && compareSemver(CMSVersion, m.MinCMSVersion) < 0 {
		return fmt.Errorf("manifest: plugin %s requires GoPress >= %s (running %s)", m.ID, m.MinCMSVersion, CMSVersion)
	}
	return nil
}

// ExecutablePath resolves and validates the binary matching the current host OS/arch.
func (m *Manifest) ExecutablePath() (string, error) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	rel, ok := m.Executables[platform]
	if !ok || rel == "" {
		return "", fmt.Errorf("plugin %s has no executable for platform %s", m.ID, platform)
	}
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("plugin %s executable path %q escapes plugin directory", m.ID, rel)
	}
	full := filepath.Join(m.Dir, rel)
	info, err := os.Stat(full)
	if err != nil {
		return "", fmt.Errorf("plugin %s binary missing: %w", m.ID, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("plugin %s binary path is a directory", m.ID)
	}

	if expected := strings.TrimSpace(m.Checksums[platform]); expected != "" {
		actual, err := fileSHA256(full)
		if err != nil {
			return "", fmt.Errorf("checksum plugin %s: %w", m.ID, err)
		}
		if !strings.EqualFold(actual, expected) {
			return "", fmt.Errorf("plugin %s checksum mismatch: got %s, want %s", m.ID, actual, expected)
		}
	}
	return full, nil
}

// Map returns the manifest as generic JSON for storage.
func (m *Manifest) Map() (map[string]any, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = json.Unmarshal(raw, &out)
	return out, err
}

// PermissionSet converts Permissions into a fast lookup map.
func (m *Manifest) PermissionSet() map[string]bool {
	set := make(map[string]bool, len(m.Permissions))
	for _, p := range m.Permissions {
		set[strings.TrimSpace(p)] = true
	}
	return set
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func compareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := range 3 {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}
