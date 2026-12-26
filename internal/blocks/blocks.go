package blocks

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"slices"
	"strings"

	"github.com/itbm-labs/gopress/models"
)

// BlockDefinition describes a block type for the visual Block Editor inspector.
type BlockDefinition struct {
	Type        string         `json:"type"`
	Title       string         `json:"title"`
	Category    string         `json:"category"` // text, media, design, widgets, embed, plugin
	Description string         `json:"description"`
	Dynamic     bool           `json:"dynamic"`
	PluginID    string         `json:"plugin_id,omitempty"`
	Defaults    map[string]any `json:"defaults,omitempty"`
}

// DynamicBlockRef identifies a dynamic/plugin block encountered during rendering
// so GoPress can hydrate all dynamic blocks on a page in a single batched gRPC pass.
type DynamicBlockRef struct {
	InstanceID     string
	BlockType      string
	AttributesJSON []byte
	InnerHTML      string
}

// RenderResult carries pre-rendered static HTML alongside any dynamic block references
// awaiting live hydration via the gRPC plugin Dispatcher.
type RenderResult struct {
	HTML          string
	DynamicBlocks []DynamicBlockRef
}

// RenderOptions controls HTML sanitization and shortcode evaluation during block rendering.
type RenderOptions struct {
	AllowUnsafeHTML bool
	ShortcodeCtx    ShortcodeContext
}

// CoreCatalog returns the built-in Gutenberg-compatible block catalog.
func CoreCatalog() []BlockDefinition {
	return []BlockDefinition{
		{Type: "core/paragraph", Title: "Paragraph", Category: "text", Description: "Start with the basic building block of all narrative.", Defaults: map[string]any{"content": "", "align": "left"}},
		{Type: "core/heading", Title: "Heading", Category: "text", Description: "Introduce new sections and organize content.", Defaults: map[string]any{"content": "", "level": 2}},
		{Type: "core/quote", Title: "Quote", Category: "text", Description: "Give quoted text visual emphasis.", Defaults: map[string]any{"content": "", "citation": ""}},
		{Type: "core/code", Title: "Code", Category: "text", Description: "Display code snippets with monospace formatting.", Defaults: map[string]any{"content": "", "language": "go"}},
		{Type: "core/list", Title: "List", Category: "text", Description: "Create a bulleted or numbered list.", Defaults: map[string]any{"ordered": false, "items": []string{""}}},
		{Type: "core/image", Title: "Image", Category: "media", Description: "Insert an image with alt text and optional caption.", Defaults: map[string]any{"url": "", "alt": "", "caption": ""}},
		{Type: "core/gallery", Title: "Gallery", Category: "media", Description: "Display multiple images in a responsive grid.", Defaults: map[string]any{"columns": 3, "images": []any{}}},
		{Type: "core/cover", Title: "Cover", Category: "media", Description: "Add an image or color cover banner with overlay text.", Defaults: map[string]any{"url": "", "title": "", "overlayColor": "#0f172a"}},
		{Type: "core/table", Title: "Table", Category: "text", Description: "Create structured data tables.", Defaults: map[string]any{"headers": []string{"Column 1", "Column 2"}, "rows": [][]string{{"", ""}}}},
		{Type: "core/columns", Title: "Columns", Category: "design", Description: "Display content in multiple responsive columns.", Defaults: map[string]any{"columns": 2}},
		{Type: "core/group", Title: "Group", Category: "design", Description: "Gather blocks inside a layout container.", Defaults: map[string]any{"className": "", "background": ""}},
		{Type: "core/button", Title: "Button", Category: "design", Description: "Prompt visitors to take action with a call-to-action link.", Defaults: map[string]any{"text": "Learn more", "url": "#", "style": "solid"}},
		{Type: "core/separator", Title: "Separator", Category: "design", Description: "Create a visual break between sections.", Defaults: map[string]any{}},
		{Type: "core/spacer", Title: "Spacer", Category: "design", Description: "Add vertical whitespace between blocks.", Defaults: map[string]any{"height": 32}},
		{Type: "core/embed", Title: "Embed", Category: "embed", Description: "Embed external media URLs safely.", Defaults: map[string]any{"url": "", "caption": ""}},
		{Type: "core/html", Title: "Custom HTML", Category: "widgets", Description: "Add custom HTML markup (sanitized for non-administrators).", Defaults: map[string]any{"content": ""}},
		{Type: "core/shortcode", Title: "Shortcode", Category: "widgets", Description: "Insert a legacy WordPress [shortcode] tag.", Defaults: map[string]any{"content": ""}},
	}
}

// PlaceholderComment returns the deterministic HTML comment marker used for dynamic block hydration.
// Authors choose both values, so they are escaped to stop them from closing the comment.
func PlaceholderComment(instanceID, blockType string) string {
	return fmt.Sprintf("<!-- gopress:block:%s:%s -->", html.EscapeString(instanceID), html.EscapeString(blockType))
}

// Render converts a BlockNode AST into static HTML plus a list of dynamic plugin block refs.
func Render(nodes []models.BlockNode, opts RenderOptions) RenderResult {
	var buf bytes.Buffer
	var dynamic []DynamicBlockRef

	for i, node := range nodes {
		renderNode(&buf, &dynamic, node, i, opts)
	}

	out := buf.String()
	if !opts.AllowUnsafeHTML {
		// The sanitizer removes comments, so swap hydration markers for sentinel tokens around it.
		// The tokens are random, because an author who could write one in an attribute could
		// place a plugin's HTML there and break out of the attribute.
		nonce := rand.Text()
		token := func(i int) string { return fmt.Sprintf("GOPRESS%sBLOCK%dX", nonce, i) }
		for i, ref := range dynamic {
			out = strings.ReplaceAll(out, PlaceholderComment(ref.InstanceID, ref.BlockType), token(i))
		}
		out = SanitizePostHTML(out)
		for i, ref := range dynamic {
			out = strings.ReplaceAll(out, token(i), PlaceholderComment(ref.InstanceID, ref.BlockType))
		}
	}

	return RenderResult{
		HTML:          out,
		DynamicBlocks: dynamic,
	}
}

// CollectDynamicBlocks walks a BlockNode tree and collects all non-core dynamic blocks
// so pre-cached posts can hydrate live plugin blocks without re-rendering static blocks.
func CollectDynamicBlocks(nodes []models.BlockNode, opts RenderOptions) []DynamicBlockRef {
	var refs []DynamicBlockRef
	for i, node := range nodes {
		collectDynamic(&refs, node, i, opts)
	}
	return refs
}

func collectDynamic(refs *[]DynamicBlockRef, node models.BlockNode, index int, opts RenderOptions) {
	id := node.InstanceID
	if id == "" {
		id = fmt.Sprintf("blk-%d", index)
	}
	if !isCoreBlock(node.BlockType) {
		var innerBuf bytes.Buffer
		for j, child := range node.InnerBlocks {
			renderNode(&innerBuf, refs, child, j, opts)
		}
		attrsJSON, _ := json.Marshal(node.Attributes)
		*refs = append(*refs, DynamicBlockRef{
			InstanceID:     id,
			BlockType:      node.BlockType,
			AttributesJSON: attrsJSON,
			InnerHTML:      innerBuf.String(),
		})
		return
	}
	for j, child := range node.InnerBlocks {
		collectDynamic(refs, child, j, opts)
	}
}

// HydrateDynamic replaces dynamic block placeholders with rendered plugin HTML.
// Inner blocks come before their parents in refs. The loop runs backwards so that a
// parent's HTML is in place before the placeholders inside it are replaced.
func HydrateDynamic(contentHTML string, refs []DynamicBlockRef, rendered map[string]string) string {
	out := contentHTML
	for _, ref := range slices.Backward(refs) {
		replacement := fmt.Sprintf("<!-- block %s unavailable -->", html.EscapeString(ref.BlockType))
		if h, ok := rendered[ref.InstanceID]; ok {
			replacement = h
		}
		out = strings.ReplaceAll(out, PlaceholderComment(ref.InstanceID, ref.BlockType), replacement)
	}
	return out
}

// SanitizeRawBlocks returns a copy of nodes with the raw HTML in core/html and
// core/shortcode blocks sanitized. Content from people who may not publish raw HTML
// must be stored in this form, because an administrator who later saves the same
// blocks renders them without sanitization.
func SanitizeRawBlocks(nodes []models.BlockNode) []models.BlockNode {
	out := slices.Clone(nodes)
	for i := range out {
		node := &out[i]
		if raw := attrString(node.Attributes, "content"); raw != "" {
			switch node.BlockType {
			case "core/html":
				node.Attributes = maps.Clone(node.Attributes)
				node.Attributes["content"] = SanitizePostHTML(raw)
			case "core/shortcode":
				node.Attributes = maps.Clone(node.Attributes)
				node.Attributes["content"] = sanitizeShortcodeText(raw)
			}
		}
		node.InnerBlocks = SanitizeRawBlocks(node.InnerBlocks)
	}
	return out
}

// EnsureInstanceIDs returns a copy of nodes in which each block has an ID that no other
// block in the tree has. The output of a plugin block is matched to its position by this
// ID, so two blocks with the same ID would show the same output.
func EnsureInstanceIDs(nodes []models.BlockNode) []models.BlockNode {
	used := map[string]bool{}
	var collect func(nodes []models.BlockNode)
	collect = func(nodes []models.BlockNode) {
		for _, node := range nodes {
			used[node.InstanceID] = true
			collect(node.InnerBlocks)
		}
	}
	collect(nodes)

	next := 0
	seen := map[string]bool{"": true}
	var assign func(nodes []models.BlockNode) []models.BlockNode
	assign = func(nodes []models.BlockNode) []models.BlockNode {
		out := slices.Clone(nodes)
		for i := range out {
			for seen[out[i].InstanceID] {
				next++
				if id := fmt.Sprintf("block-%d", next); !used[id] {
					out[i].InstanceID = id
				}
			}
			seen[out[i].InstanceID] = true
			out[i].InnerBlocks = assign(out[i].InnerBlocks)
		}
		return out
	}
	return assign(nodes)
}

func isCoreBlock(blockType string) bool {
	return strings.HasPrefix(blockType, "core/")
}

func renderNode(buf *bytes.Buffer, dynamic *[]DynamicBlockRef, node models.BlockNode, index int, opts RenderOptions) {
	id := node.InstanceID
	if id == "" {
		id = fmt.Sprintf("blk-%d", index)
	}

	if !isCoreBlock(node.BlockType) {
		var inner bytes.Buffer
		for j, child := range node.InnerBlocks {
			renderNode(&inner, dynamic, child, j, opts)
		}
		attrsJSON, _ := json.Marshal(node.Attributes)
		*dynamic = append(*dynamic, DynamicBlockRef{
			InstanceID:     id,
			BlockType:      node.BlockType,
			AttributesJSON: attrsJSON,
			InnerHTML:      inner.String(),
		})
		buf.WriteString(PlaceholderComment(id, node.BlockType))
		return
	}

	switch node.BlockType {
	case "core/paragraph":
		content := attrString(node.Attributes, "content")
		align := safeAlign(attrString(node.Attributes, "align"))
		if align != "" {
			fmt.Fprintf(buf, `<p class="gp-block-paragraph has-text-align-%s">%s</p>`, align, formatInline(content))
		} else {
			fmt.Fprintf(buf, `<p class="gp-block-paragraph">%s</p>`, formatInline(content))
		}

	case "core/heading":
		level := attrInt(node.Attributes, "level", 2)
		if level < 1 || level > 6 {
			level = 2
		}
		content := attrString(node.Attributes, "content")
		fmt.Fprintf(buf, `<h%d class="gp-block-heading">%s</h%d>`, level, html.EscapeString(content), level)

	case "core/quote":
		content := attrString(node.Attributes, "content")
		citation := attrString(node.Attributes, "citation")
		buf.WriteString(`<blockquote class="gp-block-quote"><p>`)
		buf.WriteString(formatInline(content))
		buf.WriteString(`</p>`)
		if citation != "" {
			fmt.Fprintf(buf, `<cite>%s</cite>`, html.EscapeString(citation))
		}
		buf.WriteString(`</blockquote>`)

	case "core/code":
		content := attrString(node.Attributes, "content")
		lang := safeClassToken(attrString(node.Attributes, "language"))
		if lang != "" {
			fmt.Fprintf(buf, `<pre class="gp-block-code"><code class="language-%s">%s</code></pre>`, lang, html.EscapeString(content))
		} else {
			fmt.Fprintf(buf, `<pre class="gp-block-code"><code>%s</code></pre>`, html.EscapeString(content))
		}

	case "core/list":
		tag := "ul"
		if attrBool(node.Attributes, "ordered") {
			tag = "ol"
		}
		items := attrStringSlice(node.Attributes, "items")
		fmt.Fprintf(buf, `<%s class="gp-block-list">`, tag)
		for _, item := range items {
			if strings.TrimSpace(item) == "" {
				continue
			}
			fmt.Fprintf(buf, `<li>%s</li>`, formatInline(item))
		}
		fmt.Fprintf(buf, `</%s>`, tag)

	case "core/image":
		url := safeURL(attrString(node.Attributes, "url"))
		alt := html.EscapeString(attrString(node.Attributes, "alt"))
		caption := attrString(node.Attributes, "caption")
		if url == "" {
			return
		}
		buf.WriteString(`<figure class="gp-block-image">`)
		fmt.Fprintf(buf, `<img src="%s" alt="%s" loading="lazy">`, html.EscapeString(url), alt)
		if caption != "" {
			fmt.Fprintf(buf, `<figcaption>%s</figcaption>`, html.EscapeString(caption))
		}
		buf.WriteString(`</figure>`)

	case "core/gallery":
		cols := attrInt(node.Attributes, "columns", 3)
		if cols < 1 || cols > 6 {
			cols = 3
		}
		fmt.Fprintf(buf, `<div class="gp-block-gallery gp-cols-%d">`, cols)
		if rawImgs, ok := node.Attributes["images"].([]any); ok {
			for _, item := range rawImgs {
				if m, ok := item.(map[string]any); ok {
					u := safeURL(attrString(m, "url"))
					if u == "" {
						continue
					}
					a := html.EscapeString(attrString(m, "alt"))
					fmt.Fprintf(buf, `<figure><img src="%s" alt="%s" loading="lazy"></figure>`, html.EscapeString(u), a)
				}
			}
		}
		buf.WriteString(`</div>`)

	case "core/cover":
		url := safeURL(attrString(node.Attributes, "url"))
		title := attrString(node.Attributes, "title")
		buf.WriteString(`<div class="gp-block-cover">`)
		if url != "" {
			fmt.Fprintf(buf, `<img class="gp-block-cover-bg" src="%s" alt="%s">`, html.EscapeString(url), html.EscapeString(title))
		}
		buf.WriteString(`<div class="gp-block-cover-inner">`)
		if title != "" {
			fmt.Fprintf(buf, `<h2>%s</h2>`, html.EscapeString(title))
		}
		for j, child := range node.InnerBlocks {
			renderNode(buf, dynamic, child, j, opts)
		}
		buf.WriteString(`</div></div>`)

	case "core/table":
		buf.WriteString(`<figure class="gp-block-table"><table>`)
		if headers := attrStringSlice(node.Attributes, "headers"); len(headers) > 0 {
			buf.WriteString(`<thead><tr>`)
			for _, h := range headers {
				fmt.Fprintf(buf, `<th>%s</th>`, html.EscapeString(h))
			}
			buf.WriteString(`</tr></thead>`)
		}
		buf.WriteString(`<tbody>`)
		if rawRows, ok := node.Attributes["rows"].([]any); ok {
			for _, rawRow := range rawRows {
				if cells, ok := rawRow.([]any); ok {
					buf.WriteString(`<tr>`)
					for _, c := range cells {
						fmt.Fprintf(buf, `<td>%s</td>`, html.EscapeString(fmt.Sprint(c)))
					}
					buf.WriteString(`</tr>`)
				}
			}
		}
		buf.WriteString(`</tbody></table></figure>`)

	case "core/columns":
		cols := attrInt(node.Attributes, "columns", len(node.InnerBlocks))
		if cols < 1 {
			cols = 2
		}
		fmt.Fprintf(buf, `<div class="gp-block-columns gp-cols-%d">`, cols)
		for j, child := range node.InnerBlocks {
			renderNode(buf, dynamic, child, j, opts)
		}
		buf.WriteString(`</div>`)

	case "core/column":
		buf.WriteString(`<div class="gp-block-column">`)
		for j, child := range node.InnerBlocks {
			renderNode(buf, dynamic, child, j, opts)
		}
		buf.WriteString(`</div>`)

	case "core/group":
		extra := safeClassToken(attrString(node.Attributes, "className"))
		if extra != "" {
			fmt.Fprintf(buf, `<div class="gp-block-group %s">`, extra)
		} else {
			buf.WriteString(`<div class="gp-block-group">`)
		}
		for j, child := range node.InnerBlocks {
			renderNode(buf, dynamic, child, j, opts)
		}
		buf.WriteString(`</div>`)

	case "core/button":
		text := attrString(node.Attributes, "text")
		url := safeURL(attrString(node.Attributes, "url"))
		if url == "" {
			url = "#"
		}
		fmt.Fprintf(buf, `<div class="gp-block-button"><a class="gp-button" href="%s">%s</a></div>`, html.EscapeString(url), html.EscapeString(text))

	case "core/buttons":
		buf.WriteString(`<div class="gp-block-buttons">`)
		for j, child := range node.InnerBlocks {
			renderNode(buf, dynamic, child, j, opts)
		}
		buf.WriteString(`</div>`)

	case "core/separator":
		buf.WriteString(`<hr class="gp-block-separator">`)

	case "core/spacer":
		height := attrInt(node.Attributes, "height", 32)
		if height < 4 {
			height = 4
		}
		if height > 400 {
			height = 400
		}
		fmt.Fprintf(buf, `<div class="gp-block-spacer" style="height:%dpx" aria-hidden="true"></div>`, height)

	case "core/embed":
		url := safeURL(attrString(node.Attributes, "url"))
		caption := attrString(node.Attributes, "caption")
		if url == "" {
			return
		}
		buf.WriteString(`<figure class="gp-block-embed">`)
		fmt.Fprintf(buf, `<a href="%s" rel="noopener noreferrer" target="_blank">%s</a>`, html.EscapeString(url), html.EscapeString(url))
		if caption != "" {
			fmt.Fprintf(buf, `<figcaption>%s</figcaption>`, html.EscapeString(caption))
		}
		buf.WriteString(`</figure>`)

	case "core/html":
		raw := attrString(node.Attributes, "content")
		if opts.AllowUnsafeHTML {
			buf.WriteString(raw)
		} else {
			buf.WriteString(SanitizePostHTML(raw))
		}

	case "core/shortcode":
		raw := attrString(node.Attributes, "content")
		out := ApplyShortcodes(raw, opts.ShortcodeCtx)
		if !opts.AllowUnsafeHTML {
			// Render sanitizes the page too, but not the inner HTML that plugin blocks receive.
			out = SanitizePostHTML(out)
		}
		buf.WriteString(out)

	default:
		for j, child := range node.InnerBlocks {
			renderNode(buf, dynamic, child, j, opts)
		}
	}
}

func formatInline(s string) string {
	// Allow sanitized basic inline HTML if present; otherwise escape safely.
	if strings.Contains(s, "<") && strings.Contains(s, ">") {
		return SanitizePostHTML(s)
	}
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>")
}

func attrString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func attrInt(m map[string]any, key string, fallback int) int {
	if m == nil {
		return fallback
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return fallback
	}
}

func attrBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func attrStringSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func safeURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	lower := strings.ToLower(u)
	if strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "/") ||
		strings.HasPrefix(lower, "#") ||
		strings.HasPrefix(lower, "mailto:") {
		return u
	}
	return ""
}

func safeAlign(a string) string {
	switch a {
	case "left", "center", "right":
		return a
	default:
		return ""
	}
}

func safeClassToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
