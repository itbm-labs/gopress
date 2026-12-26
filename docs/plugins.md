# GoPress Plugin Authoring Guide

A GoPress plugin is a separate program. GoPress starts it as a subprocess and communicates with it through local gRPC, with [HashiCorp `go-plugin`](https://github.com/hashicorp/go-plugin). A crash in a plugin does not stop the CMS server. GoPress records the failure, shows the page without the plugin's output, and starts the plugin again. The delay before each restart increases, to a maximum of 10 seconds.

---

## Architecture

1. **Discovery**: GoPress examines each subdirectory of `GOPRESS_PLUGINS_DIR` (default `./plugins/`) for a valid `manifest.json` file. It ignores directories whose names start with a period.
2. **Activation**: When you activate a plugin on the `/admin/plugins` page, the server starts the plugin immediately. A server restart is not necessary. Each other server process and queue worker examines the database every 15 seconds and starts the plugin too. The same applies to activation from the command line.
   - A plugin is active for each site separately. One process of the plugin serves all sites where the plugin is active. GoPress does not call the plugin for other sites, and `HostService` refuses calls about them.
3. **gRPC in two directions**, defined in [`plugin.proto`](../proto/plugin/v1/plugin.proto):
   - GoPress calls the plugin through `PluginService`: `Init`, `RenderBlocks`, `ApplyFilter`, `HandleEvent`, and `HandleHTTP`.
   - The plugin calls GoPress through `HostService`: `GetOption`, `SetOption`, `QueryPosts`, and `UpsertPost`.
4. **Permissions**: Each plugin process receives its own token. The SDK sends this token with each call to `HostService`. If the manifest does not declare the necessary permission, the call fails with `codes.PermissionDenied`.
5. **Batched rendering**: For each page, GoPress sends one `RenderBlocks` call to each plugin that owns blocks on the page. The calls run concurrently. Each call has a time limit, `GOPRESS_PLUGIN_BLOCK_TIMEOUT` (default `1500ms`). The time limit for filters is `GOPRESS_PLUGIN_FILTER_TIMEOUT` (default `1500ms`).

---

## Plugin directory structure

```text
plugins/
└── gopress.hello-banner/
    ├── manifest.json
    └── bin/
        └── hello-banner-linux-amd64    # One compiled program for each platform
```

## `manifest.json`

```json
{
    "id": "gopress.hello-banner",
    "name": "Hello Banner",
    "version": "1.0.0",
    "min_cms_version": "1.0.0",
    "author": "GoPress Team",
    "description": "Adds a banner block, a shortcode, and a content filter.",
    "executables": {
        "linux-amd64": "bin/hello-banner-linux-amd64",
        "darwin-arm64": "bin/hello-banner-darwin-arm64"
    },
    "permissions": ["options:read", "options:write", "posts:read"],
    "post_types": [
        {
            "slug": "announcement",
            "label": "Announcements",
            "public": true,
            "has_archive": true,
            "rewrite_slug": "announcements"
        }
    ],
    "hooks": {
        "blocks": ["gopress.hello/banner"],
        "shortcodes": ["hello_badge"],
        "filters": [{ "name": "post.content.render", "priority": 20 }],
        "actions": ["post.published"]
    }
}
```

| Field | Description |
| --- | --- |
| `id` | Required. The ID must not start with a period or contain a slash, a backslash, or a space. |
| `name`, `version` | Required. |
| `min_cms_version` | Optional. GoPress refuses the plugin if its own version is older. |
| `executables` | The program for each platform. The key is `<GOOS>-<GOARCH>`. The path is relative to the plugin directory and must stay in that directory. |
| `checksums` | Optional. The SHA-256 checksum of each program, with the same keys as `executables`. GoPress refuses a program that does not match. |
| `permissions` | The `HostService` permissions that the plugin needs. See the table that follows. |
| `post_types` | Custom Post Types. If `rewrite_slug` is empty, the URL starts with `slug`. |
| `hooks` | The blocks, shortcodes, filters, and events that GoPress sends to the plugin. |

### Permissions

| Permission | Allows |
| --- | --- |
| `options:read` | `GetOption`, for keys that start with `<plugin-id>:`. |
| `options:read:core` | `GetOption` for all keys. The plugin must also have `options:read`. |
| `options:write` | `SetOption`, for keys that start with `<plugin-id>:`. |
| `options:write:core` | `SetOption` for all keys. The plugin must also have `options:write`. |
| `posts:read` | `QueryPosts`. |
| `posts:write:<type>` | `UpsertPost` for one post type, for example `posts:write:announcement`. |
| `posts:write` | `UpsertPost` for all post types, except attachments. |

`GetOption` and `SetOption` do not add the `<plugin-id>:` prefix. Write the full key, for example `gopress.hello-banner:message`.

`UpsertPost` sanitises the content, makes the slug unique, and adds the metadata to the existing metadata.

### Environment variables

A plugin does not receive the environment variables of the server, because they contain secrets such as `APP_KEY` and the database password. It receives only these variables:

- Variables that programs need to operate, such as `PATH`, `TZ`, `LANG`, and the proxy and TLS certificate variables.
- Variables whose names start with `GOPRESS_PLUGIN_ENV_`. Use this prefix to give a setting to plugins. All plugins can read these variables.

- `GOPRESS_PLUGIN_DATA_DIR`, which is the directory where the plugin can keep files. `HOME` has the same value.
- `TMPDIR`, which is a directory for temporary files. GoPress deletes it when the plugin stops.

### Sandbox

On Linux, GoPress starts each plugin in a sandbox. The sandbox uses Landlock, which is a part of the Linux kernel from version 5.13. In the sandbox, a plugin can use only these files:

- Its own directory in `plugins/`, which it can only read.
- Its data directory and its temporary directory, which it can read and change.
- System files that programs need, such as libraries, TLS certificates, and the DNS configuration. It can only read them.

A plugin cannot read `.env`, the database file, the uploads, or the environment of the server. From Linux 6.12, it also cannot send signals to the server.

Set `GOPRESS_PLUGIN_SANDBOX` to select what GoPress does:

| Value | Result |
| --- | --- |
| `on` (default) | GoPress uses the sandbox if the operating system has it. If not, GoPress writes a warning to the log and starts the plugin without the sandbox. |
| `required` | GoPress starts plugins only in the sandbox. Use this value in production. |
| `off` | GoPress does not use the sandbox. |

Set `GOPRESS_PLUGIN_STORAGE_DIR` to change the location of the data directories. The default is `storage/plugins`.

> **Warning:** The sandbox does not limit network access. A plugin can connect to other computers and to services on the server. Install only plugins that you trust.

### Hooks

| Hook | Call | Payload |
| --- | --- | --- |
| `blocks` | `RenderBlocks` | The attributes of each block, as JSON. |
| `shortcodes` | `ApplyFilter`, with the hook name `shortcode.<name>` | `{"attrs": {...}, "inner": "..."}`. Return HTML. |
| `post.content.render` filter | `ApplyFilter` | The HTML of the post. Return the new HTML. |
| `search.query` filter | `ApplyFilter` | The search text. Return the new text. |
| `comment.spam_check` filter | `ApplyFilter` | The comment, as JSON. To mark it as spam, return `{"spam": true}`. |
| `post.published`, `comment.created`, `user.registered` actions | `HandleEvent` | The event, as JSON. |

---

## Write a plugin with `pkg/pluginsdk`

Embed `pluginsdk.BaseHandler`, and then implement only the methods that your plugin uses:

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

type bannerPlugin struct {
	pluginsdk.BaseHandler
}

func (bannerPlugin) RenderBlocks(_ context.Context, _ *pluginsdk.Host, req *pb.RenderBlocksRequest) (*pb.RenderBlocksResponse, error) {
	results := make(map[string]*pb.RenderedBlock, len(req.GetBlocks()))
	for _, block := range req.GetBlocks() {
		attrs := struct {
			Message string `json:"message"`
		}{Message: "Welcome to GoPress!"}
		if err := json.Unmarshal(block.GetAttributesJson(), &attrs); err != nil {
			return nil, err
		}
		results[block.GetInstanceId()] = &pb.RenderedBlock{
			Html: fmt.Sprintf(`<div class="banner">%s</div>`, html.EscapeString(attrs.Message)),
		}
	}
	return &pb.RenderBlocksResponse{Results: results}, nil
}

func main() {
	pluginsdk.Serve(bannerPlugin{})
}
```

GoPress does not sanitise the HTML that a plugin returns. Always escape text that comes from a user.

For a full example, see [`examples/plugins/hello-banner/main.go`](../examples/plugins/hello-banner/main.go). For an integration test, see [`internal/plugins/plugin_test.go`](../internal/plugins/plugin_test.go).

---

## Custom HTTP routes

An active plugin receives all requests to `/api/v1/plugins/{plugin-id}/{path...}` through `HandleHTTP`. GoPress sends the site ID, the user ID, the method, the path, the headers, and a maximum of 4 MiB of the body. It removes the `Authorization` and `Cookie` headers.

These routes are public. If a route needs a user, make sure that the user ID is not empty.

---

## Install and manage plugins

```bash
# Install from a directory or a .zip file
./gopress plugin:install ./path/to/my-plugin
./gopress plugin:install ./my-plugin.zip --force

# Activate and deactivate
./gopress plugin:activate com.example.my-plugin
./gopress plugin:deactivate com.example.my-plugin

# Show the plugins and the health of the system
./gopress plugin:list
./gopress health:check
```
