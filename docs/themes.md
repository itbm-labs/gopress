# GoPress Theme Authoring Guide

GoPress features a **hybrid Theme Engine** (`internal/themes/`) implementing the full **WordPress Template Hierarchy**, **Child Theme inheritance**, **`theme.json` CSS design tokens**, and compiled `//go:embed` emergency fallbacks so a broken or missing theme can never take a site offline.

---

## Theme Directory Layout

Installable themes live under `GOPRESS_THEMES_DIR` (default `./themes/`):

```text
themes/
├── starter-folio/                 # Parent theme
│   ├── theme.json
│   ├── assets/
│   │   └── style.css
│   ├── parts/
│   │   ├── header.html
│   │   └── footer.html
│   └── templates/
│       ├── index.html
│       ├── single.html
│       ├── page.html
│       ├── archive.html
│       ├── search.html
│       └── 404.html
└── starter-folio-dark/            # Child theme inheriting starter-folio
    ├── theme.json                 # Declares "parent": "starter-folio"
    └── assets/
        └── child.css
```

---

## `theme.json` Design Tokens

`theme.json` defines theme metadata, optional parent inheritance, and CSS custom properties automatically injected into `<head>` as `--gp-*` variables:

```json
{
  "slug": "starter-folio-dark",
  "name": "Starter Folio Dark",
  "version": "1.0.0",
  "author": "GoPress Contributors",
  "description": "Dark editorial child theme inheriting Starter Folio templates.",
  "parent": "starter-folio",
  "settings": {
    "colors": {
      "bg": "#0b1120",
      "surface": "#111827",
      "text": "#f1f5f9",
      "muted": "#94a3b8",
      "accent": "#60a5fa",
      "border": "#1f2937"
    },
    "typography": {
      "body": "Inter, system-ui, sans-serif",
      "heading": "Newsreader, Georgia, serif",
      "mono": "JetBrains Mono, ui-monospace, monospace"
    },
    "layout": {
      "content-width": "740px",
      "wide-width": "1120px"
    }
  }
}
```

Site administrators can override any token or add custom CSS from **Admin → Themes** without editing theme files on disk.

---

## WordPress Template Hierarchy Resolution

For each view, GoPress checks candidates in order across:
1. **Active Child Theme** (`themes/<child>/templates/`)
2. **Parent Theme** (`themes/<parent>/templates/`, if `"parent"` is set). The parent can have its own parent
3. **Core Embedded Fallbacks** (`resources/fallback/`)

| View | Candidate Cascade (First Match Wins) |
| --- | --- |
| Front Page | Latest posts: `front-page.html` → `home.html` → `index.html`. Static homepage: `front-page.html`, then the Static Page cascade |
| Single Post / CPT | `single-{post_type}-{slug}.html` → `single-{post_type}.html` → `single.html` → `singular.html` → `index.html` |
| Static Page | Custom `post.Template` → `page-{slug}.html` → `page-{id}.html` → `page.html` → `singular.html` → `index.html` |
| Taxonomy Archive | `category-{slug}.html` → `category.html` (or `tag-{slug}.html` → `tag.html`) → `taxonomy-{taxonomy}-{slug}.html` → `taxonomy-{taxonomy}.html` → `taxonomy.html` → `archive.html` → `index.html` |
| Author Archive | `author-{username}.html` → `author.html` → `archive.html` → `index.html` |
| Date Archive | `date.html` → `archive.html` → `index.html` |
| Search Results | `search.html` → `index.html` |
| Not Found (404) | `404.html` → `index.html` |

Template parts (`parts/header.html`, `parts/footer.html`, etc.) also inherit from parent → child so a child theme can override just one partial or template file.

---

## Template Data & Built-In Functions

Every template receives a `themes.TemplateData` struct:

- `.Site` — Active `models.Site` (name, tagline, permalink structure, active theme, settings)
- `.Theme` — Resolved merged `ThemeJSON`
- `.ThemeVarsCSS` — The `:root { --gp-*; }` variables. Put it in a `<style>` element
- `.CustomCSS` — The Custom CSS of the site. Put it in the same `<style>` element, after `.ThemeVarsCSS`
- `.Meta` — Built-in SEO meta (`Title`, `Description`, `Canonical`, `Robots`, `OGType`, `OGImage`, `SiteName`, `JSONLD`)
- `.Post` / `.RenderedHTML` — Current entry and hydrated block HTML (on singular views)
- `.Posts` — Slice of posts (on index, archive, and search views)
- `.Comments` — Nested `[]*models.CommentNode` tree
- `.Menus` — Map of assigned theme menus (`primary`, `footer`, `mobile`)
- `.CSRFToken` — Session CSRF token for comment forms
- `.PluginCSS` / `.PluginJS` — Stylesheets and scripts requested by hydrated dynamic blocks

### Helper Functions

- `{{ postURL .Site $post }}` — Builds the canonical permalink URL for `$post`
- `{{ assetURL .Theme "style.css" }}` — Builds `/themes/<slug>/assets/style.css` (served safely via Go's `os.OpenInRoot` to prevent path traversal)
- `{{ formatDate $post.PublishedAt }}` — Formats an optional time as `January 2, 2006`
- `{{ formatTime $comment.CreatedAt }}` — Does the same for a time that is always set
- `{{ safeHTML $str }}` — Marks already-sanitized HTML as `template.HTML`
- `{{ add $a $b }}`, `{{ sub $a $b }}` — Integer arithmetic, for example for page numbers

---

## Switching Themes

Switch themes from **Admin → Themes** or via CLI:

```bash
./gopress theme:list
./gopress theme:activate starter-folio-dark
```
