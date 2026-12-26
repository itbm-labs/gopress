package plugins_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/internal/plugins"
)

type memoryHostBackend struct {
	mu      sync.RWMutex
	options map[string][]byte
	posts   []*pb.PostSummary
}

func newMemoryHostBackend() *memoryHostBackend {
	return &memoryHostBackend{
		options: map[string][]byte{
			"1:gopress.hello-banner:message": []byte(`"Dynamic Host Option Banner"`),
		},
		posts: []*pb.PostSummary{
			{Id: "101", Slug: "hello-gopress", Title: "Hello, GoPress!"},
		},
	}
}

func (b *memoryHostBackend) GetOption(_ context.Context, siteID int64, key string) ([]byte, bool, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	v, ok := b.options[string(rune('0'+siteID))+":"+key]
	return v, ok, nil
}

func (b *memoryHostBackend) SetOption(_ context.Context, siteID int64, key string, val []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.options[string(rune('0'+siteID))+":"+key] = append([]byte(nil), val...)
	return nil
}

func (b *memoryHostBackend) QueryPosts(_ context.Context, _ int64, _, _ string, _, _ int) ([]*pb.PostSummary, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.posts, nil
}

func (b *memoryHostBackend) PostType(context.Context, int64, int64) (string, error) {
	return "page", nil
}

func (b *memoryHostBackend) UpsertPost(_ context.Context, _ *pb.UpsertPostRequest) (string, error) {
	return "999", nil
}

// failingPluginClient simulates a crashed/timed-out gRPC plugin to verify crash isolation.
type failingPluginClient struct {
	pb.PluginServiceClient
}

func (failingPluginClient) RenderBlocks(context.Context, *pb.RenderBlocksRequest, ...grpc.CallOption) (*pb.RenderBlocksResponse, error) {
	return nil, errors.New("simulated plugin crash: EOF")
}

func TestOutOfProcessGRPCPluginEndToEnd(t *testing.T) {
	tmpPlugins := t.TempDir()
	pluginDir := filepath.Join(tmpPlugins, "gopress.hello-banner")
	binDir := filepath.Join(pluginDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}

	platform := runtime.GOOS + "-" + runtime.GOARCH
	binName := "hello-banner-" + platform
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binOut := filepath.Join(binDir, binName)

	// Compile the real example plugin binary.
	repoRoot := filepath.Join("..", "..")
	cmd := exec.Command("go", "build", "-o", binOut, "./examples/plugins/hello-banner")
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile example plugin: %v\n%s", err, string(out))
	}

	manifestBytes, err := os.ReadFile(filepath.Join(repoRoot, "examples", "plugins", "hello-banner", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	backend := newMemoryHostBackend()
	hostSrv := plugins.NewHostServer(context.Background(), backend)
	disp := plugins.NewDispatcher(nil, 2*time.Second, 2*time.Second)
	mgr := plugins.NewManager(tmpPlugins, t.TempDir(), plugins.SandboxOn, nil, disp, hostSrv)
	defer mgr.Shutdown()

	manifests, err := mgr.Discover()
	if err != nil || len(manifests) != 1 || manifests[0].ID != "gopress.hello-banner" {
		t.Fatalf("discover failed: err=%v manifests=%+v", err, manifests)
	}

	ctx := context.Background()
	if _, err := mgr.Activate(ctx, "gopress.hello-banner"); err != nil {
		t.Fatalf("activate plugin: %v", err)
	}
	if !mgr.IsRunning("gopress.hello-banner") {
		t.Fatal("expected plugin subprocess to be running")
	}

	// Register a second broken mock plugin to prove crash isolation during concurrent batch render.
	disp.Register(&plugins.LoadedPlugin{
		ID: "broken.plugin",
		Manifest: &plugins.Manifest{
			ID:    "broken.plugin",
			Name:  "Broken Plugin",
			Hooks: plugins.HooksDef{Blocks: []string{"broken/widget"}},
		},
		Client: failingPluginClient{},
	})

	reqCtx := &pb.RequestContext{SiteId: "1", Locale: "en", CurrentPath: "/hello-gopress/"}

	// 1. Batched concurrent RenderPageBlocks (2 blocks for healthy plugin + 1 block for failing plugin).
	rendered := disp.RenderPageBlocks(ctx, reqCtx, []*pb.BlockInput{
		{InstanceId: "b1", BlockType: "gopress.hello/banner", AttributesJson: []byte(`{}`)},
		{InstanceId: "b2", BlockType: "gopress.hello/banner", AttributesJson: []byte(`{"message":"Custom Promo","tone":"success"}`)},
		{InstanceId: "b3", BlockType: "broken/widget", AttributesJson: []byte(`{}`)},
	})

	if !strings.Contains(rendered["b1"].GetHtml(), "Dynamic Host Option Banner") {
		t.Fatalf("expected HostService.GetOption value in b1, got: %s", rendered["b1"].GetHtml())
	}
	if !strings.Contains(rendered["b2"].GetHtml(), "Custom Promo") {
		t.Fatalf("expected custom message in b2, got: %s", rendered["b2"].GetHtml())
	}
	if !strings.Contains(rendered["b3"].GetHtml(), "<!-- block broken/widget unavailable -->") {
		t.Fatalf("expected graceful placeholder for crashed plugin, got: %s", rendered["b3"].GetHtml())
	}

	// 2. Sequential filter pipeline.
	filtered := disp.ApplyFilterChain(ctx, reqCtx, "post.content.render", []byte("<p>Hello</p>"))
	if !strings.Contains(string(filtered), "filtered by gopress.hello-banner") {
		t.Fatalf("unexpected filter output: %s", string(filtered))
	}

	// 3. Plugin shortcode delegation.
	scOut, ok := disp.HandleShortcode(ctx, reqCtx, "hello_badge", map[string]string{"label": "v1.0"}, "")
	if !ok || !strings.Contains(scOut, `<span class="gp-hello-badge">v1.0</span>`) {
		t.Fatalf("unexpected shortcode output: ok=%v out=%q", ok, scOut)
	}

	// 4. Async event handling calling HostService.SetOption with namespaced key.
	if err := disp.DispatchEvent(ctx, "1", "post.published", []byte(`{"post_id":101}`)); err != nil {
		t.Fatalf("dispatch event: %v", err)
	}
	val, found, _ := backend.GetOption(ctx, 1, "gopress.hello-banner:last_published_event")
	if !found || !strings.Contains(string(val), "101") {
		t.Fatalf("expected event handler to persist namespaced option, found=%v val=%q", found, string(val))
	}

	// 5. Custom HTTP delegation + HostService.QueryPosts.
	httpResp, foundPlugin, err := disp.HandleHTTP(ctx, "gopress.hello-banner", &pb.PluginHTTPRequest{
		Context: reqCtx,
		Method:  "GET",
		Path:    "/ping",
	})
	if err != nil || !foundPlugin || httpResp.GetStatusCode() != 200 {
		t.Fatalf("plugin http /ping failed: found=%v err=%v resp=%+v", foundPlugin, err, httpResp)
	}
	var pingBody map[string]any
	_ = json.Unmarshal(httpResp.GetBody(), &pingBody)
	if pingBody["published_count"] != float64(1) {
		t.Fatalf("expected published_count=1 from QueryPosts callback, got %+v", pingBody)
	}

	// 6. Security guardrails: un-namespaced SetOption and unauthorized UpsertPost must be denied.
	deniedOpt, _, err := disp.HandleHTTP(ctx, "gopress.hello-banner", &pb.PluginHTTPRequest{
		Context: reqCtx,
		Method:  "POST",
		Path:    "/test-denied-option",
	})
	if err != nil || deniedOpt.GetStatusCode() != 403 || !strings.Contains(string(deniedOpt.GetBody()), "PermissionDenied") {
		t.Fatalf("expected 403 PermissionDenied for core option write, got status=%d body=%s err=%v", deniedOpt.GetStatusCode(), string(deniedOpt.GetBody()), err)
	}

	deniedUpsert, _, err := disp.HandleHTTP(ctx, "gopress.hello-banner", &pb.PluginHTTPRequest{
		Context: reqCtx,
		Method:  "POST",
		Path:    "/test-denied-upsert",
	})
	if err != nil || deniedUpsert.GetStatusCode() != 403 || !strings.Contains(string(deniedUpsert.GetBody()), "PermissionDenied") {
		t.Fatalf("expected 403 PermissionDenied for unauthorized UpsertPost, got status=%d body=%s err=%v", deniedUpsert.GetStatusCode(), string(deniedUpsert.GetBody()), err)
	}

	// 7. Health metrics and clean runtime deactivation.
	health := mgr.Health()
	if len(health) != 1 || !health[0].Running || health[0].RPCCount < 5 {
		t.Fatalf("unexpected plugin health metrics: %+v", health)
	}
	mgr.Deactivate("gopress.hello-banner")
	if mgr.IsRunning("gopress.hello-banner") {
		t.Fatal("expected plugin subprocess to stop after Deactivate")
	}

	// 8. Sync starts what the database lists, only for the sites in the list.
	if err := mgr.Sync(ctx, map[string][]int64{"gopress.hello-banner": {2}}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !mgr.IsRunning("gopress.hello-banner") {
		t.Fatal("Sync did not start an active plugin")
	}
	ping := func(siteID string) bool {
		_, found, _ := disp.HandleHTTP(ctx, "gopress.hello-banner", &pb.PluginHTTPRequest{
			Context: &pb.RequestContext{SiteId: siteID}, Method: "GET", Path: "/ping",
		})
		return found
	}
	if ping("1") || !ping("2") {
		t.Fatalf("plugin answers on site 1 = %v, on site 2 = %v; want only site 2", ping("1"), ping("2"))
	}
	missing := map[string][]int64{"gopress.missing": {1}}
	if err := mgr.Sync(ctx, missing); err == nil {
		t.Fatal("Sync did not report a plugin that is not installed")
	}
	if mgr.IsRunning("gopress.hello-banner") {
		t.Fatal("Sync did not stop a plugin that is no longer active")
	}
	if err := mgr.Sync(ctx, missing); err != nil {
		t.Fatalf("Sync tried a failed plugin again immediately: %v", err)
	}
}

func TestUnregisterRemovesPostTypes(t *testing.T) {
	disp := plugins.NewDispatcher(nil, 0, 0)
	disp.Register(&plugins.LoadedPlugin{ID: "shop", Manifest: &plugins.Manifest{
		ID:        "shop",
		PostTypes: []plugins.PostTypeDef{{Slug: "product", RewriteSlug: "store"}, {Slug: "brand"}},
	}})
	if disp.RewriteSlug("product") != "store" || disp.RewriteSlug("brand") != "brand" {
		t.Fatalf("rewrite slugs = %q, %q", disp.RewriteSlug("product"), disp.RewriteSlug("brand"))
	}
	disp.Unregister("shop")
	if types, bases := disp.PostTypes(1), disp.CPTRewriteBases(1); len(types) != 0 || len(bases) != 0 {
		t.Fatalf("post types outlive their plugin: %v %v", types, bases)
	}
}

func TestUpsertPostChecksTheStoredPostType(t *testing.T) {
	srv := plugins.NewHostServer(context.Background(), newMemoryHostBackend())
	srv.RegisterPlugin("shop", "secret", map[string]bool{"posts:write:product": true})
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(plugins.TokenMetadataKey, "secret"))
	upsert := func(req *pb.UpsertPostRequest) error {
		_, err := srv.UnaryAuthInterceptor(ctx, req, nil, func(ctx context.Context, _ any) (any, error) {
			return srv.UpsertPost(ctx, req)
		})
		return err
	}
	if err := upsert(&pb.UpsertPostRequest{SiteId: "1", PostType: "product", Title: "New"}); err != nil {
		t.Fatalf("create a permitted type: %v", err)
	}
	// The stored post is a page, so claiming that it is a product must not help.
	err := upsert(&pb.UpsertPostRequest{SiteId: "1", Id: "5", PostType: "product", Title: "Changed"})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("update of a page = %v, want PermissionDenied", err)
	}
}

func TestManifestIDCannotLeaveThePluginsDirectory(t *testing.T) {
	for _, id := range []string{"", ".", "..", ".hidden", "a/b", `a\b`, "a b"} {
		mf := plugins.Manifest{ID: id, Name: "Plugin", Version: "1.0.0"}
		if mf.Validate() == nil {
			t.Errorf("manifest id %q was accepted", id)
		}
	}
}

func TestPluginsReadOnlyTheirOwnOptions(t *testing.T) {
	srv := plugins.NewHostServer(context.Background(), newMemoryHostBackend())
	srv.RegisterPlugin("shop", "secret", map[string]bool{"options:read": true})
	srv.RegisterPlugin("audit", "other", map[string]bool{"options:read": true, "options:read:core": true})
	read := func(token, key string) codes.Code {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(plugins.TokenMetadataKey, token))
		req := &pb.GetOptionRequest{SiteId: "1", Key: key}
		_, err := srv.UnaryAuthInterceptor(ctx, req, nil, func(ctx context.Context, _ any) (any, error) {
			return srv.GetOption(ctx, req)
		})
		return status.Code(err)
	}
	if code := read("secret", "shop:currency"); code != codes.OK {
		t.Errorf("own option = %v", code)
	}
	if code := read("secret", "mailer:api_key"); code != codes.PermissionDenied {
		t.Errorf("option of another plugin = %v, want PermissionDenied", code)
	}
	if code := read("other", "blogname"); code != codes.OK {
		t.Errorf("option with options:read:core = %v", code)
	}
}

func TestDispatcherSkipsSitesWhereThePluginIsOff(t *testing.T) {
	disp := plugins.NewDispatcher(nil, 0, 0)
	disp.Register(&plugins.LoadedPlugin{ID: "shop", Client: failingPluginClient{}, Manifest: &plugins.Manifest{
		ID:        "shop",
		PostTypes: []plugins.PostTypeDef{{Slug: "product"}},
		Hooks:     plugins.HooksDef{Blocks: []string{"shop/grid"}},
	}})
	disp.SetActiveSites(map[string][]int64{"shop": {2}})
	for siteID, want := range map[int64]int{1: 0, 2: 1} {
		if got := len(disp.PostTypes(siteID)); got != want {
			t.Errorf("site %d has %d post types, want %d", siteID, got, want)
		}
		if got := len(disp.RegisteredBlocks(siteID)); got != want {
			t.Errorf("site %d has %d blocks, want %d", siteID, got, want)
		}
	}
}
