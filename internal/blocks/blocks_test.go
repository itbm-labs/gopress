package blocks

import (
	"strings"
	"testing"
	"time"

	"github.com/itbm-labs/gopress/models"
)

func TestRenderCoreAndDynamicBlocks(t *testing.T) {
	nodes := []models.BlockNode{
		{
			InstanceID: "h1",
			BlockType:  "core/heading",
			Attributes: map[string]any{"level": 2, "content": "Architecture"},
		},
		{
			InstanceID: "p1",
			BlockType:  "core/paragraph",
			Attributes: map[string]any{"content": "Safe text <script>alert(1)</script>"},
		},
		{
			InstanceID: "dyn-1",
			BlockType:  "acme/product-grid",
			Attributes: map[string]any{"limit": 4},
		},
		{
			InstanceID: "sc-1",
			BlockType:  "core/shortcode",
			Attributes: map[string]any{"content": "Copyright [year] [site_name]"},
		},
	}

	res := Render(nodes, RenderOptions{
		AllowUnsafeHTML: false,
		ShortcodeCtx: ShortcodeContext{
			SiteName: "GoPress",
			Now:      time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		},
	})

	if strings.Contains(res.HTML, "<script>") {
		t.Fatalf("expected XSS script tag to be stripped, got: %s", res.HTML)
	}
	if !strings.Contains(res.HTML, "Copyright 2026 GoPress") {
		t.Fatalf("expected shortcodes to expand, got: %s", res.HTML)
	}
	if len(res.DynamicBlocks) != 1 || res.DynamicBlocks[0].BlockType != "acme/product-grid" {
		t.Fatalf("expected 1 dynamic block ref, got %+v", res.DynamicBlocks)
	}

	hydrated := HydrateDynamic(res.HTML, res.DynamicBlocks, map[string]string{
		"dyn-1": `<div class="products">4 products</div>`,
	})
	if !strings.Contains(hydrated, `<div class="products">4 products</div>`) {
		t.Fatalf("expected dynamic block hydration, got: %s", hydrated)
	}
}

func TestSanitizeCommentHTML(t *testing.T) {
	dirty := `<p>Great post! <a href="https://example.com">Link</a><img src=x onerror=alert(1)><script>evil()</script></p>`
	clean := SanitizeCommentHTML(dirty)
	if strings.Contains(clean, "script") || strings.Contains(clean, "onerror") {
		t.Fatalf("expected clean comment html, got %s", clean)
	}
	if !strings.Contains(clean, `rel="nofollow`) {
		t.Fatalf("expected rel=nofollow on links, got %s", clean)
	}
}
