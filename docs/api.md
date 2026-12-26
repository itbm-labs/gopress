# GoPress Headless REST API v1 Reference

GoPress exposes a first-class JSON REST API mounted at `/api/v1`, scoped automatically to the resolved multisite tenant (`Host` + `Path`) and protected by rate limiting (`120 req/min` default).

---

## Authentication (Application Passwords)

Public read endpoints require no credentials and return only published content. The author of a post appears as a public profile, and comments do not include the email address, IP address, or browser of the commenter.

Write endpoints and private queries authenticate using **Application Passwords** minted in **Admin → Users & Tokens** (`POST /admin/users/tokens`). Only the SHA-256 hash is stored in the database; pass the plaintext token (`gp_...`) as a standard Bearer header:

```bash
curl -H "Authorization: Bearer gp_your_token_here" \
     http://127.0.0.1:8000/api/v1/users/me
```

### Scopes

An Application Password has full access or limited access. Full access (`*`) lets the password do everything that its owner can do. Limited access lets the password do only what its scopes allow. A scope never gives access that the owner does not have.

| Scope | Allows |
| --- | --- |
| `posts:read` | Read posts and pages that are not published |
| `posts:write` | Create, change, publish, and delete posts and pages. Includes `posts:read` |
| `terms:write` | Create and delete terms |
| `media:write` | Upload and delete media. To change media with `PATCH /api/v1/posts/{id}`, or delete it with `DELETE /api/v1/posts/{id}`, the password also needs `posts:write` |
| `comments:write` | Create, moderate, and delete comments |
| `users:read` | Read the list of users |
| `settings:read` | Read the site settings |
| `settings:write` | Change the site settings. Includes `settings:read` |
| `plugins:use` | Tell a plugin route who the caller is |

- If a management endpoint needs a scope that the password does not have, GoPress replies with `403`.
- Public endpoints ignore a password that does not have the necessary scope. You get the same reply as an anonymous caller.
- `GET /api/v1/users/me` accepts all valid passwords. The reply shows the `scopes` of the password.
- You cannot change the scopes of a password. Make a new password, and then revoke the old one.
- A password that has no scopes, or only unknown scopes, can read only public content and `users/me`.

Every write endpoint enforces the authenticated user's exact WordPress RBAC capability matrix (for example, Contributors cannot publish directly; Subscribers cannot create posts or manage settings). The role is the role of the user on the site that receives the request. A user without a role on that site has no write access to it.

---

## Public Read Endpoints

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/version` | GoPress & Laravel Go version metadata |
| `GET` | `/api/v1/site` | Active site settings and active `theme.json` metadata |
| `GET` | `/api/v1/posts` | Paginated posts (`?type=post&per_page=20&author_id=...`; with the scope `posts:read`, `&status=draft` returns your own drafts, or all drafts if you have `edit_others_posts`) |
| `GET` | `/api/v1/posts/{id}` | Single post with `author`, `terms`, and `featured_media` |
| `GET` | `/api/v1/pages` | Published pages ordered by `menu_order`, `id` |
| `GET` | `/api/v1/types` | Registered core + plugin Custom Post Types |
| `GET` | `/api/v1/taxonomies` | Registered taxonomies |
| `GET` | `/api/v1/terms` | Terms list (optional `?taxonomy=category`) |
| `GET` | `/api/v1/media` | Paginated media attachments |
| `GET` | `/api/v1/comments` | Approved comments (optional `?post_id=...`) |
| `GET` | `/api/v1/menus` | Navigation menus by location |
| `GET` | `/api/v1/search?q=...` | Full-text search across published content |
| `ANY` | `/api/v1/plugins/{plugin}/{path...}` | Proxies custom routes to active out-of-process gRPC plugins. The plugin gets your user ID only if the password has the scope `plugins:use` |

---

## Authenticated Management Endpoints

| Method | Path | Capability | Scope | Description |
| --- | --- | --- | --- | --- |
| `POST` | `/api/v1/posts` | `edit_posts` | `posts:write` | Create a post, page, or CPT with `content_blocks`. The status `future` needs a `published_at` date |
| `PATCH` | `/api/v1/posts/{id}` | `UpdatePost` | `posts:write` | Partial update (`validation.Sometimes[T]` preserves omitted fields) |
| `DELETE` | `/api/v1/posts/{id}` | `DeletePost` | `posts:write` | Move an entry to the trash. If it is already in the trash, delete it permanently |
| `POST` | `/api/v1/terms` | `manage_categories` | `terms:write` | Create a taxonomy term |
| `DELETE` | `/api/v1/terms/{id}` | `manage_categories` | `terms:write` | Delete a taxonomy term |
| `POST` | `/api/v1/media` | `upload_files` | `media:write` | Multipart upload of an image, audio, video, or document file. A job then makes the thumbnails. HTML and SVG files are not allowed |
| `DELETE` | `/api/v1/media/{id}` | `upload_files` | `media:write` | Delete attachment and stored file |
| `POST` | `/api/v1/comments` | Authenticated | `comments:write` | Create a comment on a published post that accepts comments |
| `PATCH` | `/api/v1/comments/{id}` | `moderate_comments` | `comments:write` | Moderate comment status |
| `DELETE` | `/api/v1/comments/{id}` | `moderate_comments` | `comments:write` | Delete comment |
| `GET` | `/api/v1/users/me` | Authenticated | Any | Current user profile & effective capabilities |
| `GET` | `/api/v1/users` | `edit_users` | `users:read` | List users |
| `GET` | `/api/v1/settings` | `manage_options` | `settings:read` | Read site settings |
| `PATCH` | `/api/v1/settings` | `manage_options` | `settings:write` | Update site settings |

---

## Example: Create & Partially Patch a Post

```bash
# 1. Create a post with Gutenberg-compatible Block AST
curl -X POST http://127.0.0.1:8000/api/v1/posts \
  -H "Authorization: Bearer gp_your_token_here" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Shipping GoPress Headlessly",
    "excerpt": "How to power Astro or Next.js from GoPress.",
    "status": "publish",
    "content_blocks": [
      {
        "instance_id": "blk_1",
        "block_type": "core/paragraph",
        "attributes": { "content": "Hello from /api/v1!" }
      }
    ]
  }'

# 2. Partial PATCH — updates ONLY the title; excerpt and content_blocks stay intact
curl -X PATCH http://127.0.0.1:8000/api/v1/posts/4 \
  -H "Authorization: Bearer gp_your_token_here" \
  -H "Content-Type: application/json" \
  -d '{ "title": "Shipping GoPress Headlessly (Updated)" }'
```

---

## Outgoing Webhooks (HMAC-SHA256)

Configure webhooks in **Admin → Settings → Webhooks**. When subscribed events (such as `post.published` or `comment.created`) fire, `jobs.DeliverWebhook` sends an asynchronous HTTP `POST` with:

- `X-GoPress-Event`: Event name (e.g. `post.published`)
- `X-GoPress-Signature-256`: `sha256=<hex>` HMAC signature computed with your webhook secret over the raw JSON request body. GoPress sends it only if the webhook has a secret

Reply with a `2xx` status. For all other replies, GoPress tries again after 10 seconds, 1 minute, 10 minutes, and 1 hour. Then it stops.

A webhook can call only public addresses. To permit an address on your internal network, add it to `GOPRESS_OUTBOUND_ALLOWED_NETWORKS`, for example `10.0.5.0/24,192.168.1.20`. GoPress does not use a proxy for webhooks.
