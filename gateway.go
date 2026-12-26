package majsoul

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

const origin = "https://game.maj-soul.com"

var (
	webVersion     = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+\.w$`)
	productVersion = regexp.MustCompile(`\bproductVersion\s*:\s*["']([0-9.]+)["']`)
	officialHost   = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*maj-soul\.com$`)
)

// Version distinguishes the web routing manifest from the WebGL login version.
type Version struct {
	Web      string
	Package  string
	Resource string
}

// ClientString is the WebGL version string used for login and record queries.
func (v Version) ClientString() string { return "WebGL_2022-" + v.Resource }

type route struct {
	ID, State, Domain string
	SSL               bool
}

type connector struct {
	http    *http.Client
	ws      websocket.Dialer
	bundles *bundleCache
}

func official() connector {
	return connector{
		bundles: &officialBundles,
		http: &http.Client{
			Timeout:       60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		ws: websocket.Dialer{HandshakeTimeout: 12 * time.Second, Proxy: http.ProxyFromEnvironment},
	}
}

// A public routing document is never an authority to send credentials to an
// arbitrary host. Parse the entire address, including port, before using it.
func endpoint(raw, scheme string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != scheme || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery ||
		!officialHost.MatchString(u.Hostname()) || (u.Host != u.Hostname() && u.Host != u.Hostname()+":443") {
		return nil, ErrGateway
	}
	return u, nil
}

func (d connector) get(ctx context.Context, raw string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, ErrGateway
	}
	res, err := d.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrGateway
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, httpStatus(res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || int64(len(b)) > limit {
		return nil, ErrGateway
	}
	return b, nil
}

func (d connector) getJSON(ctx context.Context, raw string, limit int64, v any) error {
	b, err := d.get(ctx, raw, limit)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, v) != nil {
		return ErrGateway
	}
	return nil
}

type httpStatus int

func (s httpStatus) Error() string { return fmt.Sprintf("%s (HTTP %d)", ErrGateway, s) }
func (s httpStatus) Unwrap() error { return ErrGateway }

// Gateway is the public routing configuration for a client package.
// Applications may cache this value. It contains no live route or account data.
type Gateway struct {
	Web        string
	URL        string
	Package    string
	Resource   string
	BundleHash string
}

// Validate checks public metadata locally. Probe and Login always check the
// current DXT fingerprint before using the associated login version.
func (g Gateway) Validate() error {
	_, err := g.endpoint()
	return err
}

func (g Gateway) endpoint() (*url.URL, error) {
	if !supportedPackage(g.Package) || !webVersion.MatchString(g.Web) {
		return nil, ErrVersion
	}
	if g.BundleHash != "" || g.Resource != "" {
		if _, e := hex.DecodeString(g.BundleHash); e != nil || len(g.BundleHash) != 40 || !numericVersion.MatchString(g.Resource) {
			return nil, ErrVersion
		}
	}
	return endpoint(g.URL, "https")
}

func supportedPackage(v string) bool {
	return numericVersion.MatchString(v) && strings.HasPrefix(v, strings.SplitN(catalog.PackageVersion, ".", 2)[0]+".")
}

// DiscoverGateway downloads the public configuration without opening a
// session. A login still requests a fresh route and checks maintenance.
func DiscoverGateway(ctx context.Context) (Gateway, error) {
	return official().discover(ctx)
}

func (d connector) discover(ctx context.Context) (Gateway, error) {
	hash, err := d.dxtBundleHash(ctx)
	if err != nil {
		return Gateway{}, err
	}
	return d.discoverBuild(ctx, hash)
}

// RefreshPackage rechecks a persisted gateway against the public client page.
// The client package can change even if no DXT assets have been updated.
// Login and Probe independently check the live DXT fingerprint.
func (g Gateway) RefreshPackage(ctx context.Context) (Gateway, error) {
	return official().refreshPackage(ctx, g)
}

func (d connector) refreshPackage(ctx context.Context, g Gateway) (Gateway, error) {
	if err := g.Validate(); err != nil {
		return Gateway{}, err
	}
	pkg, err := d.product(ctx)
	if err != nil {
		return Gateway{}, err
	}
	if pkg == g.Package {
		return g, nil
	}
	hash, err := d.dxtBundleHash(ctx)
	if err != nil {
		return Gateway{}, err
	}
	return d.configuration(ctx, hash, pkg)
}

func (d connector) product(ctx context.Context) (string, error) {
	page, err := d.get(ctx, origin+"/1/index.html", 2<<20)
	if err != nil {
		return "", fmt.Errorf("client version: %w", err)
	}
	versions := productVersion.FindAllSubmatch(page, 2)
	if len(versions) != 1 || !supportedPackage(string(versions[0][1])) {
		return "", ErrVersion
	}
	return string(versions[0][1]), nil
}

func (d connector) discoverBuild(ctx context.Context, hash string) (Gateway, error) {
	pkg, err := d.product(ctx)
	if err != nil {
		return Gateway{}, err
	}
	return d.configuration(ctx, hash, pkg)
}

func (d connector) configuration(ctx context.Context, hash, pkg string) (Gateway, error) {
	const base = origin + "/1/"
	var version struct{ Version string }
	if err := d.getJSON(ctx, base+"version.json", 16<<10, &version); err != nil {
		return Gateway{}, fmt.Errorf("web version: %w", err)
	}
	if !webVersion.MatchString(version.Version) {
		return Gateway{}, ErrVersion
	}
	var manifest struct {
		Res struct {
			Config struct{ Prefix string } `json:"config.json"`
		}
	}
	if err := d.getJSON(ctx, base+"resversion"+version.Version+".json", 16<<20, &manifest); err != nil {
		return Gateway{}, fmt.Errorf("manifest: %w", err)
	}
	prefix, ok := strings.CutPrefix(manifest.Res.Config.Prefix, "v")
	if !ok || !webVersion.MatchString(prefix) {
		return Gateway{}, ErrVersion
	}

	var config struct {
		IP []struct {
			Name     string
			Gateways []struct{ URL string }
		}
	}
	if err := d.getJSON(ctx, base+"v"+prefix+"/config.json", 1<<20, &config); err != nil {
		return Gateway{}, fmt.Errorf("configuration: %w", err)
	}
	for _, group := range config.IP {
		if group.Name != "player" || len(group.Gateways) == 0 {
			continue
		}
		cfg := Gateway{Web: version.Version, URL: group.Gateways[0].URL, Package: pkg}
		if err := cfg.Validate(); err != nil {
			return Gateway{}, err
		}
		build, err := d.release(ctx, hash)
		if err != nil {
			return Gateway{}, err
		}
		cfg.BundleHash, cfg.Resource = hash, build.version
		return cfg, nil
	}
	return Gateway{}, ErrGateway
}

func (d connector) route(ctx context.Context, cfg Gateway) (route, error) {
	g, err := cfg.endpoint()
	if err != nil {
		return route{}, err
	}
	g.Path, g.RawPath = "/api/clientgate/routes", ""
	g.RawQuery = url.Values{"platform": {"Web"}, "lang": {"chst"}, "version": {cfg.Web}}.Encode()
	var resp struct {
		Data struct {
			Maintenance []json.RawMessage
			Routes      []route
		}
	}
	if err := d.getJSON(ctx, g.String(), 1<<20, &resp); err != nil {
		var status httpStatus
		if errors.As(err, &status) && (status == http.StatusNotFound || status == http.StatusGone) {
			return route{}, fmt.Errorf("%w (HTTP %d)", ErrRouteRetired, status)
		}
		return route{}, fmt.Errorf("routes: %w", err)
	}
	if len(resp.Data.Maintenance) > 0 {
		return route{}, ErrMaintenance
	}
	for _, r := range resp.Data.Routes {
		if r.SSL && r.ID != "" && (r.State == "normal" || r.State == "idle") {
			return r, nil
		}
	}
	return route{}, ErrGateway
}

func (d connector) open(ctx context.Context, cached *Gateway) (*session, Version, error) {
	var cfg Gateway
	if cached == nil {
		var err error
		cfg, err = d.discover(ctx)
		if err != nil {
			return nil, Version{}, err
		}
	} else {
		cfg = *cached
		if err := cfg.Validate(); err != nil {
			return nil, Version{}, err
		}
		hash, err := d.dxtBundleHash(ctx)
		if err != nil {
			return nil, Version{}, err
		}
		if hash != cfg.BundleHash {
			cfg, err = d.discoverBuild(ctx, hash)
			if err != nil {
				return nil, Version{}, err
			}
		}
	}
	if cfg.BundleHash == reviewedDXT && cfg.Resource != catalog.ResourceVersion {
		return nil, Version{}, ErrVersion
	}
	r, err := d.route(ctx, cfg)
	if err != nil {
		return nil, Version{}, err
	}
	v := Version{Web: cfg.Web, Package: cfg.Package, Resource: cfg.Resource}
	g, err := endpoint("wss://"+r.Domain, "wss")
	if err != nil || g.Host != r.Domain || g.Path != "" {
		return nil, Version{}, ErrGateway
	}
	g.Path = "/gateway"
	ws, res, err := d.ws.DialContext(ctx, g.String(), http.Header{"Origin": {origin}})
	if err != nil {
		if res != nil {
			res.Body.Close()
		}
		if ctx.Err() != nil {
			return nil, Version{}, ctx.Err()
		}
		return nil, Version{}, fmt.Errorf("websocket: %w", ErrGateway)
	}
	s := start(ws)
	s.gateway = cfg
	s.source = d
	req := &wire.ReqRequestConnection{Type: 1, RouteId: r.ID, Timestamp: uint64(time.Now().UnixMilli()), Platform: "Web"}
	var out wire.ResRequestConnection
	if err := s.call(ctx, catalog.RequestConnection, req, &out, catalog.AccessSession); err != nil {
		s.stop(ErrClosed)
		return nil, Version{}, err
	}
	if out.Result != 1 {
		s.stop(ErrClosed)
		return nil, Version{}, fmt.Errorf("handshake: %w", ErrGateway)
	}
	return s, v, nil
}

// Probe performs Route.requestConnection and closes the socket. It never
// reads credentials or attempts a login.
func Probe(ctx context.Context) (Version, error) {
	return official().probe(ctx, nil)
}

// Probe checks a fresh route from this configuration, then disconnects.
// It does not read credentials or attempt a login.
func (g Gateway) Probe(ctx context.Context) (Version, error) {
	return official().probe(ctx, &g)
}

func (d connector) probe(ctx context.Context, cached *Gateway) (Version, error) {
	s, v, err := d.open(ctx, cached)
	if err != nil {
		return Version{}, err
	}
	s.stop(ErrClosed)
	return v, nil
}

// DXTBundleHash returns the public WebGL DXT resource fingerprint.
// For local prices and limits, use DXTShopHash to check the goods table.
// This request never opens an account session.
func DXTBundleHash(ctx context.Context) (string, error) {
	return official().dxtBundleHash(ctx)
}

func (d connector) dxtBundleHash(ctx context.Context) (string, error) {
	raw, err := d.get(ctx, origin+"/assetbundles/DXT/bundle_hash.txt", 128)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(raw))
	if _, err := hex.DecodeString(value); len(value) != 40 || err != nil {
		return "", ErrProtocol
	}
	return value, nil
}
