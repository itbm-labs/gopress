# GoPress Plugin Authoring Guide

GoPress plugins run as **crash-isolated out-of-process binaries** over local gRPC using [HashiCorp `go-plugin`](https://github.com/hashicorp/go-plugin). A panic, memory leak, or fatal crash inside a plugin **cannot crash the GoPress CMS server** — the plugin manager logs the failure, falls back gracefully on the affected block or hook, and restarts the subprocess with exponential backoff.

---

## Architecture

1. **Discovery**: GoPress scans `GOPRESS_PLUGINS_DIR` (default `./plugins/`) for subdirectories containing a valid `manifest.json`.
2. **Hot Activation**: Activating a plugin from `/admin/plugins` or `./gopress plugin:activate <id>` spawns the plugin binary immediately — **zero server restart required**.
3. **Bidirectional gRPC (`GRPCBroker`)**:
   - Core → Plugin: [`PluginService`](../proto/plugin/v1/plugin.proto) (`Handshake`, `RenderBlocks`, `ApplyFilter`, `RenderShortcode`, `HandleEvent`, `HandleHTTP`, `Shutdown`).
   - Plugin → Core: [`HostService`](../proto/plugin/v1/plugin.proto) (`GetPost`, `QueryPosts`, `GetOption`, `SetOption`, `CreatePost`, `UpdatePostMeta`, `Log`).
4. **Least-Privilege Security**:
   - Every plugin subprocess receives a unique ephemeral Bearer token over gRPC metadata (`x-gopress-plugin-token`).
   - `HostService`'s unary interceptor rejects any RPC lacking the required permission declared in `manifest.json` with `codes.PermissionDenied`.
   - `GetOption` / `SetOption` automatically namespace keys under `<plugin-id>:` so plugins cannot read or overwrite core or sibling plugin options.
5. **Concurrent Batched Rendering**:
   - `plugins.Dispatcher.RenderPageBlocks` groups all dynamic blocks on a page by owning plugin and dispatches one batched `RenderBlocks` RPC per plugin concurrently via `errgroup.Group` with strict per-call deadlines (`GOPRESS_PLUGIN_BLOCK_TIMEOUT`, default `1500ms`).

---

## Plugin Directory Structure

```text
plugins/
└── com.example.my-plugin/
    ├── manifest.json
    └── my-plugin          # Compiled executable binary
```

### `manifest.json` Schema

```json
{
  "id": "com.gopress.hello-banner",
  "name": "Hello Banner",
  "version": "1.0.0",
  "author": "GoPress Contributors",
  "description": "Adds a dynamic announcement banner block, [hello_banner] shortcode, content filter, and REST ping endpoint.",
  "entrypoint": "hello-banner",
  "permissions": [
    "posts:read",
    "options:read",
    "options:write"
  ],
  "hooks": {
    "blocks": ["gopress/hello-banner"],
    "shortcodes": ["hello_banner"],
    "filters": ["the_content"],
    "actions": ["post.published"]
  },
  "post_types": [
    {
      "slug": "announcement",
      "label": "Announcements",
      "rewrite_slug": "announcements"
    }
  ],
  "capabilities": [
    "manage_announcements"
  ]
}
```

### Available Permissions

| Permission | Allows |
| --- | --- |
| `posts:read` | `Host.GetPost`, `Host.QueryPosts` |
| `posts:write` | `Host.CreatePost`, `Host.UpdatePostMeta` |
| `options:read` | `Host.GetOption` (scoped to `<plugin-id>:`) |
| `options:write` | `Host.SetOption` (scoped to `<plugin-id>:`) |
| `logs:write` | `Host.Log` |

---

## Authoring a Plugin with `pkg/pluginsdk`

Import `github.com/itbm-labs/gopress/pkg/pluginsdk` and embed `pluginsdk.BaseHandler` so you only implement the hooks your plugin uses:

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/pkg/pluginsdk"
)

type BannerPlugin struct {
	pluginsdk.BaseHandler
	host *pluginsdk.Host
}

func (p *BannerPlugin) OnInit(ctx context.Context, host *pluginsdk.Host, _ *pb.HandshakeRequest) error {
	p.host = host
	return nil
}

func (p *BannerPlugin) RenderBlocks(
	ctx context.Context,
	reqCtx *pb.RequestContext,
	blocks []*pb.BlockRenderInput,
) ([]*pb.BlockRenderOutput, error) {
	out := make([]*pb.BlockRenderOutput, 0, len(blocks))
	for _, blk := range blocks {
		var attrs struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(blk.GetAttributesJson(), &attrs)
		if attrs.Message == "" {
			attrs.Message = "Welcome to GoPress!"
		}
		out = append(out, &pb.BlockRenderOutput{
			InstanceId: blk.GetInstanceId(),
			Html:       fmt.Sprintf(`<div class="gp-banner">%s</div>`, html.EscapeString(attrs.Message)),
		})
	}
	return out, nil
}

func (p *BannerPlugin) RenderShortcode(
	ctx context.Context,
	req *pb.ShortcodeRequest,
) (*pb.ShortcodeResponse, error) {
	text := req.GetAttributes()["text"]
	if text == "" {
		text = "Hello from gRPC!"
	}
	return &pb.ShortcodeResponse{
		Html: fmt.Sprintf(`<span class="gp-badge">%s</span>`, html.EscapeString(text)),
	}, nil
}

func main() {
	pluginsdk.Serve(&BannerPlugin{})
}
```

See the full runnable reference plugin in [`examples/plugins/hello-banner/main.go`](../examples/plugins/hello-banner/main.go) and the end-to-end integration test in [`internal/plugins/plugin_test.go`](../internal/plugins/plugin_test.go).

---

## Custom Plugin HTTP Routes

Any active plugin can serve custom HTTP endpoints under `/api/v1/plugins/{plugin-id}/{path...}`. GoPress strips sensitive `Authorization` and `Cookie` headers before forwarding the request via `HandleHTTP`, passing the resolved `site_id`, `user_id`, method, path, headers, and body.

---

## Installing & Managing Plugins

```bash
# Install from a directory or .zip bundle (validated for manifest.json & ZipSlip safety)
./gopress plugin:install ./path/to/my-plugin
./gopress plugin:install ./my-plugin.zip --force

# Activate / Deactivate
./gopress plugin:activate com.example.my-plugin
./gopress plugin:deactivate com.example.my-plugin

# Inspect active processes, RPC counts, error rates, and latency
./gopress plugin:list
./gopress health:check
```
