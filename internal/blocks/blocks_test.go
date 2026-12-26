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

func TestHydrateNestedDynamicBlocks(t *testing.T) {
	nodes := []models.BlockNode{{
		InstanceID: "outer", BlockType: "acme/box",
		InnerBlocks: []models.BlockNode{{InstanceID: "inner", BlockType: "acme/price"}},
	}}
	res := Render(nodes, RenderOptions{})
	html := HydrateDynamic(res.HTML, res.DynamicBlocks, map[string]string{
		"outer": "<div>" + res.DynamicBlocks[1].InnerHTML + "</div>",
		"inner": "<b>£5</b>",
	})
	if html != "<div><b>£5</b></div>" {
		t.Fatalf("hydrated = %s", html)
	}
}

func TestSanitizeRawBlocksKeepsShortcodeAttributes(t *testing.T) {
	in := []models.BlockNode{{BlockType: "core/shortcode", Attributes: map[string]any{
		"content": `[callout type="warning"]hi[/callout]<a href="/x" title="&quot; onclick=&quot;evil()">x</a><script>evil()</script>`,
	}}}
	out := attrString(SanitizeRawBlocks(in)[0].Attributes, "content")
	if !strings.HasPrefix(out, `[callout type="warning"]hi[/callout]`) {
		t.Errorf("shortcode was damaged: %s", out)
	}
	if strings.Contains(out, "<script") || strings.Contains(out, `" onclick="`) {
		t.Errorf("unsafe markup survived: %s", out)
	}
	if !strings.Contains(attrString(in[0].Attributes, "content"), "<script") {
		t.Error("the input was modified")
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

func TestAuthorsCannotForgeDynamicBlockTokens(t *testing.T) {
	// A guessable token in an attribute would let the HTML of a plugin close the attribute.
	forged := `<a href="/x" title="GOPRESSDYNBLOCKTOKEN0X">x</a>`
	res := Render([]models.BlockNode{
		{InstanceID: "a", BlockType: "core/html", Attributes: map[string]any{"content": forged}},
		{InstanceID: "b", BlockType: "acme/widget"},
	}, RenderOptions{})
	if !strings.Contains(res.HTML, `title="GOPRESSDYNBLOCKTOKEN0X"`) {
		t.Fatalf("a forged token was replaced: %s", res.HTML)
	}
}

func TestEnsureInstanceIDsMakesEachBlockAddressable(t *testing.T) {
	nodes := EnsureInstanceIDs([]models.BlockNode{
		{InstanceID: "a", BlockType: "acme/one"},
		{InstanceID: "a", BlockType: "acme/two", InnerBlocks: []models.BlockNode{{BlockType: "acme/three"}}},
	})
	seen := map[string]bool{}
	for _, id := range []string{nodes[0].InstanceID, nodes[1].InstanceID, nodes[1].InnerBlocks[0].InstanceID} {
		if id == "" || seen[id] {
			t.Fatalf("missing or duplicate block ID %q", id)
		}
		seen[id] = true
	}
}
