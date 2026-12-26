# GoPress Architecture

GoPress is engineered as a **single compiled Go binary** built on **Laravel Go** (`go.laravel.com`), combining WordPress's familiar publishing model with modern cloud-native concurrency, strong typing, and process-level plugin fault isolation.

---

## High-Level System Overview

```text
                        ┌───────────────────────────────────────┐
                        │           HTTP / WebSockets           │
                        │  Public Storefront │ /admin │ /api/v1 │
                        └───────────────────┬───────────────────┘
                                            │
                       ┌────────────────────▼────────────────────┐
                       │      multisite.ResolveMiddleware        │
                       │  Resolves Host + Path -> models.Site    │
                       └────────────────────┬────────────────────┘
                                            │
         ┌──────────────────────────────────┼──────────────────────────────────┐
         ▼                                  ▼                                  ▼
┌─────────────────┐               ┌──────────────────┐               ┌──────────────────┐
│  Theme Engine   │               │  Inertia v3 UI   │               │  Headless REST   │
│  Template Hier. │               │  React 19 Admin  │               │  Bearer Auth API │
│  + Child Themes │               │  + Block Editor  │               │  + Webhooks      │
└────────┬────────┘               └────────┬─────────┘               └────────┬─────────┘
         │                                 │                                  │
         └─────────────────────────────────┼──────────────────────────────────┘
                                           ▼
                    ┌──────────────────────────────────────────────┐
                    │         Core Engines & Domain Layer          │
                    │  blocks · permalinks · options · seo · wxr   │
                    │  actions · jobs · durable workflows · mails  │
                    └──────────────────────┬───────────────────────┘
                                           │
               ┌───────────────────────────┼───────────────────────────┐
               ▼                           ▼                           ▼
     ┌───────────────────┐       ┌───────────────────┐       ┌────────────────────┐
     │ SQL (PG/MySQL/SQL)│       │  Cache & Storage  │       │ gRPC Plugin Runtime│
     │  JSONB Block AST  │       │  Page/Option/Disk │       │ HashiCorp go-plugin│
     └───────────────────┘       └───────────────────┘       └────────────────────┘
```

---

## Core Subsystems

### 1. Content Storage & Dual-Tier Block Rendering (`models/post.go`, `internal/blocks/`)

Every post, page, attachment, synced pattern (`wp_block`), and plugin Custom Post Type lives in the unified `posts` table:

- **`content_blocks` (JSONB)**: Canonical Gutenberg-compatible Block AST (`[]models.BlockNode`), preserving structured attributes, nested `inner_blocks`, and per-block locks.
- **`content_html` (LONGTEXT)**: Pre-rendered HTML generated at save time for zero-cost static reads.
  - Core blocks (`core/paragraph`, `core/heading`, `core/quote`, `core/code`, `core/list`, `core/image`, `core/gallery`, `core/cover`, `core/table`, `core/columns`, `core/group`, `core/button`, `core/separator`, `core/spacer`, `core/embed`, `core/html`, `core/shortcode`) render directly in Go and are sanitized with `bluemonday` for non-administrators.
  - Dynamic plugin blocks emit deterministic placeholder markers (`<!-- gopress:block:<instance_id>:<block_type> -->`) inside `content_html`. At request time, GoPress collects all dynamic placeholders on the page and hydrates them in **one concurrent batched gRPC pass** via `plugins.Dispatcher.RenderPageBlocks`.

### 2. Multisite Tenant Isolation (`internal/multisite/`)

`multisite.ResolveMiddleware` resolves the active `models.Site` from the request's `Host` and longest matching subdirectory `Path` (falling back to the primary site) and injects it into `context.Context` alongside structured `site_id` log metadata.

Every site-scoped subsystem isolates by `site_id`:
- Database queries filter by `site_id`
- Media uploads store under `sites/{site_id}/uploads/...`
- Autoloaded options, transients, and anonymous page caches namespace keys by `site:{site_id}:...`
- Super Admins provision and archive tenants from `/network/admin` or via `./gopress site:create`

### 3. Caching Architecture (`internal/options/`)

- **Autoloaded Options**: `wp_options` rows with `autoload = true` are loaded in a single query and cached per site.
- **Transients**: Expiring site-scoped key/value entries (`options.SetTransient`, `options.GetTransient`).
- **Generational Anonymous Page Cache**: Full-page HTML cache for unauthenticated visitors with O(1) site-wide invalidation via an atomic generation counter (`cache.IncrementOrAdd`) bumped whenever posts, comments, menus, themes, plugins, or settings change.

### 4. Permalinks & Canonical Redirects (`internal/permalinks/`)

Supports WordPress permalink structures (`/%postname%/`, `/%year%/%monthnum%/%day%/%postname%/`, `/%year%/%monthnum%/%postname%/`, `/archives/%post_id%`, `plain`, and CPT rewrite bases). When a post's slug changes, `actions.RecordSlugHistory` appends the previous slug to `post.meta["_old_slugs"]`, enabling automatic `301 Moved Permanently` redirects. Plain `?p=<id>` requests also `301` redirect to the canonical pretty URL when pretty permalinks are enabled.

### Roles, Storage, and Outgoing Requests

- **Roles**: A user has one role on each site, in the `site_users` table. A user without a row there has no access to the site. Only the `super_admin` role is in the `users` table, and it applies to all sites. `models.CurrentUser` and all abilities use the role on the current site.
- **Members**: When an administrator removes a user, the user loses access to that site only. GoPress deletes the account when the user has no other site.
- **Storage quota**: `media.Add` refuses a file that does not fit in the quota of the site. The quota includes the resized copies of images. A Super Admin can change the quota in **Network Admin**.
- **Metadata**: `internal/imagemeta` removes EXIF, XMP, and IPTC metadata from JPEG, PNG, WebP, HEIC, and AVIF files, and user data from MP4 and QuickTime files, before GoPress stores them. It keeps the color profile and the orientation. It does not change files that were in the library before.
- **Outgoing requests**: `internal/outbound` connects only to public addresses. Webhooks and media imports use it.

### 5. Durable Workflows & Async Jobs (`workflows/`, `jobs/`)

Powered by Laravel Go's durable workflow engine and queue workers:

- **`PublishScheduledPost`**: Persists a durable `SleepUntil(PublishAt)` across restarts and deploys, then verifies the post is still `future` before publishing, dispatching `PostPublished`, and purging caches.
- **`EditorialApproval`**: Suspends on a typed `workflow.Token[ApprovalDecision]` (`WaitWithin`) until an Editor or Admin approves (publishes) or rejects (returns to draft) from the Block Editor.
- **`GDPRPrivacyWorkflow`**: Builds a personal-data ZIP archive on local storage and emails a signed download link that is valid for 7 days (`export`), or anonymizes user comments to `Anonymous` / `erased@anonymous.invalid` (`erase`).
- **`ProcessMediaAttachment`**: Extracts a dominant hex color and generates responsive `thumbnail`, `medium`, and `large` variants, turned upright, using `golang.org/x/image/draw.CatmullRom`.
- **`DispatchPluginEvent`**: Sends CMS events to active gRPC plugins, and queues a `DeliverWebhook` job for each webhook.
- **`DeliverWebhook`**: Sends one HMAC-SHA256 signed event to one webhook. If the receiver does not reply with a success status, GoPress tries again, to a maximum of 5 attempts.
- **`PublishDuePosts`**: Runs each minute. It publishes scheduled posts that have no workflow, such as imported posts.
- **`PurgePrivacyExports`**: Scheduled daily at 03:15 UTC to delete personal data archives that are older than 7 days.
- **`PurgeTrashedPosts`**: Scheduled daily at 03:00 UTC (`commands/schedule.go`) to permanently delete trashed posts older than 30 days.

### 6. Real-Time Collaboration (`events/`, `routes/channels.go`)

`events.PostLockUpdated` broadcasts on `broadcast.Presence("post.{id}")` via Laravel Reverb, wired to `inertia.Lazy(...).Live(...)` in the Block Editor so editors immediately see when another user opens or takes over a post lock.
