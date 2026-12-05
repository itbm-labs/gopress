// Package pluginsdk provides the public Go SDK for building crash-isolated,
// hot-reloadable GoPress gRPC plugins.
package pluginsdk

import (
	"context"
	"os"
	"sync"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
)

const (
	pluginName       = "gopress"
	tokenEnvVar      = "GOPRESS_PLUGIN_TOKEN"
	tokenMetadataKey = "x-gopress-plugin-token"
)

var handshake = goplugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "GOPRESS_PLUGIN_MAGIC",
	MagicCookieValue: "gopress-v1-grpc-plugin",
}

// Host provides authenticated access back to GoPress core over GRPCBroker.
type Host struct {
	client pb.HostServiceClient
	token  string
}

func (h *Host) authCtx(ctx context.Context) context.Context {
	if h == nil || h.token == "" {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, tokenMetadataKey, h.token)
}

func (h *Host) GetOption(ctx context.Context, siteID, key string) ([]byte, bool, error) {
	if h == nil || h.client == nil {
		return nil, false, nil
	}
	resp, err := h.client.GetOption(h.authCtx(ctx), &pb.GetOptionRequest{
		SiteId: siteID,
		Key:    key,
	})
	if err != nil {
		return nil, false, err
	}
	return resp.GetValueJson(), resp.GetFound(), nil
}

func (h *Host) SetOption(ctx context.Context, siteID, key string, valueJSON []byte) error {
	if h == nil || h.client == nil {
		return nil
	}
	_, err := h.client.SetOption(h.authCtx(ctx), &pb.SetOptionRequest{
		SiteId:    siteID,
		Key:       key,
		ValueJson: valueJSON,
	})
	return err
}

func (h *Host) QueryPosts(ctx context.Context, req *pb.QueryPostsRequest) ([]*pb.PostSummary, error) {
	if h == nil || h.client == nil {
		return nil, nil
	}
	resp, err := h.client.QueryPosts(h.authCtx(ctx), req)
	if err != nil {
		return nil, err
	}
	return resp.GetPosts(), nil
}

func (h *Host) UpsertPost(ctx context.Context, req *pb.UpsertPostRequest) (string, error) {
	if h == nil || h.client == nil {
		return "", nil
	}
	resp, err := h.client.UpsertPost(h.authCtx(ctx), req)
	if err != nil {
		return "", err
	}
	return resp.GetId(), nil
}

// Handler defines the callbacks a GoPress plugin may implement.
// Embed BaseHandler to implement only the hooks your plugin needs.
type Handler interface {
	RenderBlocks(ctx context.Context, host *Host, req *pb.RenderBlocksRequest) (*pb.RenderBlocksResponse, error)
	ApplyFilter(ctx context.Context, host *Host, req *pb.FilterRequest) (*pb.FilterResponse, error)
	HandleEvent(ctx context.Context, host *Host, req *pb.EventRequest) (*pb.EventResponse, error)
	HandleHTTP(ctx context.Context, host *Host, req *pb.PluginHTTPRequest) (*pb.PluginHTTPResponse, error)
}

// BaseHandler provides safe no-op defaults for optional plugin hooks.
type BaseHandler struct{}

func (BaseHandler) RenderBlocks(_ context.Context, _ *Host, _ *pb.RenderBlocksRequest) (*pb.RenderBlocksResponse, error) {
	return &pb.RenderBlocksResponse{Results: map[string]*pb.RenderedBlock{}}, nil
}

func (BaseHandler) ApplyFilter(_ context.Context, _ *Host, req *pb.FilterRequest) (*pb.FilterResponse, error) {
	return &pb.FilterResponse{Payload: req.GetPayload()}, nil
}

func (BaseHandler) HandleEvent(_ context.Context, _ *Host, _ *pb.EventRequest) (*pb.EventResponse, error) {
	return &pb.EventResponse{}, nil
}

func (BaseHandler) HandleHTTP(_ context.Context, _ *Host, _ *pb.PluginHTTPRequest) (*pb.PluginHTTPResponse, error) {
	return &pb.PluginHTTPResponse{StatusCode: 404, Body: []byte(`{"error":"not found"}`)}, nil
}

// Serve boots the gRPC plugin server and blocks until GoPress core terminates it.
func Serve(handler Handler) {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: handshake,
		Plugins: map[string]goplugin.Plugin{
			pluginName: &sdkPlugin{handler: handler},
		},
		GRPCServer: goplugin.DefaultGRPCServer,
	})
}

type sdkPlugin struct {
	goplugin.Plugin
	handler Handler
}

func (p *sdkPlugin) GRPCServer(broker *goplugin.GRPCBroker, s *grpc.Server) error {
	pb.RegisterPluginServiceServer(s, &sdkServer{
		broker:  broker,
		handler: p.handler,
		token:   os.Getenv(tokenEnvVar),
	})
	return nil
}

func (p *sdkPlugin) GRPCClient(_ context.Context, _ *goplugin.GRPCBroker, _ *grpc.ClientConn) (any, error) {
	return nil, nil
}

type sdkServer struct {
	pb.UnimplementedPluginServiceServer
	broker  *goplugin.GRPCBroker
	handler Handler
	token   string

	mu   sync.RWMutex
	host *Host
	conn *grpc.ClientConn
}

func (s *sdkServer) Init(_ context.Context, req *pb.InitRequest) (*pb.InitResponse, error) {
	if req.GetHostBrokerId() != 0 && s.broker != nil {
		conn, err := s.broker.Dial(req.GetHostBrokerId())
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		if s.conn != nil {
			_ = s.conn.Close()
		}
		s.conn = conn
		s.host = &Host{
			client: pb.NewHostServiceClient(conn),
			token:  s.token,
		}
		s.mu.Unlock()
	}
	return &pb.InitResponse{Ok: true}, nil
}

func (s *sdkServer) getHost() *Host {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.host
}

func (s *sdkServer) RenderBlocks(ctx context.Context, req *pb.RenderBlocksRequest) (*pb.RenderBlocksResponse, error) {
	return s.handler.RenderBlocks(ctx, s.getHost(), req)
}

func (s *sdkServer) ApplyFilter(ctx context.Context, req *pb.FilterRequest) (*pb.FilterResponse, error) {
	return s.handler.ApplyFilter(ctx, s.getHost(), req)
}

func (s *sdkServer) HandleEvent(ctx context.Context, req *pb.EventRequest) (*pb.EventResponse, error) {
	return s.handler.HandleEvent(ctx, s.getHost(), req)
}

func (s *sdkServer) HandleHTTP(ctx context.Context, req *pb.PluginHTTPRequest) (*pb.PluginHTTPResponse, error) {
	return s.handler.HandleHTTP(ctx, s.getHost(), req)
}
