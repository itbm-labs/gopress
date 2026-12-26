package themes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/internal/seo"
	"github.com/itbm-labs/gopress/models"
)

// ThemeJSON models WordPress-style theme.json metadata and design tokens.
type ThemeJSON struct {
	Slug          string              `json:"slug"`
	Name          string              `json:"name"`
	Version       string              `json:"version"`
	Author        string              `json:"author"`
	Description   string              `json:"description"`
	Parent        string              `json:"parent,omitempty"`
	Screenshot    string              `json:"screenshot,omitempty"`
	MenuLocations map[string]string   `json:"menu_locations,omitempty"`
	WidgetAreas   []string            `json:"widget_areas,omitempty"`
	Settings      ThemeSettingsTokens `json:"settings,omitempty"`
	Stylesheets   []string            `json:"stylesheets,omitempty"`
}

type ThemeSettingsTokens struct {
	Colors     map[string]string `json:"colors,omitempty"`
	Typography map[string]string `json:"typography,omitempty"`
	Spacing    map[string]string `json:"spacing,omitempty"`
	Layout     map[string]string `json:"layout,omitempty"`
}

// TemplateData is passed to every rendered public theme template.
type TemplateData struct {
	Site         models.Site
	Theme        ThemeJSON
	Meta         seo.MetaTags
	CurrentPath  string
	SearchQuery  string
	ArchiveTitle string
	ArchiveDesc  string
	Post         *models.Post
	Posts        []models.Post
	RenderedHTML template.HTML
	Comments     []*models.CommentNode
	Menus        map[string][]models.MenuItem
	Categories   []models.Term
	Tags         []models.Term
	PluginCSS    []string
	PluginJS     []string
	ThemeVarsCSS template.CSS
	CustomCSS    template.CSS
	CurrentUser  *models.User
	Page         int
	TotalPages   int
	HasPrev      bool
	HasNext      bool
	PrevURL      string
	NextURL      string
	FlashNotice  string
	FlashError   string
	CSRFToken    string
	Year         int
	ResolvedFile string
}

// Engine discovers, validates, resolves, and renders themes with Child Theme inheritance
// and compiled //go:embed fallback templates.
type Engine struct {
	themesDir  string
	fallbackFS fs.FS
	funcs      template.FuncMap

	mu       sync.RWMutex
	cache    map[string]resolvedTemplate
	themesMu sync.RWMutex
	themes   map[string]ThemeJSON
}

type resolvedTemplate struct {
	sourcePath string
	tmpl       *template.Template
}

// NewEngine creates a theme engine reading runtime themes from themesDir and falling
// back to embedded core views under fallbackFS (e.g. resources.Views subdir "fallback").
// rewriteSlug returns the URL base of a Custom Post Type, or "" when it has none.
func NewEngine(themesDir string, fallbackFS fs.FS, rewriteSlug func(postType string) string) *Engine {
	return &Engine{
		themesDir:  themesDir,
		fallbackFS: fallbackFS,
		funcs:      templateFuncs(rewriteSlug),
		cache:      make(map[string]resolvedTemplate),
		themes:     make(map[string]ThemeJSON),
	}
}

// ClearCache flushes compiled template and metadata caches (called on theme switch/upload).
func (e *Engine) ClearCache() {
	e.mu.Lock()
	e.cache = make(map[string]resolvedTemplate)
	e.mu.Unlock()

	e.themesMu.Lock()
	e.themes = make(map[string]ThemeJSON)
	e.themesMu.Unlock()
}

// ThemesDir returns the filesystem root containing runtime themes.
func (e *Engine) ThemesDir() string {
	return e.themesDir
}

// ListThemes discovers every valid theme inside themesDir.
func (e *Engine) ListThemes() ([]ThemeJSON, error) {
	entries, err := os.ReadDir(e.themesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var list []ThemeJSON
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		meta, err := e.LoadTheme(entry.Name())
		if err != nil {
			continue
		}
		list = append(list, meta)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Slug < list[j].Slug })
	return list, nil
}

// LoadTheme parses theme.json for a theme slug, merging parent theme design tokens
// when the theme declares "parent".
func (e *Engine) LoadTheme(slug string) (ThemeJSON, error) {
	return e.loadTheme(slug)
}

// loadTheme loads slug on behalf of its descendants, which are listed so that
// themes that name each other as parent do not recurse forever.
func (e *Engine) loadTheme(slug string, descendants ...string) (ThemeJSON, error) {
	slug = cleanSlug(slug)
	if slug == "" {
		return defaultCoreTheme(), nil
	}

	e.themesMu.RLock()
	if cached, ok := e.themes[slug]; ok {
		e.themesMu.RUnlock()
		return cached, nil
	}
	e.themesMu.RUnlock()

	raw, err := os.ReadFile(filepath.Join(e.themesDir, slug, "theme.json"))
	if err != nil {
		return ThemeJSON{}, fmt.Errorf("load theme %q: %w", slug, err)
	}
	var meta ThemeJSON
	if err := json.Unmarshal(raw, &meta); err != nil {
		return ThemeJSON{}, fmt.Errorf("parse theme.json for %q: %w", slug, err)
	}
	// The directory name is the slug: templates and assets are read from that directory.
	meta.Slug = slug

	// Merge parent theme tokens so child themes inherit palette, typography, menus, and stylesheets.
	lineage := append(descendants, slug)
	if meta.Parent != "" && !slices.Contains(lineage, meta.Parent) {
		if parent, err := e.loadTheme(meta.Parent, lineage...); err == nil {
			meta = mergeParentTheme(parent, meta)
		}
	}

	e.themesMu.Lock()
	e.themes[slug] = meta
	e.themesMu.Unlock()
	return meta, nil
}

// BuildThemeVarsCSS turns theme.json design tokens plus site customizer overrides into :root CSS variables.
func BuildThemeVarsCSS(theme ThemeJSON, overrides map[string]string) string {
	var b strings.Builder
	b.WriteString(":root {\n")
	writeGroup := func(prefix string, m map[string]string) {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			val := m[k]
			if ov, ok := overrides[prefix+"-"+k]; ok && ov != "" {
				val = ov
			}
			fmt.Fprintf(&b, "  --gp-%s-%s: %s;\n", prefix, k, sanitizeCSSValue(val))
		}
	}
	writeGroup("color", theme.Settings.Colors)
	writeGroup("font", theme.Settings.Typography)
	writeGroup("space", theme.Settings.Spacing)
	writeGroup("layout", theme.Settings.Layout)
	b.WriteString("}\n")
	return b.String()
}

// Render resolves the highest-precedence template in the WordPress hierarchy for the
// active theme (including parent inheritance and core fallbacks) and executes it.
func (e *Engine) Render(themeSlug string, candidates []string, data TemplateData) (string, string, error) {
	themeMeta, err := e.LoadTheme(themeSlug)
	if err != nil {
		themeMeta = defaultCoreTheme()
		themeSlug = ""
	}
	data.Theme = themeMeta
	data.ThemeVarsCSS = template.CSS(BuildThemeVarsCSS(themeMeta, data.Site.Settings.V.ThemeOverrides))
	data.CustomCSS = template.CSS(escapeStyleEnd(data.Site.Settings.V.CustomCSS))
	if data.Year == 0 {
		data.Year = time.Now().UTC().Year()
	}

	cacheKey := themeSlug + "::" + strings.Join(candidates, "|")
	e.mu.RLock()
	resolved, ok := e.cache[cacheKey]
	e.mu.RUnlock()

	if !ok {
		compiled, srcPath, err := e.compileFirstMatch(themeMeta, candidates)
		if err != nil {
			return "", "", err
		}
		resolved = resolvedTemplate{sourcePath: srcPath, tmpl: compiled}
		e.mu.Lock()
		e.cache[cacheKey] = resolved
		e.mu.Unlock()
	}

	data.ResolvedFile = resolved.sourcePath
	var buf bytes.Buffer
	if err := resolved.tmpl.Execute(&buf, data); err != nil {
		return "", resolved.sourcePath, fmt.Errorf("render template %s: %w", resolved.sourcePath, err)
	}
	return buf.String(), resolved.sourcePath, nil
}

func (e *Engine) compileFirstMatch(theme ThemeJSON, candidates []string) (*template.Template, string, error) {
	searchLayers := e.layersForTheme(theme)

	var chosenBody string
	var chosenSource string
	for _, cand := range candidates {
		cand = filepath.Base(cand)
		for _, layer := range searchLayers {
			if body, src, ok := layer.readTemplate(cand); ok {
				chosenBody = body
				chosenSource = src
				break
			}
		}
		if chosenSource != "" {
			break
		}
	}

	if chosenSource == "" {
		return nil, "", fmt.Errorf("no template matched candidates %v", candidates)
	}

	tmpl := template.New(filepath.Base(chosenSource)).Funcs(e.funcs)

	// Load reusable template parts (header, footer, sidebar, etc.) in reverse precedence
	// so child theme parts override parent theme parts, which override core fallback parts.
	for i := len(searchLayers) - 1; i >= 0; i-- {
		parts := searchLayers[i].readParts()
		for name, src := range parts {
			if _, err := tmpl.New("parts/" + name).Parse(src); err != nil {
				return nil, chosenSource, fmt.Errorf("parse part %s: %w", name, err)
			}
		}
	}

	if _, err := tmpl.Parse(chosenBody); err != nil {
		return nil, chosenSource, fmt.Errorf("parse template %s: %w", chosenSource, err)
	}
	return tmpl, chosenSource, nil
}

type templateLayer struct {
	name    string
	diskDir string
	embedFS fs.FS
	isEmbed bool
}

func (l templateLayer) readTemplate(file string) (string, string, bool) {
	if l.isEmbed {
		if l.embedFS == nil {
			return "", "", false
		}
		b, err := fs.ReadFile(l.embedFS, "fallback/"+file)
		if err != nil {
			return "", "", false
		}
		return string(b), "core:fallback/" + file, true
	}
	full := filepath.Join(l.diskDir, "templates", file)
	b, err := os.ReadFile(full)
	if err != nil {
		return "", "", false
	}
	return string(b), l.name + "/templates/" + file, true
}

func (l templateLayer) readParts() map[string]string {
	out := map[string]string{}
	if l.isEmbed {
		if l.embedFS == nil {
			return out
		}
		entries, err := fs.ReadDir(l.embedFS, "fallback/parts")
		if err != nil {
			return out
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".html") {
				continue
			}
			if b, err := fs.ReadFile(l.embedFS, "fallback/parts/"+entry.Name()); err == nil {
				out[entry.Name()] = string(b)
			}
		}
		return out
	}

	partsDir := filepath.Join(l.diskDir, "parts")
	entries, err := os.ReadDir(partsDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".html") {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(partsDir, entry.Name())); err == nil {
			out[entry.Name()] = string(b)
		}
	}
	return out
}

func (e *Engine) layersForTheme(theme ThemeJSON) []templateLayer {
	var layers []templateLayer
	if theme.Slug != "" && theme.Slug != "core-fallback" {
		layers = append(layers, templateLayer{
			name:    theme.Slug,
			diskDir: filepath.Join(e.themesDir, theme.Slug),
		})
	}
	lineage := []string{theme.Slug}
	for parent := cleanSlug(theme.Parent); parent != "" && !slices.Contains(lineage, parent); {
		lineage = append(lineage, parent)
		layers = append(layers, templateLayer{
			name:    parent,
			diskDir: filepath.Join(e.themesDir, parent),
		})
		meta, err := e.LoadTheme(parent)
		if err != nil {
			break
		}
		parent = cleanSlug(meta.Parent)
	}
	layers = append(layers, templateLayer{
		name:    "core",
		embedFS: e.fallbackFS,
		isEmbed: true,
	})
	return layers
}

func mergeParentTheme(parent, child ThemeJSON) ThemeJSON {
	merged := child
	merged.Settings.Colors = mergeStringMap(parent.Settings.Colors, child.Settings.Colors)
	merged.Settings.Typography = mergeStringMap(parent.Settings.Typography, child.Settings.Typography)
	merged.Settings.Spacing = mergeStringMap(parent.Settings.Spacing, child.Settings.Spacing)
	merged.Settings.Layout = mergeStringMap(parent.Settings.Layout, child.Settings.Layout)
	merged.MenuLocations = mergeStringMap(parent.MenuLocations, child.MenuLocations)

	// Resolve stylesheets against the theme that owns them, parent first.
	merged.Stylesheets = nil
	for _, theme := range []ThemeJSON{parent, child} {
		for _, sheet := range theme.Stylesheets {
			merged.Stylesheets = append(merged.Stylesheets, assetURL(theme, sheet))
		}
	}
	return merged
}

// assetURL returns the public URL of a file in the theme's assets directory.
// Absolute URLs and root-relative paths are returned unchanged.
func assetURL(theme ThemeJSON, asset string) string {
	if strings.HasPrefix(asset, "/") || strings.HasPrefix(asset, "http://") || strings.HasPrefix(asset, "https://") {
		return asset
	}
	return "/themes/" + theme.Slug + "/assets/" + asset
}

func mergeStringMap(base, override map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(override))
	maps.Copy(out, base)
	maps.Copy(out, override)
	return out
}

func defaultCoreTheme() ThemeJSON {
	return ThemeJSON{
		Slug:        "core-fallback",
		Name:        "GoPress Core Fallback",
		Version:     "1.0.0",
		Author:      "GoPress",
		Description: "Built-in emergency fallback templates compiled into the GoPress binary.",
		MenuLocations: map[string]string{
			"primary": "Primary Navigation",
			"footer":  "Footer Navigation",
		},
		Settings: ThemeSettingsTokens{
			Colors: map[string]string{
				"bg":      "#ffffff",
				"surface": "#f8fafc",
				"text":    "#0f172a",
				"muted":   "#475569",
				"accent":  "#1d6ce0",
				"border":  "#e2e8f0",
			},
		},
	}
}

func templateFuncs(rewriteSlug func(postType string) string) template.FuncMap {
	return template.FuncMap{
		"postURL": func(site models.Site, post models.Post) string {
			return permalinks.BuildURL(site.PermalinkStructure, post, rewriteSlug(post.PostType))
		},
		"formatDate": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return ""
			}
			return t.UTC().Format("January 2, 2006")
		},
		"formatTime": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.UTC().Format("January 2, 2006")
		},
		"assetURL": assetURL,
		"safeHTML": func(s string) template.HTML {
			return template.HTML(s)
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
	}
}

func cleanSlug(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.Contains(s, "..") || strings.ContainsAny(s, `/\`) {
		return ""
	}
	return s
}

// sanitizeCSSValue removes the characters that would let a design token end its
// declaration, its rule, or the surrounding <style> element.
func sanitizeCSSValue(v string) string {
	return strings.TrimSpace(strings.NewReplacer(";", "", "{", "", "}", "", "<", "").Replace(v))
}

// escapeStyleEnd stops css from closing its <style> element. A backslash before "/"
// does not change the meaning of a CSS string or comment.
func escapeStyleEnd(css string) string {
	return strings.ReplaceAll(css, "</", `<\/`)
}
