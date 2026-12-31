package majsoul

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yueli-games/majsoul-go/catalog"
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
	observe func(NetworkEvent)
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

func (d connector) response(ctx context.Context, raw string, limit int64) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, ErrGateway
	}
	res, err := d.http.Do(req)
	if err != nil {
		return nil, transportFailure(ctx, err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, httpStatus(res.StatusCode)
	}
	if res.ContentLength > limit {
		res.Body.Close()
		return nil, ErrGateway
	}
	return res.Body, nil
}

func (d connector) get(ctx context.Context, raw string, limit int64) ([]byte, error) {
	body, err := d.response(ctx, raw, limit)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, limit+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, transportFailure(ctx, err)
	}
	if int64(len(b)) > limit {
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
	// Alternates holds at most two other verified player gateways in server order.
	Alternates [2]string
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
	for _, raw := range g.Alternates {
		if raw != "" {
			if _, err := endpoint(raw, "https"); err != nil {
				return nil, err
			}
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
	return d.resolve(ctx, nil, "")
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
	return d.resolve(ctx, &g, "")
}

func (d connector) product(ctx context.Context) (pkg string, err error) {
	start := time.Now()
	defer func() { err = d.finishVersion(StagePackage, 1, start, pkg, err) }()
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

func (d connector) dxtBundleHash(ctx context.Context) (hash string, err error) {
	start := time.Now()
	defer func() { err = d.finish(StageFingerprint, 1, start, err) }()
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
