package plugins

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

// HostBackend abstracts GoPress core data access for HostService callbacks,
// enabling both live Laravel Go DB/Cache execution and fast unit tests.
type HostBackend interface {
	GetOption(ctx context.Context, siteID int64, key string) ([]byte, bool, error)
	SetOption(ctx context.Context, siteID int64, key string, valueJSON []byte) error
	QueryPosts(ctx context.Context, siteID int64, postType, status string, limit, offset int) ([]*pb.PostSummary, error)
	// PostType returns the type of an existing post.
	PostType(ctx context.Context, siteID, postID int64) (string, error)
	// UpsertPost creates or updates a post. Callers must set the request's post type.
	UpsertPost(ctx context.Context, req *pb.UpsertPostRequest) (string, error)
}

// PluginPrincipal represents an authenticated plugin subprocess making a HostService RPC.
type PluginPrincipal struct {
	PluginID    string
	Token       string
	Permissions map[string]bool
}

type principalKey struct{}

func principalFromContext(ctx context.Context) (*PluginPrincipal, bool) {
	p, ok := ctx.Value(principalKey{}).(*PluginPrincipal)
	return p, ok
}

// HostServer implements pb.HostServiceServer with strict per-plugin auth tokens,
// least-privilege permission checks, and automatic option key namespacing.
type HostServer struct {
	pb.UnimplementedHostServiceServer
	backend HostBackend
	appCtx  context.Context
	// activeOn reports whether a plugin is active on a site. Nil means all sites.
	activeOn func(pluginID string, siteID int64) bool

	mu         sync.RWMutex
	principals map[string]*PluginPrincipal // pluginID -> principal
}

func NewHostServer(appCtx context.Context, backend HostBackend) *HostServer {
	return &HostServer{
		backend:    backend,
		appCtx:     appCtx,
		principals: make(map[string]*PluginPrincipal),
	}
}

// RegisterPlugin registers a plugin's ephemeral per-process token and manifest permissions.
func (s *HostServer) RegisterPlugin(pluginID, token string, perms map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.principals[pluginID] = &PluginPrincipal{
		PluginID:    pluginID,
		Token:       token,
		Permissions: perms,
	}
}

// UnregisterPlugin revokes a plugin's callback credentials immediately.
func (s *HostServer) UnregisterPlugin(pluginID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.principals, pluginID)
}

// UnaryAuthInterceptor enforces the per-plugin random auth token in gRPC metadata on every HostService call.
func (s *HostServer) UnaryAuthInterceptor(
	ctx context.Context,
	req any,
	_ *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (any, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing plugin auth metadata")
	}
	vals := md.Get(TokenMetadataKey)
	if len(vals) == 0 || vals[0] == "" {
		return nil, status.Error(codes.Unauthenticated, "missing plugin auth token")
	}
	presented := vals[0]

	var matched *PluginPrincipal
	s.mu.RLock()
	for _, p := range s.principals {
		if subtle.ConstantTimeCompare([]byte(p.Token), []byte(presented)) == 1 {
			matched = p
			break
		}
	}
	s.mu.RUnlock()

	if matched == nil {
		return nil, status.Error(codes.Unauthenticated, "invalid plugin auth token")
	}

	ctx = context.WithValue(ctx, principalKey{}, matched)
	return handler(ctx, req)
}

func (s *HostServer) callContext(rpcCtx context.Context) context.Context {
	if s.appCtx != nil {
		return s.appCtx
	}
	return rpcCtx
}

// siteFor parses the site ID of a request and makes sure that the plugin is active there.
func (s *HostServer) siteFor(p *PluginPrincipal, raw string) (int64, error) {
	siteID, err := parseID(raw)
	if err != nil {
		return 0, status.Error(codes.InvalidArgument, "invalid site_id")
	}
	if s.activeOn != nil && !s.activeOn(p.PluginID, siteID) {
		return 0, status.Errorf(codes.PermissionDenied, "plugin is not active on site %d", siteID)
	}
	return siteID, nil
}

func (s *HostServer) GetOption(ctx context.Context, req *pb.GetOptionRequest) (*pb.GetOptionResponse, error) {
	p, ok := principalFromContext(ctx)
	if !ok || !p.Permissions["options:read"] {
		return nil, status.Error(codes.PermissionDenied, "plugin lacks options:read permission")
	}
	if !strings.HasPrefix(req.GetKey(), p.PluginID+":") && !p.Permissions["options:read:core"] {
		return nil, status.Errorf(codes.PermissionDenied, "option key %q does not belong to the plugin", req.GetKey())
	}
	siteID, err := s.siteFor(p, req.GetSiteId())
	if err != nil {
		return nil, err
	}
	val, found, err := s.backend.GetOption(s.callContext(ctx), siteID, req.GetKey())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get option: %v", err)
	}
	return &pb.GetOptionResponse{ValueJson: val, Found: found}, nil
}

func (s *HostServer) SetOption(ctx context.Context, req *pb.SetOptionRequest) (*pb.SetOptionResponse, error) {
	p, ok := principalFromContext(ctx)
	if !ok || !p.Permissions["options:write"] {
		return nil, status.Error(codes.PermissionDenied, "plugin lacks options:write permission")
	}
	key := strings.TrimSpace(req.GetKey())
	if key == "" {
		return nil, status.Error(codes.InvalidArgument, "option key is required")
	}
	// Enforce <plugin-id>: option key namespacing unless elevated core permission is granted.
	prefix := p.PluginID + ":"
	if !strings.HasPrefix(key, prefix) && !p.Permissions["options:write:core"] {
		return nil, status.Errorf(codes.PermissionDenied, "option key %q must be namespaced with %q", key, prefix)
	}

	siteID, err := s.siteFor(p, req.GetSiteId())
	if err != nil {
		return nil, err
	}
	if err := s.backend.SetOption(s.callContext(ctx), siteID, key, req.GetValueJson()); err != nil {
		return nil, status.Errorf(codes.Internal, "set option: %v", err)
	}
	return &pb.SetOptionResponse{}, nil
}

func (s *HostServer) QueryPosts(ctx context.Context, req *pb.QueryPostsRequest) (*pb.QueryPostsResponse, error) {
	p, ok := principalFromContext(ctx)
	if !ok || !p.Permissions["posts:read"] {
		return nil, status.Error(codes.PermissionDenied, "plugin lacks posts:read permission")
	}
	siteID, err := s.siteFor(p, req.GetSiteId())
	if err != nil {
		return nil, err
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	offset := max(int(req.GetOffset()), 0)

	posts, err := s.backend.QueryPosts(s.callContext(ctx), siteID, req.GetPostType(), req.GetStatus(), limit, offset)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "query posts: %v", err)
	}
	return &pb.QueryPostsResponse{Posts: posts}, nil
}

func (s *HostServer) UpsertPost(ctx context.Context, req *pb.UpsertPostRequest) (*pb.UpsertPostResponse, error) {
	p, ok := principalFromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing plugin principal")
	}
	siteID, err := s.siteFor(p, req.GetSiteId())
	if err != nil {
		return nil, err
	}
	postType := req.GetPostType()
	if req.GetId() != "" {
		// An update applies to the stored type, whatever type the plugin claims.
		postID, err := parseID(req.GetId())
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid post id")
		}
		if postType, err = s.backend.PostType(s.callContext(ctx), siteID, postID); err != nil {
			return nil, status.Errorf(codes.NotFound, "find post: %v", err)
		}
	} else if postType == "" {
		postType = "post"
	}
	req.PostType = postType
	allowed := p.Permissions["posts:write"] || p.Permissions["posts:write:*"] || p.Permissions["posts:write:"+postType]
	if !allowed {
		return nil, status.Errorf(codes.PermissionDenied, "plugin lacks posts:write:%s permission", postType)
	}

	if postType == "attachment" {
		// The metadata of an attachment tells which files GoPress deletes with it.
		return nil, status.Error(codes.InvalidArgument, "plugins cannot write attachments")
	}
	if postStatus := models.PostStatus(req.GetStatus()); postStatus != "" && !slices.Contains(models.PostStatuses, postStatus) {
		return nil, status.Errorf(codes.InvalidArgument, "unknown post status %q", postStatus)
	}

	id, err := s.backend.UpsertPost(s.callContext(ctx), req)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "upsert post: %v", err)
	}
	return &pb.UpsertPostResponse{Id: id}, nil
}

// DBHostBackend implements HostBackend using GoPress models and Laravel Go's database & cache.
type DBHostBackend struct{}

func (DBHostBackend) GetOption(ctx context.Context, siteID int64, key string) ([]byte, bool, error) {
	val, found, err := options.Get(ctx, siteID, key)
	if err != nil || !found {
		return nil, found, err
	}
	raw, err := json.Marshal(val)
	return raw, true, err
}

func (DBHostBackend) SetOption(ctx context.Context, siteID int64, key string, valueJSON []byte) error {
	var decoded any
	if len(valueJSON) > 0 {
		if err := json.Unmarshal(valueJSON, &decoded); err != nil {
			decoded = string(valueJSON)
		}
	}
	return options.Set(ctx, siteID, key, decoded, false)
}

func (DBHostBackend) QueryPosts(ctx context.Context, siteID int64, postType, postStatus string, limit, offset int) ([]*pb.PostSummary, error) {
	q := model.Query[models.Post]().WhereEq("site_id", siteID)
	if postType != "" {
		q = q.WhereEq("post_type", postType)
	}
	if postStatus != "" {
		q = q.WhereEq("status", postStatus)
	}
	rows, err := q.OrderByDesc("id").Limit(limit).Offset(offset).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*pb.PostSummary, 0, len(rows))
	for _, r := range rows {
		metaBytes, _ := json.Marshal(r.Meta.V)
		out = append(out, &pb.PostSummary{
			Id:       strconv.FormatInt(r.ID, 10),
			Slug:     r.Slug,
			Title:    r.Title,
			MetaJson: metaBytes,
		})
	}
	return out, nil
}

func (DBHostBackend) PostType(ctx context.Context, siteID, postID int64) (string, error) {
	post, err := model.Query[models.Post]().WhereEq("site_id", siteID).Find(ctx, postID)
	return post.PostType, err
}

func (DBHostBackend) UpsertPost(ctx context.Context, req *pb.UpsertPostRequest) (string, error) {
	siteID, err := parseID(req.GetSiteId())
	if err != nil {
		return "", errors.New("invalid site_id")
	}
	site, err := model.Find[models.Site](ctx, siteID)
	if err != nil {
		return "", err
	}
	var blocksList []models.BlockNode
	if len(req.GetContentBlocksJson()) > 0 {
		if err := json.Unmarshal(req.GetContentBlocksJson(), &blocksList); err != nil {
			return "", fmt.Errorf("decode content_blocks_json: %w", err)
		}
	}
	metaMap := map[string]any{}
	if len(req.GetMetaJson()) > 0 {
		if err := json.Unmarshal(req.GetMetaJson(), &metaMap); err != nil {
			return "", fmt.Errorf("decode meta_json: %w", err)
		}
	}

	if req.GetId() != "" {
		id, err := parseID(req.GetId())
		if err != nil {
			return "", errors.New("invalid post id")
		}
		post, err := model.Query[models.Post]().WhereEq("site_id", siteID).Find(ctx, id)
		if err != nil {
			return "", err
		}
		if req.GetTitle() != "" {
			post.Title = req.GetTitle()
		}
		if req.GetSlug() != "" {
			if post.Slug, err = permalinks.UniquePostSlug(ctx, siteID, post.PostType, req.GetSlug(), post.ID); err != nil {
				return "", err
			}
		}
		if req.GetStatus() != "" {
			setPluginPostStatus(ctx, &post, models.PostStatus(req.GetStatus()))
		}
		if len(blocksList) > 0 {
			setPluginPostBlocks(ctx, site, &post, blocksList)
		}
		if len(metaMap) > 0 {
			meta := map[string]any{}
			maps.Copy(meta, post.Meta.V)
			maps.Copy(meta, metaMap)
			post.Meta = db.JSON[map[string]any]{V: meta}
		}
		if err := model.Save(ctx, &post); err != nil {
			return "", err
		}
		return strconv.FormatInt(post.ID, 10), options.PurgePageCache(ctx, siteID)
	}

	// The first account, created at installation, owns plugin-generated records.
	author, err := model.Query[models.User]().OrderBy("id").First(ctx)
	if err != nil {
		return "", err
	}
	slug, err := permalinks.UniquePostSlug(ctx, siteID, req.GetPostType(), cmp.Or(req.GetSlug(), req.GetTitle()), 0)
	if err != nil {
		return "", err
	}
	postStatus := models.PostStatus(req.GetStatus())
	if postStatus == "" {
		postStatus = models.PostStatusDraft
	}
	post := models.Post{
		SiteID:        siteID,
		AuthorID:      author.ID,
		PostType:      req.GetPostType(),
		Slug:          slug,
		Title:         req.GetTitle(),
		Meta:          db.JSON[map[string]any]{V: metaMap},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		CommentStatus: "closed",
	}
	setPluginPostStatus(ctx, &post, postStatus)
	setPluginPostBlocks(ctx, site, &post, blocksList)
	if err := model.Create(ctx, &post); err != nil {
		return "", err
	}
	return strconv.FormatInt(post.ID, 10), options.PurgePageCache(ctx, siteID)
}

// setPluginPostStatus changes the status and keeps the publication and trash dates in
// step with it. A post that a plugin schedules without a date is published.
func setPluginPostStatus(ctx context.Context, post *models.Post, postStatus models.PostStatus) {
	now := date.Now(ctx)
	if postStatus == models.PostStatusFuture && post.PublishedAt == nil {
		postStatus = models.PostStatusPublish
	}
	if postStatus == models.PostStatusPublish && (post.PublishedAt == nil || post.PublishedAt.After(now)) {
		post.PublishedAt = &now
	}
	post.TrashedAt = nil
	if postStatus == models.PostStatusTrash {
		post.TrashedAt = &now
	}
	post.Status = postStatus
}

// setPluginPostBlocks replaces the content and renders its HTML. The content is sanitized,
// because plugins often copy text from other sources.
func setPluginPostBlocks(ctx context.Context, site models.Site, post *models.Post, nodes []models.BlockNode) {
	nodes = blocks.EnsureInstanceIDs(blocks.SanitizeRawBlocks(nodes))
	post.ContentBlocks = db.JSON[[]models.BlockNode]{V: nodes}
	post.ContentHTML = blocks.Render(nodes, blocks.RenderOptions{
		ShortcodeCtx: blocks.ShortcodeContext{SiteName: site.Name, Now: date.Now(ctx)},
	}).HTML
}

func parseID(s string) (int64, error) {
	if s == "" {
		return 1, nil
	}
	return strconv.ParseInt(s, 10, 64)
}
