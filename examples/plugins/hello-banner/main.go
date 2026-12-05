package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strings"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/pkg/pluginsdk"
)

type helloBannerPlugin struct {
	pluginsdk.BaseHandler
}

func (helloBannerPlugin) RenderBlocks(ctx context.Context, host *pluginsdk.Host, req *pb.RenderBlocksRequest) (*pb.RenderBlocksResponse, error) {
	siteID := req.GetContext().GetSiteId()
	defaultMsg := "Welcome from GoPress gRPC Plugin!"
	if raw, found, err := host.GetOption(ctx, siteID, "gopress.hello-banner:message"); err == nil && found {
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			defaultMsg = s
		}
	}

	results := make(map[string]*pb.RenderedBlock, len(req.GetBlocks()))
	for _, b := range req.GetBlocks() {
		var attrs struct {
			Message string `json:"message"`
			Tone    string `json:"tone"`
		}
		_ = json.Unmarshal(b.GetAttributesJson(), &attrs)
		msg := attrs.Message
		if msg == "" {
			msg = defaultMsg
		}
		tone := attrs.Tone
		if tone == "" {
			tone = "info"
		}
		results[b.GetInstanceId()] = &pb.RenderedBlock{
			Html: fmt.Sprintf(
				`<div class="gp-hello-banner gp-hello-%s" data-plugin="gopress.hello-banner">%s</div>`,
				html.EscapeString(tone),
				html.EscapeString(msg),
			),
		}
	}

	return &pb.RenderBlocksResponse{Results: results}, nil
}

func (helloBannerPlugin) ApplyFilter(_ context.Context, _ *pluginsdk.Host, req *pb.FilterRequest) (*pb.FilterResponse, error) {
	switch req.GetHookName() {
	case "post.content.render":
		body := string(req.GetPayload())
		return &pb.FilterResponse{
			Payload: []byte(body + "\n<!-- filtered by gopress.hello-banner -->"),
		}, nil
	case "shortcode.hello_badge":
		var payload struct {
			Attrs map[string]string `json:"attrs"`
			Inner string            `json:"inner"`
		}
		_ = json.Unmarshal(req.GetPayload(), &payload)
		label := payload.Attrs["label"]
		if label == "" {
			label = strings.TrimSpace(payload.Inner)
		}
		if label == "" {
			label = "GoPress"
		}
		return &pb.FilterResponse{
			Payload: []byte(fmt.Sprintf(`<span class="gp-hello-badge">%s</span>`, html.EscapeString(label))),
		}, nil
	default:
		return &pb.FilterResponse{Payload: req.GetPayload()}, nil
	}
}

func (helloBannerPlugin) HandleEvent(ctx context.Context, host *pluginsdk.Host, req *pb.EventRequest) (*pb.EventResponse, error) {
	if req.GetEventName() == "post.published" {
		_ = host.SetOption(ctx, req.GetSiteId(), "gopress.hello-banner:last_published_event", req.GetPayloadJson())
	}
	return &pb.EventResponse{}, nil
}

func (helloBannerPlugin) HandleHTTP(ctx context.Context, host *pluginsdk.Host, req *pb.PluginHTTPRequest) (*pb.PluginHTTPResponse, error) {
	siteID := req.GetContext().GetSiteId()
	switch req.GetPath() {
	case "/ping", "ping", "":
		posts, err := host.QueryPosts(ctx, &pb.QueryPostsRequest{
			SiteId:   siteID,
			PostType: "post",
			Status:   "publish",
			Limit:    5,
		})
		if err != nil {
			return &pb.PluginHTTPResponse{StatusCode: 500, Body: []byte(err.Error())}, nil
		}
		out, _ := json.Marshal(map[string]any{
			"plugin":          "gopress.hello-banner",
			"published_count": len(posts),
		})
		return &pb.PluginHTTPResponse{
			StatusCode: 200,
			Headers:    map[string]string{"Content-Type": "application/json"},
			Body:       out,
		}, nil

	case "/test-denied-option", "test-denied-option":
		// Attempts to overwrite a core option without options:write:core -> must fail with PermissionDenied.
		if err := host.SetOption(ctx, siteID, "site_url", []byte(`"https://evil.test"`)); err != nil {
			return &pb.PluginHTTPResponse{StatusCode: 403, Body: []byte(err.Error())}, nil
		}
		return &pb.PluginHTTPResponse{StatusCode: 200, Body: []byte("unexpectedly allowed")}, nil

	case "/test-denied-upsert", "test-denied-upsert":
		// Attempts to UpsertPost without posts:write permission -> must fail with PermissionDenied.
		if _, err := host.UpsertPost(ctx, &pb.UpsertPostRequest{SiteId: siteID, PostType: "post", Title: "Hacked"}); err != nil {
			return &pb.PluginHTTPResponse{StatusCode: 403, Body: []byte(err.Error())}, nil
		}
		return &pb.PluginHTTPResponse{StatusCode: 200, Body: []byte("unexpectedly allowed")}, nil
	}

	return &pb.PluginHTTPResponse{StatusCode: 404, Body: []byte(`{"error":"unknown plugin route"}`)}, nil
}

func main() {
	pluginsdk.Serve(helloBannerPlugin{})
}
