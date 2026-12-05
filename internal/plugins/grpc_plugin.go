package plugins

import (
	"context"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
)

const (
	PluginName       = "gopress"
	TokenEnvVar      = "GOPRESS_PLUGIN_TOKEN"
	TokenMetadataKey = "x-gopress-plugin-token"
)

// Handshake ensures GoPress core and plugin binaries agree on protocol version.
var Handshake = goplugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "GOPRESS_PLUGIN_MAGIC",
	MagicCookieValue: "gopress-v1-grpc-plugin",
}

// GRPCPlugin implements hashicorp/go-plugin's GRPCPlugin interface for PluginService.
type GRPCPlugin struct {
	goplugin.Plugin
	Impl pb.PluginServiceServer
}

func (p *GRPCPlugin) GRPCServer(_ *goplugin.GRPCBroker, s *grpc.Server) error {
	pb.RegisterPluginServiceServer(s, p.Impl)
	return nil
}

func (p *GRPCPlugin) GRPCClient(_ context.Context, broker *goplugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return &BrokeredClient{
		Client: pb.NewPluginServiceClient(c),
		Broker: broker,
	}, nil
}

// BrokeredClient bundles the PluginService gRPC client alongside its GRPCBroker
// so GoPress core can expose HostService back to the plugin subprocess.
type BrokeredClient struct {
	Client pb.PluginServiceClient
	Broker *goplugin.GRPCBroker
}
