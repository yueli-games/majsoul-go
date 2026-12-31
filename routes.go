package majsoul

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

const maxSocketAttempts = 3

func (d connector) routes(ctx context.Context, raw, web string) ([]route, error) {
	g, err := endpoint(raw, "https")
	if err != nil {
		return nil, err
	}
	g.Path, g.RawPath = "/api/clientgate/routes", ""
	g.RawQuery = url.Values{"platform": {"Web"}, "lang": {"chst"}, "version": {web}}.Encode()
	var resp struct {
		Data struct {
			Maintenance []json.RawMessage
			Routes      []route
		}
	}
	if err := d.getJSON(ctx, g.String(), 1<<20, &resp); err != nil {
		var status httpStatus
		if errors.As(err, &status) && (status == http.StatusNotFound || status == http.StatusGone) {
			return nil, fmt.Errorf("%w: %w", ErrRouteRetired, status)
		}
		return nil, err
	}
	if len(resp.Data.Maintenance) > 0 {
		return nil, ErrMaintenance
	}
	var choices []route
	invalid := false
	for _, r := range resp.Data.Routes {
		if !r.SSL || r.ID == "" || (r.State != "normal" && r.State != "idle") {
			continue
		}
		u, err := endpoint("wss://"+r.Domain, "wss")
		if err != nil || u.Host != r.Domain || u.Path != "" {
			invalid = true
			continue
		}
		r.Domain = u.Hostname()
		choices = append(choices, r)
	}
	if len(choices) == 0 {
		if invalid {
			return nil, ErrGateway
		}
		return nil, &NetworkError{Problem: ProblemNoRoute, cause: ErrGateway}
	}
	return choices, nil
}

func (d connector) open(ctx context.Context, cached *Gateway) (*session, Version, error) {
	var cfg Gateway
	var err error
	if cached == nil {
		cfg, err = d.discover(ctx)
	} else {
		cfg = *cached
		if err = cfg.Validate(); err != nil {
			return nil, Version{}, classify(StageConfig, err)
		}
		var hash string
		hash, err = d.dxtBundleHash(ctx)
		if err == nil && hash != cfg.BundleHash {
			cfg, err = d.resolve(ctx, cached, hash)
		}
	}
	if err != nil {
		return nil, Version{}, err
	}
	if cfg.BundleHash == reviewedDXT && cfg.Resource != catalog.ResourceVersion {
		return nil, Version{}, classify(StageResources, ErrVersion)
	}
	s, err := d.connect(ctx, cfg)
	if err != nil {
		return nil, Version{}, err
	}
	return s, Version{Web: cfg.Web, Package: cfg.Package, Resource: cfg.Resource}, nil
}

// Limit all public socket attempts together, not per router. No code below
// this boundary has access to credentials or application requests.
func (d connector) connect(ctx context.Context, cfg Gateway) (*session, error) {
	routers := []string{cfg.URL}
	seen := map[string]bool{cfg.URL: true}
	for _, g := range cfg.Alternates {
		if g != "" && !seen[g] {
			routers = append(routers, g)
			seen[g] = true
		}
	}
	tried := make(map[string]bool)
	var last error
	for i, raw := range routers {
		if ctx.Err() != nil {
			return nil, classify(StageRoutes, ctx.Err())
		}
		start := time.Now()
		lookup, cancel := connectionBudget(ctx, len(routers)-i)
		choices, err := d.routes(lookup, raw, cfg.Web)
		cancel()
		if err = d.finish(StageRoutes, i+1, start, err); err != nil {
			if !canSwitch(ctx, err) {
				return nil, err
			}
			// A retired secondary router must not disguise a socket error
			// as a stale configuration or restart the connection budget.
			if last == nil || !errors.Is(err, ErrRouteRetired) {
				last = err
			}
			continue
		}
		for j, r := range choices {
			if tried[r.Domain] {
				continue
			}
			if ctx.Err() != nil {
				return nil, classify(StageWebSocket, ctx.Err())
			}
			tried[r.Domain] = true
			left := min(maxSocketAttempts+1-len(tried), len(choices)-j+len(routers)-1-i)
			attempt, cancel := connectionBudget(ctx, left)
			s, err := d.handshake(attempt, r, len(tried))
			cancel()
			if err == nil {
				s.gateway, s.source = cfg, d
				return s, nil
			}
			if !canSwitch(ctx, err) || len(tried) >= maxSocketAttempts {
				return nil, err
			}
			last = err
		}
	}
	return nil, last
}

// Leave budget for other eligible routes when the caller's deadline is tight.
func connectionBudget(ctx context.Context, choices int) (context.Context, context.CancelFunc) {
	timeout := 12 * time.Second
	if until, ok := ctx.Deadline(); ok && choices > 1 {
		timeout = min(timeout, time.Until(until)/time.Duration(choices))
	}
	return context.WithTimeout(ctx, timeout)
}

func (d connector) handshake(ctx context.Context, r route, attempt int) (*session, error) {
	started := time.Now()
	ws, err := d.dial(ctx, r.Domain)
	if err = d.finish(StageWebSocket, attempt, started, err); err != nil {
		return nil, err
	}
	started = time.Now()
	s := start(ws)
	req := &wire.ReqRequestConnection{Type: 1, RouteId: r.ID, Timestamp: uint64(time.Now().UnixMilli()), Platform: "Web"}
	var out wire.ResRequestConnection
	err = s.call(ctx, catalog.RequestConnection, req, &out, catalog.AccessSession)
	if err == nil && out.Result != 1 {
		err = &NetworkError{Problem: ProblemRejected, cause: ErrGateway}
	}
	if err = d.finish(StageHandshake, attempt, started, err); err != nil {
		s.stop(ErrClosed)
		return nil, err
	}
	return s, nil
}

func (d connector) dial(ctx context.Context, host string) (*websocket.Conn, error) {
	// Gorilla bounds the upgrade by its deadline. Also interrupt a pending
	// proxy CONNECT or upgrade immediately on explicit cancellation.
	dialer := d.ws
	dial := dialer.NetDialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	var stop func() bool
	dialer.NetDialContext = func(dialCtx context.Context, network, address string) (net.Conn, error) {
		c, err := dial(dialCtx, network, address)
		if err == nil {
			stop = context.AfterFunc(ctx, func() { c.Close() })
		}
		return c, err
	}
	ws, res, err := dialer.DialContext(ctx, "wss://"+host+"/gateway", http.Header{"Origin": {origin}})
	if stop != nil {
		stop()
	}
	if err == nil {
		if ctx.Err() != nil {
			ws.Close()
			return nil, ctx.Err()
		}
		return ws, nil
	}
	if res != nil {
		res.Body.Close()
		return nil, httpStatus(res.StatusCode)
	}
	return nil, transportFailure(ctx, err)
}
