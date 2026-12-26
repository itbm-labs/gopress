package themes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itbm-labs/gopress/internal/seo"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/resources"
)

func TestTemplateHierarchyAndChildThemeInheritance(t *testing.T) {
	// Point to repository themes directory relative to internal/themes.
	themesDir := filepath.Join("..", "..", "themes")
	engine := NewEngine(themesDir, resources.ThemeFallbacks, noRewrite)

	list, err := engine.ListThemes()
	if err != nil {
		t.Fatalf("list themes: %v", err)
	}
	if len(list) < 2 {
		t.Fatalf("expected starter-folio and starter-folio-dark themes, got %d", len(list))
	}

	// Child theme should inherit parent's single.html while applying dark palette tokens.
	post := models.Post{ID: 1, PostType: "post", Slug: "hello-gopress", Title: "Hello Dark World"}
	site := models.Site{Name: "GoPress", Locale: "en", PermalinkStructure: "/%postname%/"}

	htmlOut, resolved, err := engine.Render("starter-folio-dark", SingleCandidates(post), TemplateData{
		Site:         site,
		Meta:         seo.BuildPostMeta("https://gopress.dev", site, post, ""),
		Post:         &post,
		RenderedHTML: "<p>Body</p>",
	})
	if err != nil {
		t.Fatalf("render child theme: %v", err)
	}
	if resolved != "starter-folio/templates/single.html" {
		t.Fatalf("expected parent single.html resolution, got %q", resolved)
	}
	if !strings.Contains(htmlOut, "#0b1120") || !strings.Contains(htmlOut, "/themes/starter-folio/assets/style.css") || !strings.Contains(htmlOut, "/themes/starter-folio-dark/assets/child.css") {
		t.Fatalf("expected merged parent+child stylesheets and dark CSS vars in output")
	}

	// Verify child theme template override wins over parent when present in a temp themes dir.
	tmp := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmp, "parent", "templates"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, "child", "templates"), 0o755)
	_ = os.WriteFile(filepath.Join(tmp, "parent", "theme.json"), []byte(`{"slug":"parent","name":"Parent"}`), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "parent", "templates", "single.html"), []byte(`PARENT:{{.Post.Title}}`), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "child", "theme.json"), []byte(`{"slug":"child","name":"Child","parent":"parent"}`), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "child", "templates", "single-post-special.html"), []byte(`CHILD-SPECIAL:{{.Post.Title}}`), 0o644)

	customEngine := NewEngine(tmp, resources.ThemeFallbacks, noRewrite)
	special := models.Post{ID: 2, PostType: "post", Slug: "special", Title: "VIP"}
	out, src, err := customEngine.Render("child", SingleCandidates(special), TemplateData{Site: site, Post: &special})
	if err != nil {
		t.Fatalf("render custom child override: %v", err)
	}
	if src != "child/templates/single-post-special.html" || out != "CHILD-SPECIAL:VIP" {
		t.Fatalf("unexpected override result: src=%q out=%q", src, out)
	}

	// Verify fallback to compiled //go:embed core views when theme is missing.
	out, src, err = customEngine.Render("missing-theme", NotFoundCandidates(), TemplateData{Site: site})
	if err != nil {
		t.Fatalf("render core fallback: %v", err)
	}
	if src != "core:fallback/404.html" || !strings.Contains(out, "404") {
		t.Fatalf("unexpected core fallback: src=%q out=%q", src, out)
	}
}

func noRewrite(string) string { return "" }

func writeTheme(t *testing.T, dir, slug, themeJSON string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, slug), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, slug, "theme.json"), []byte(themeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadThemeStopsAtACircularParent(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "a", `{"slug":"a","name":"A","parent":"b"}`)
	writeTheme(t, dir, "b", `{"slug":"b","name":"B","parent":"a"}`)

	theme, err := NewEngine(dir, resources.ThemeFallbacks, noRewrite).LoadTheme("a")
	if err != nil || theme.Name != "A" {
		t.Fatalf("load circular theme: theme=%+v err=%v", theme, err)
	}
}

func TestCustomCSSCannotCloseTheStyleElement(t *testing.T) {
	site := models.Site{Name: "GoPress"}
	site.Settings.V.CustomCSS = "p{color:red}</STYLE><script>alert(1)</script>"
	site.Settings.V.ThemeOverrides = map[string]string{"color-bg": "red</Style><script>alert(2)</script>"}

	out, _, err := NewEngine(t.TempDir(), resources.ThemeFallbacks, noRewrite).
		Render("missing", NotFoundCandidates(), TemplateData{Site: site})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	// Markup inside the style element is inert as long as only the template closes it.
	if n := strings.Count(strings.ToLower(out), "</style"); n != 1 {
		t.Fatalf("site CSS escaped its style element: %s", out)
	}
	if !strings.Contains(out, "p{color:red}") {
		t.Fatal("valid custom CSS was lost")
	}
}

func TestPostURLUsesTheRewriteSlug(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "shop", `{"slug":"shop","name":"Shop"}`)
	if err := os.MkdirAll(filepath.Join(dir, "shop", "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shop", "templates", "index.html"), []byte(`{{postURL .Site .Post}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(dir, resources.ThemeFallbacks, func(string) string { return "store" })
	product := models.Post{PostType: "product", Slug: "keyboard"}
	out, _, err := engine.Render("shop", []string{"index.html"}, TemplateData{Post: &product})
	if err != nil || out != "/store/keyboard/" {
		t.Fatalf("postURL = %q, err=%v", out, err)
	}
}

func TestGrandchildThemeInheritsFromAllAncestors(t *testing.T) {
	dir := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("base/theme.json", `{"slug":"base","name":"Base"}`)
	write("base/templates/single.html", `BASE:{{.Post.Title}}`)
	write("child/theme.json", `{"slug":"child","name":"Child","parent":"base"}`)
	write("grandchild/theme.json", `{"slug":"grandchild","name":"Grandchild","parent":"child"}`)

	post := models.Post{PostType: "post", Slug: "x", Title: "T"}
	out, _, err := NewEngine(dir, resources.ThemeFallbacks, noRewrite).Render("grandchild", SingleCandidates(post), TemplateData{Post: &post})
	if err != nil || out != "BASE:T" {
		t.Fatalf("render = %q, %v", out, err)
	}
}
