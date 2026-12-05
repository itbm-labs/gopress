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
	engine := NewEngine(themesDir, resources.ThemeFallbacks)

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

	customEngine := NewEngine(tmp, resources.ThemeFallbacks)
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
