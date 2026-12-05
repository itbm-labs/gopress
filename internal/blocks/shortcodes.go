package blocks

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

// ShortcodeHandler renders a parsed shortcode into HTML.
type ShortcodeHandler func(attrs map[string]string, inner string) string

// ShortcodeContext carries site data and optional plugin shortcode delegation.
type ShortcodeContext struct {
	SiteName   string
	Now        time.Time
	PluginFunc func(name string, attrs map[string]string, inner string) (string, bool)
}

var (
	rePairedShortcode = regexp.MustCompile(`\[([a-zA-Z0-9_-]+)([^\]]*)\]([\s\S]*?)\[/([a-zA-Z0-9_-]+)\]`)
	reSelfShortcode   = regexp.MustCompile(`\[([a-zA-Z0-9_-]+)([^\]]*)/?\]`)
	reAttrPair        = regexp.MustCompile(`([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s\]]+))`)
)

// ApplyShortcodes parses WordPress [shortcode attr="val"] tags and delegates to
// built-in core handlers or registered plugin handlers.
func ApplyShortcodes(input string, sc ShortcodeContext) string {
	if !strings.Contains(input, "[") {
		return input
	}

	now := sc.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	builtins := map[string]ShortcodeHandler{
		"year": func(_ map[string]string, _ string) string {
			return fmt.Sprintf("%d", now.Year())
		},
		"site_name": func(_ map[string]string, _ string) string {
			return html.EscapeString(sc.SiteName)
		},
		"caption": func(attrs map[string]string, inner string) string {
			capText := attrs["caption"]
			if capText == "" {
				capText = inner
			}
			return fmt.Sprintf(`<figure class="gp-shortcode-caption">%s<figcaption>%s</figcaption></figure>`,
				SanitizePostHTML(inner), html.EscapeString(capText))
		},
		"callout": func(attrs map[string]string, inner string) string {
			tone := safeClassToken(attrs["type"])
			if tone == "" {
				tone = "info"
			}
			return fmt.Sprintf(`<aside class="gp-callout gp-callout-%s">%s</aside>`, tone, SanitizePostHTML(inner))
		},
	}

	resolve := func(name string, rawAttrs string, inner string) (string, bool) {
		attrs := parseShortcodeAttrs(rawAttrs)
		if fn, ok := builtins[name]; ok {
			return fn(attrs, inner), true
		}
		if sc.PluginFunc != nil {
			if out, ok := sc.PluginFunc(name, attrs, inner); ok {
				return out, true
			}
		}
		return "", false
	}

	// Pass 1: paired shortcodes [tag ...]inner[/tag]
	out := rePairedShortcode.ReplaceAllStringFunc(input, func(match string) string {
		sub := rePairedShortcode.FindStringSubmatch(match)
		if len(sub) != 5 || sub[1] != sub[4] {
			return match
		}
		if rendered, ok := resolve(sub[1], sub[2], sub[3]); ok {
			return rendered
		}
		return match
	})

	// Pass 2: self-closing shortcodes [tag attr="val"]
	out = reSelfShortcode.ReplaceAllStringFunc(out, func(match string) string {
		sub := reSelfShortcode.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		if rendered, ok := resolve(sub[1], sub[2], ""); ok {
			return rendered
		}
		return match
	})

	return out
}

func parseShortcodeAttrs(raw string) map[string]string {
	attrs := map[string]string{}
	matches := reAttrPair.FindAllStringSubmatch(raw, -1)
	for _, m := range matches {
		val := m[2]
		if val == "" {
			val = m[3]
		}
		if val == "" {
			val = m[4]
		}
		attrs[strings.ToLower(m[1])] = val
	}
	return attrs
}
