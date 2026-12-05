# Contributing to GoPress

Thank you for your interest in contributing to **GoPress**! We welcome bug reports, documentation improvements, themes, plugins, and pull requests.

## Development Environment

### Requirements

- **Go 1.27+** (or Go 1.24+ with `GOTOOLCHAIN=auto`)
- **Node.js 22+** and `npm`
- **Protocol Buffers (`protoc`)** with `protoc-gen-go` and `protoc-gen-go-grpc` (only needed if modifying `proto/plugin/v1/plugin.proto`)

### Initial Setup

```bash
git clone https://github.com/itbm-labs/gopress.git
cd gopress
cp .env.example .env
go run . key:generate
go run . migrate
go run . db:seed
npm install
```

## Project Layout

- `bootstrap/app.go` — Application wiring (routes, middleware, drivers, migrations, jobs, workflows, services)
- `models/` — Plain Go models, WordPress RBAC capability matrix, and `auth.Ability` policies
- `internal/` — Domain engines (`blocks`, `multisite`, `options`, `permalinks`, `plugins`, `seo`, `themes`, `wxr`)
- `handlers/` — HTTP controllers (`public`, `admin`, `api`, `sessions`, `registrations`)
- `actions/`, `jobs/`, `workflows/`, `events/`, `listeners/`, `mails/` — Domain actions & async lifecycles
- `commands/` — Compiled WP-CLI-equivalent console commands and scheduler
- `pkg/pluginsdk/` — Public Go SDK for third-party out-of-process gRPC plugins
- `resources/js/` — Inertia.js v3 + React 19 + TypeScript + Tailwind CSS v4 admin panel and Block Editor
- `themes/` — Installable filesystem themes (`starter-folio`, `starter-folio-dark`)
- `tests/` — Feature, API, workflow, job, multisite, and CLI tests

## Coding Guidelines

1. **Idiomatic Go & Laravel Go**:
   - Use `date.Now(ctx)` instead of `time.Now()` inside application logic so tests can travel/freeze time deterministically.
   - Validate all incoming payloads with typed structs (`r.Validate[T]()`, `r.QueryInto(&q)`, `validation.Sometimes[T]` for `PATCH`).
   - Enforce capabilities explicitly via `auth.Authorize(r, ...)` on every privileged action.
   - Keep migrations portable across PostgreSQL, MySQL/MariaDB, and SQLite (for example, avoid default values on `TEXT`/`LONGTEXT` columns).
2. **TypeScript & React**:
   - Keep strict TypeScript (`npm run types:check`) and `vp check` (lint + formatting with zero warnings) green.
   - Match Inertia prop interfaces in `resources/js/types/cms.ts` to the JSON tags on Go models.
3. **Protobuf Contract**:
   - If you edit `proto/plugin/v1/plugin.proto`, regenerate stubs with:
     ```bash
     protoc -I proto \
       --go_out=gen --go_opt=paths=source_relative \
       --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
       proto/plugin/v1/plugin.proto
     ```

## Verification Before Opening a Pull Request

Run the full verification suite locally:

```bash
gofmt -w .
go vet ./...
go test -race ./...
npm run types:check
npm run check
npm run build
```

## Commit Messages

GoPress uses [Conventional Commits](https://www.conventionalcommits.org/):

- `feat(scope): add ...`
- `fix(scope): resolve ...`
- `docs: update ...`
- `test: add coverage for ...`
- `refactor(scope): simplify ...`
- `chore: ...`

Keep commits focused, atomic, and well-tested.
