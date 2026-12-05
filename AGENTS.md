# GoPress Development Guide

GoPress is a full-featured, WordPress-compatible CMS built on **Laravel Go** (`go.laravel.com`) with Inertia v3 + React + TypeScript + Tailwind CSS v4 and crash-isolated out-of-process gRPC plugins via HashiCorp `go-plugin`.

## Architecture Overview

- `bootstrap/app.go` — Wires routes, middleware, Postgres/MySQL/SQLite drivers, migrations, seeders, CLI commands, scheduler, listeners, jobs, workflows, and singleton services.
- `models/` — Plain Go models, WordPress RBAC capability matrix, and `auth.Ability` policies.
- `internal/blocks/` — Gutenberg-style Block AST, core block renderer, HTML sanitizer, and shortcode filter.
- `internal/themes/` — WordPress Template Hierarchy resolver, child-theme inheritance, and `theme.json` design token loader.
- `internal/plugins/` — Out-of-process `go-plugin` manager, `HostService` with token auth & permission interceptor, and concurrent batched `Dispatcher`.
- `internal/multisite/` — Host/path tenant resolver injecting `models.Site` into `context.Context`.
- `internal/permalinks/` — WordPress permalink matcher, URL builder, and 301 canonical redirects.
- `internal/options/` — Autoloaded `wp_options` cache, transients, and anonymous page caching.
- `internal/seo/` — SEO meta, JSON-LD schemas, RSS/Atom feeds, and chunked XML sitemaps.
- `internal/wxr/` — Streaming WordPress WXR 1.2 importer and exporter.
- `proto/plugin/v1/` & `gen/plugin/v1/` — Batched gRPC contract between GoPress core and plugin binaries.
- `pkg/pluginsdk/` — Public Go SDK for authoring GoPress gRPC plugins.
- `handlers/` — Public storefront, auth, admin Inertia controllers, network admin, and `/api/v1` REST handlers.
- `workflows/`, `jobs/`, `events/`, `listeners/`, `mails/`, `actions/` — Async editorial and CMS lifecycles.
- `commands/` — Compiled WP-CLI-equivalent console commands and scheduled tasks.
- `resources/js/` — Inertia v3 + React admin dashboard and visual Block Editor.

## Verification Commands

- Go tests: `go test -race ./...`
- Go vet: `go vet ./...`
- Go format: `gofmt -w .`
- Regenerate gRPC protobufs: `protoc -I proto --go_out=gen --go_opt=paths=source_relative --go-grpc_out=gen --go-grpc_opt=paths=source_relative proto/plugin/v1/plugin.proto`
- Frontend typecheck: `npm run types:check`
- Frontend lint/format: `npm run check`
- Frontend build: `npm run build`
