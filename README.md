# GoPress

[![CI](https://github.com/itbm-labs/gopress/actions/workflows/ci.yml/badge.svg)](https://github.com/itbm-labs/gopress/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**GoPress** is an open-source, WordPress-compatible Content Management System (CMS) built in **Go** on [**Laravel Go**](https://go.laravel.com) (`go.laravel.com`), pairing single-binary performance and memory safety with a modern **Inertia.js v3 + React 19 + Tailwind CSS v4** visual publishing studio and **crash-isolated out-of-process gRPC plugins**.

> WordPress's publishing ergonomics, template hierarchy, permalinks, RBAC, and WXR portability — compiled into a single Go binary with zero PHP runtime overhead and crash-proof plugins.

---

## Walkthrough

![GoPress Interactive Walkthrough](docs/screenshots/walkthrough.webp)

*25-second tour: Public Storefront (`starter-folio`) → rendered Gutenberg & gRPC plugin blocks → Inertia v3 Admin Dashboard → visual Block Editor, Block Inserter & SEO Inspector → live out-of-process gRPC plugin telemetry & Site Health → instant `starter-folio-dark` child-theme switching.*

---

## Screenshots

### Public Storefront — Light & Dark Child Themes

| `starter-folio` (Parent Theme) | `starter-folio-dark` (Child Theme) |
| :---: | :---: |
| ![GoPress Public Storefront Light Theme](docs/screenshots/storefront-light.png) | ![GoPress Public Storefront Dark Child Theme](docs/screenshots/storefront-dark.png) |

### Visual Gutenberg-Style Block Editor

![GoPress Visual Block Editor](docs/screenshots/block-editor.png)

### Admin Panel, Themes, gRPC Plugins & Site Health

| Admin Dashboard (`/admin`) | Themes & `theme.json` Customizer (`/admin/themes`) |
| :---: | :---: |
| ![GoPress Admin Dashboard](docs/screenshots/admin-dashboard.png) | ![GoPress Themes and Customizer](docs/screenshots/themes-customizer.png) |

| Out-of-Process gRPC Plugins (`/admin/plugins`) | Site Health & Runtime Telemetry (`/admin/health`) |
| :---: | :---: |
| ![GoPress Out-of-Process gRPC Plugins](docs/screenshots/plugins-grpc.png) | ![GoPress Site Health Telemetry](docs/screenshots/site-health.png) |

---

## Key Features

- **WordPress-Compatible Publishing Core**: Posts, Pages, Attachments, Synced Patterns (`wp_block`), and plugin-defined Custom Post Types backed by a structured Gutenberg-style JSONB Block AST (`content_blocks`), pre-rendered sanitized HTML (`content_html`), full revision history, background autosaves, and real-time Reverb WebSocket post locking.
- **Visual Gutenberg-Style Block Editor & Admin Panel (`/admin`)**: Built with Inertia.js v3, React 19, TypeScript, and Tailwind CSS v4 — featuring a categorized core + gRPC plugin block inserter, Media Library picker, SEO & JSON-LD inspector, revision restore timeline, and deferred dashboard widgets.
- **Crash-Isolated Out-of-Process gRPC Plugins**: Powered by HashiCorp `go-plugin`, each plugin runs as an independent OS subprocess over local gRPC with per-plugin Bearer token authentication, least-privilege permission enforcement, namespaced options, exponential crash recovery, hot activation/deactivation, and concurrent batched `errgroup` block hydration.
- **Hybrid Theme Engine & Child Themes**: Full WordPress Template Hierarchy (`single-{type}-{slug}.html` → `single-{type}.html` → `single.html` → `index.html`), parent/child theme inheritance, `theme.json` CSS design token variables (`--gp-*`), customizer overrides, safe static asset serving via `os.OpenInRoot`, and compiled `//go:embed` emergency fallbacks. Ships with `starter-folio` and child theme `starter-folio-dark`.
- **WordPress Permalinks & Canonical SEO**: Pretty permalinks (`/%postname%/`, `/%year%/%monthnum%/%day%/%postname%/`, numeric, plain, and CPT rewrite bases), automatic `301` canonical redirects on historical slugs (`_old_slugs`) and `?p=<id>` queries, JSON-LD (`Article`, `WebSite`), RSS 2.0, Atom 1.0, chunked 2,000-URL XML sitemaps (`/sitemap.xml`, `/sitemap-post-1.xml`), and editable `/robots.txt`.
- **WordPress RBAC & Application Passwords**: Built-in role hierarchy (`super_admin`, `administrator`, `editor`, `author`, `contributor`, `subscriber`), capability policies, and SHA-256 hashed Bearer Application Passwords (`gp_...`) for headless clients.
- **Headless REST API (`/api/v1`) & Webhooks**: Complete JSON API with public reads, Bearer-authenticated CRUD, `PATCH` partial updates preserving omitted fields (`validation.Sometimes[T]`), and HMAC-SHA256 signed outgoing webhooks.
- **Durable Workflows & Async Jobs**: Built-in `PublishScheduledPost` (multi-day durable sleep), `EditorialApproval` (human-in-the-loop approve/reject), `GDPRPrivacyWorkflow` (ZIP export & comment anonymization), and `ProcessMediaAttachment` (dominant color extraction and Catmull-Rom thumbnails without EXIF metadata).
- **Native Multisite (`/network/admin`)**: Host and subdirectory-path tenant routing (`Site` context isolation across posts, media storage prefixes, options, themes, and page caches).
- **WordPress WXR 1.2 Migration & Built-In CLI**: Streaming WXR 1.2 XML import/export and 15 compiled WP-CLI-equivalent subcommands (`user:create`, `user:password`, `site:create`, `theme:activate`, `plugin:*`, `search-replace`, `cache:flush`, `import:wxr`, `export:wxr`, `health:check`).
- **Multi-Database Support**: Portable schema migrations supporting **PostgreSQL**, **MySQL / MariaDB**, and **SQLite**.

---

## Quickstart

### Prerequisites

- **Go 1.27+** (or Go 1.24+ with `GOTOOLCHAIN=auto`)
- **Node.js 22+** and `npm`

### 1. Configure & Seed

```bash
git clone https://github.com/itbm-labs/gopress.git
cd gopress

cp .env.example .env
go run . key:generate
go run . migrate
go run . db:seed
```

### 2. Build Frontend Assets & Start GoPress

```bash
npm install
npm run build
go run . serve
```

Visit:
- **Public Storefront**: `http://127.0.0.1:8000`
- **Admin Dashboard**: `http://127.0.0.1:8000/admin`
- **REST API v1**: `http://127.0.0.1:8000/api/v1/site`
- **RSS / Sitemap**: `http://127.0.0.1:8000/feed` · `http://127.0.0.1:8000/sitemap.xml`

**Super Admin account**: the email address is `admin@gopress.local`. `db:seed` makes a random password and shows it one time. If you lose the password, set a new one with `go run . user:password admin`.

### Local Development with Hot Reload

Run the Go server, background queue worker, and Vite dev server concurrently:

```bash
npm run dev
```

---

## Trying the Example Out-of-Process gRPC Plugin

GoPress ships with a runnable example plugin in [`examples/plugins/hello-banner`](examples/plugins/hello-banner/) built with the public [`pkg/pluginsdk`](pkg/pluginsdk/sdk.go):

```bash
# Build the plugin binary alongside its manifest.json
mkdir -p plugins/gopress.hello-banner/bin
cp examples/plugins/hello-banner/manifest.json plugins/gopress.hello-banner/
go build -o "plugins/gopress.hello-banner/bin/hello-banner-$(go env GOOS)-$(go env GOARCH)" ./examples/plugins/hello-banner

# Activate via CLI or from /admin/plugins (zero server restart required)
go run . plugin:list
go run . plugin:activate gopress.hello-banner
```

See [docs/plugins.md](docs/plugins.md) for the complete Plugin SDK & gRPC protocol guide.

---

## Built-In CLI Reference

Compile once (`go build -o gopress .`) and run any command directly from the single binary:

| Command | Description |
| --- | --- |
| `./gopress serve` | Start the HTTP server |
| `./gopress queue:work` | Run background media, webhook, and WXR jobs |
| `./gopress schedule:run` | Run due recurring tasks. Run it each minute, because it also publishes scheduled posts |
| `./gopress plugin:list` | List discovered gRPC plugins and activation status |
| `./gopress plugin:install <dir\|zip>` | Install a plugin bundle into `./plugins/` |
| `./gopress plugin:activate <id>` | Activate a plugin for a site (`--site=<id>`) |
| `./gopress plugin:deactivate <id>` | Deactivate a plugin for a site |
| `./gopress theme:list` | List installed parent/child themes |
| `./gopress theme:activate <slug>` | Switch active site theme and flush caches |
| `./gopress user:create <user> <email>` | Create a user (`--role=editor --site=<id> --name=... --password=...`) |
| `./gopress user:password <user\|email>` | Set a new password (`--password=...`, or a random one) |
| `./gopress site:list` | List multisite tenants |
| `./gopress site:create <domain> <name>` | Provision a new multisite tenant (`--path=/ --theme=...`) |
| `./gopress import:wxr <file.xml>` | Import a WordPress WXR 1.2 export and download its media (`--site=<id> --sync=false`). The WordPress site must be online |
| `./gopress export:wxr <out.xml>` | Export a site to WordPress WXR 1.2 XML |
| `./gopress search-replace <old> <new>` | Replace text in posts, terms, menus, comments, options, and site settings (`--dry-run`) |
| `./gopress cache:flush` | Flush options cache, anonymous page cache, and compiled themes |
| `./gopress health:check` | Run runtime, DB, cache, queue, and plugin health diagnostics |

Run `./gopress list` to view all GoPress and Laravel Go commands.

---

## Documentation

- [Architecture Guide](docs/architecture.md) — System design, data model, caching layers, multisite, and durable workflows
- [Plugin Authoring Guide](docs/plugins.md) — Building crash-isolated gRPC plugins with `pkg/pluginsdk`
- [Theme Authoring Guide](docs/themes.md) — Template hierarchy, child themes, and `theme.json` design tokens
- [Headless REST API v1 Reference](docs/api.md) — Endpoints, Application Passwords, partial `PATCH`, and webhooks
- [Contributing Guide](CONTRIBUTING.md) — Development setup, testing commands, and PR conventions

---

## Verification & Testing

```bash
# Backend static analysis & race-detected unit + feature tests
go vet ./...
go test -race ./...

# Frontend strict TypeScript, formatting/linting, and production build
npm run types:check
npm run check
npm run build
```

---

## License

GoPress is open-source software licensed under the [MIT License](LICENSE).