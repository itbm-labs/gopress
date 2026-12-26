package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
)

// LoadedPlugin represents a live gRPC plugin wired into the Dispatcher.
type LoadedPlugin struct {
	ID          string
	Manifest    *Manifest
	Client      pb.PluginServiceClient
	Permissions map[string]bool

	rpcCount   atomic.Int64
	rpcErrs    atomic.Int64
	rpcTotalNS atomic.Int64
}

func (p *LoadedPlugin) recordRPC(d time.Duration, err error) {
	p.rpcCount.Add(1)
	p.rpcTotalNS.Add(d.Nanoseconds())
	if err != nil {
		p.rpcErrs.Add(1)
	}
}

// PluginStats reports live observability metrics for Site Health.
type PluginStats struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Version      string  `json:"version"`
	RPCCount     int64   `json:"rpc_count"`
	RPCErrors    int64   `json:"rpc_errors"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

func (p *LoadedPlugin) Stats() PluginStats {
	cnt := p.rpcCount.Load()
	avg := 0.0
	if cnt > 0 {
		avg = float64(p.rpcTotalNS.Load()) / float64(cnt) / 1e6
	}
	name, ver := p.ID, ""
	if p.Manifest != nil {
		name = p.Manifest.Name
		ver = p.Manifest.Version
	}
	return PluginStats{
		ID:           p.ID,
		Name:         name,
		Version:      ver,
		RPCCount:     cnt,
		RPCErrors:    p.rpcErrs.Load(),
		AvgLatencyMs: avg,
	}
}

type FilterSubscriber struct {
	Plugin   *LoadedPlugin
	Priority int
}

// Dispatcher routes batched block renders, ordered filter pipelines, shortcodes,
// async events, and custom plugin HTTP calls across active gRPC plugins.
type Dispatcher struct {
	logger        *slog.Logger
	blockTimeout  time.Duration
	filterTimeout time.Duration

	mu              sync.RWMutex
	plugins         map[string]*LoadedPlugin
	blockOwners     map[string]*LoadedPlugin      // "acme/product-grid" -> plugin
	shortcodeOwners map[string]*LoadedPlugin      // "acme_price" -> plugin
	filters         map[string][]FilterSubscriber // sorted by Priority asc
	actionSubs      map[string][]*LoadedPlugin    // "post.published" -> subscribers
	postTypes       map[string]PostTypeDef        // slug -> CPT definition

	// activeSites lists the sites on which each plugin is active. All plugins are
	// active on all sites until SetActiveSites is called.
	activeSites map[string][]int64
}

func NewDispatcher(logger *slog.Logger, blockTimeout, filterTimeout time.Duration) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	if blockTimeout <= 0 {
		blockTimeout = 1500 * time.Millisecond
	}
	if filterTimeout <= 0 {
		filterTimeout = 1500 * time.Millisecond
	}
	return &Dispatcher{
		logger:          logger,
		blockTimeout:    blockTimeout,
		filterTimeout:   filterTimeout,
		plugins:         make(map[string]*LoadedPlugin),
		blockOwners:     make(map[string]*LoadedPlugin),
		shortcodeOwners: make(map[string]*LoadedPlugin),
		filters:         make(map[string][]FilterSubscriber),
		actionSubs:      make(map[string][]*LoadedPlugin),
		postTypes:       make(map[string]PostTypeDef),
	}
}

// Register wires a loaded plugin's declared blocks, filters, shortcodes, actions, and CPTs.
func (d *Dispatcher) Register(p *LoadedPlugin) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.unregisterLocked(p.ID)
	d.plugins[p.ID] = p

	if p.Manifest == nil {
		return
	}
	for _, blk := range p.Manifest.Hooks.Blocks {
		d.blockOwners[blk] = p
	}
	for _, sc := range p.Manifest.Hooks.Shortcodes {
		d.shortcodeOwners[sc] = p
	}
	for _, f := range p.Manifest.Hooks.Filters {
		list := append(d.filters[f.Name], FilterSubscriber{Plugin: p, Priority: f.Priority})
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].Priority < list[j].Priority
		})
		d.filters[f.Name] = list
	}
	for _, act := range p.Manifest.Hooks.Actions {
		d.actionSubs[act] = append(d.actionSubs[act], p)
	}
	for _, pt := range p.Manifest.PostTypes {
		d.postTypes[pt.Slug] = pt
	}
}

// SetActiveSites replaces the list of sites on which each plugin is active. One process
// serves all sites, but only the sites in the list see a plugin's hooks and post types.
func (d *Dispatcher) SetActiveSites(sites map[string][]int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.activeSites = maps.Clone(sites)
	if d.activeSites == nil {
		d.activeSites = map[string][]int64{}
	}
}

// ActiveOn reports whether a plugin is active on a site.
func (d *Dispatcher) ActiveOn(pluginID string, siteID int64) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.activeOnLocked(pluginID, siteID)
}

func (d *Dispatcher) activeOnLocked(pluginID string, siteID int64) bool {
	return d.activeSites == nil || slices.Contains(d.activeSites[pluginID], siteID)
}

// activeForLocked is activeOnLocked for the site IDs in plugin requests. An ID that is
// not a number matches no site.
func (d *Dispatcher) activeForLocked(pluginID, siteID string) bool {
	id, _ := strconv.ParseInt(siteID, 10, 64)
	return d.activeOnLocked(pluginID, id)
}

// Unregister removes a plugin and all its hook registrations atomically.
func (d *Dispatcher) Unregister(pluginID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unregisterLocked(pluginID)
}

func (d *Dispatcher) unregisterLocked(pluginID string) {
	if p, ok := d.plugins[pluginID]; ok && p.Manifest != nil {
		for _, pt := range p.Manifest.PostTypes {
			delete(d.postTypes, pt.Slug)
		}
	}
	delete(d.plugins, pluginID)
	for blk, owner := range d.blockOwners {
		if owner.ID == pluginID {
			delete(d.blockOwners, blk)
		}
	}
	for sc, owner := range d.shortcodeOwners {
		if owner.ID == pluginID {
			delete(d.shortcodeOwners, sc)
		}
	}
	for hook, subs := range d.filters {
		kept := subs[:0]
		for _, sub := range subs {
			if sub.Plugin.ID != pluginID {
				kept = append(kept, sub)
			}
		}
		d.filters[hook] = kept
	}
	for act, subs := range d.actionSubs {
		kept := subs[:0]
		for _, sub := range subs {
			if sub.ID != pluginID {
				kept = append(kept, sub)
			}
		}
		d.actionSubs[act] = kept
	}
}

// PostTypes returns the Custom Post Types that plugins register on a site.
func (d *Dispatcher) PostTypes(siteID int64) []PostTypeDef {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]PostTypeDef, 0, len(d.postTypes))
	for id, p := range d.plugins {
		if p.Manifest == nil || !d.activeOnLocked(id, siteID) {
			continue
		}
		for _, pt := range p.Manifest.PostTypes {
			if !slices.ContainsFunc(out, func(other PostTypeDef) bool { return other.Slug == pt.Slug }) {
				out = append(out, pt)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// CPTRewriteBases returns map[rewriteSlug]postType for permalink resolution on a site.
func (d *Dispatcher) CPTRewriteBases(siteID int64) map[string]string {
	bases := map[string]string{}
	for _, pt := range d.PostTypes(siteID) {
		bases[pt.rewriteBase()] = pt.Slug
	}
	return bases
}

// RewriteSlug returns the URL base registered for a Custom Post Type, or "" when it has none.
func (d *Dispatcher) RewriteSlug(postType string) string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	pt, ok := d.postTypes[postType]
	if !ok {
		return ""
	}
	return pt.rewriteBase()
}

// RegisteredBlocks returns map[blockType]pluginID for the Block Editor catalog of a site.
func (d *Dispatcher) RegisteredBlocks(siteID int64) map[string]string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make(map[string]string, len(d.blockOwners))
	for blk, p := range d.blockOwners {
		if d.activeOnLocked(p.ID, siteID) {
			out[blk] = p.ID
		}
	}
	return out
}

// AllStats returns live RPC metrics for all registered plugins.
func (d *Dispatcher) AllStats() []PluginStats {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]PluginStats, 0, len(d.plugins))
	for _, p := range d.plugins {
		out = append(out, p.Stats())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// RenderPageBlocks batches blocks per plugin and renders plugins in parallel using a
// plain errgroup.Group so one failing/slow plugin never cancels healthy plugins.
func (d *Dispatcher) RenderPageBlocks(
	ctx context.Context,
	reqCtx *pb.RequestContext,
	blocks []*pb.BlockInput,
) map[string]*pb.RenderedBlock {
	batches := make(map[string][]*pb.BlockInput)
	owners := make(map[string]*LoadedPlugin)

	d.mu.RLock()
	for _, b := range blocks {
		p, ok := d.blockOwners[b.BlockType]
		if !ok || !d.activeForLocked(p.ID, reqCtx.GetSiteId()) {
			continue
		}
		batches[p.ID] = append(batches[p.ID], b)
		owners[p.ID] = p
	}
	d.mu.RUnlock()

	results := make(map[string]*pb.RenderedBlock, len(blocks))
	if len(batches) == 0 {
		return results
	}

	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(16)

	for pluginID, batch := range batches {
		plugin := owners[pluginID]
		g.Go(func() error {
			callCtx, cancel := context.WithTimeout(ctx, d.blockTimeout)
			defer cancel()

			start := time.Now()
			resp, err := plugin.Client.RenderBlocks(callCtx, &pb.RenderBlocksRequest{
				Context: reqCtx,
				Blocks:  batch,
			})
			plugin.recordRPC(time.Since(start), err)

			if err != nil {
				d.logger.Error("plugin block render failed",
					"plugin_id", plugin.ID,
					"block_count", len(batch),
					"err", err,
				)
				mu.Lock()
				for _, b := range batch {
					results[b.InstanceId] = &pb.RenderedBlock{
						Html: fmt.Sprintf("<!-- block %s unavailable -->", b.BlockType),
					}
				}
				mu.Unlock()
				return nil
			}

			mu.Lock()
			maps.Copy(results, resp.GetResults())
			mu.Unlock()
			return nil
		})
	}

	_ = g.Wait()
	return results
}

// ApplyFilterChain runs ordered content/hook transformers sequentially by ascending priority.
func (d *Dispatcher) ApplyFilterChain(
	ctx context.Context,
	reqCtx *pb.RequestContext,
	hookName string,
	initial []byte,
) []byte {
	var subs []FilterSubscriber
	d.mu.RLock()
	for _, sub := range d.filters[hookName] {
		if d.activeForLocked(sub.Plugin.ID, reqCtx.GetSiteId()) {
			subs = append(subs, sub)
		}
	}
	d.mu.RUnlock()

	payload := initial
	for _, sub := range subs {
		if ctx.Err() != nil {
			break
		}

		callCtx, cancel := context.WithTimeout(ctx, d.filterTimeout)
		start := time.Now()
		resp, err := sub.Plugin.Client.ApplyFilter(callCtx, &pb.FilterRequest{
			Context:  reqCtx,
			HookName: hookName,
			Payload:  payload,
		})
		cancel()
		sub.Plugin.recordRPC(time.Since(start), err)

		if err != nil {
			d.logger.Warn("filter plugin failed, skipping",
				"hook", hookName,
				"plugin_id", sub.Plugin.ID,
				"err", err,
			)
			continue
		}

		payload = resp.GetPayload()
		if resp.GetHalt() {
			break
		}
	}

	return payload
}

// HandleShortcode routes a registered plugin shortcode to its owning plugin via ApplyFilter.
func (d *Dispatcher) HandleShortcode(
	ctx context.Context,
	reqCtx *pb.RequestContext,
	name string,
	attrs map[string]string,
	inner string,
) (string, bool) {
	d.mu.RLock()
	owner, ok := d.shortcodeOwners[name]
	ok = ok && d.activeForLocked(owner.ID, reqCtx.GetSiteId())
	d.mu.RUnlock()
	if !ok {
		return "", false
	}

	raw, _ := json.Marshal(map[string]any{"attrs": attrs, "inner": inner})
	callCtx, cancel := context.WithTimeout(ctx, d.filterTimeout)
	defer cancel()

	start := time.Now()
	resp, err := owner.Client.ApplyFilter(callCtx, &pb.FilterRequest{
		Context:  reqCtx,
		HookName: "shortcode." + name,
		Payload:  raw,
	})
	owner.recordRPC(time.Since(start), err)
	if err != nil {
		d.logger.Warn("plugin shortcode failed", "shortcode", name, "plugin_id", owner.ID, "err", err)
		return "", false
	}
	return string(resp.GetPayload()), true
}

// DispatchEvent delivers an async lifecycle event to every subscribed plugin.
func (d *Dispatcher) DispatchEvent(ctx context.Context, siteID, eventName string, payloadJSON []byte) error {
	var subs []*LoadedPlugin
	d.mu.RLock()
	for _, p := range d.actionSubs[eventName] {
		if d.activeForLocked(p.ID, siteID) {
			subs = append(subs, p)
		}
	}
	d.mu.RUnlock()

	var firstErr error
	for _, p := range subs {
		callCtx, cancel := context.WithTimeout(ctx, d.filterTimeout)
		start := time.Now()
		_, err := p.Client.HandleEvent(callCtx, &pb.EventRequest{
			SiteId:      siteID,
			EventName:   eventName,
			PayloadJson: payloadJSON,
		})
		cancel()
		p.recordRPC(time.Since(start), err)
		if err != nil {
			d.logger.Warn("plugin event handler failed", "plugin_id", p.ID, "event", eventName, "err", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// HandleHTTP delegates an HTTP request to a plugin's custom HandleHTTP RPC.
func (d *Dispatcher) HandleHTTP(ctx context.Context, pluginID string, req *pb.PluginHTTPRequest) (*pb.PluginHTTPResponse, bool, error) {
	d.mu.RLock()
	p, ok := d.plugins[pluginID]
	ok = ok && d.activeForLocked(pluginID, req.GetContext().GetSiteId())
	d.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	start := time.Now()
	resp, err := p.Client.HandleHTTP(callCtx, req)
	p.recordRPC(time.Since(start), err)
	return resp, true, err
}
