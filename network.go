package majsoul

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

// NetworkOptions applies to the whole connection, including public assets,
// HTTPS routing, WSS and subsequent version and shop checks.
type NetworkOptions struct {
	// Proxy uses the net/http convention. Nil means direct. Use
	// http.ProxyFromEnvironment to match the package-level entry points.
	Proxy func(*http.Request) (*url.URL, error)
	// Observe receives only public setup timings and sanitized outcomes.
	// Independent version checks can call it concurrently.
	Observe func(NetworkEvent)
}

// Network owns an isolated connection pool. It never modifies the process
// environment or the default transport. Construct one with NewNetwork.
type Network struct{ d connector }

func NewNetwork(opts NetworkOptions) *Network {
	d := official()
	tr := &http.Transport{
		Proxy: opts.Proxy, ForceAttemptHTTP2: true,
		DialContext:     (&net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 12 * time.Second,
		MaxIdleConnsPerHost: 4,
	}
	d.http.Transport = tr
	d.ws.Proxy = opts.Proxy
	d.observe = opts.Observe
	return &Network{d: d}
}

// CloseIdleConnections releases idle HTTP sockets without interrupting an
// active operation or an authenticated WebSocket.
func (n *Network) CloseIdleConnections() { n.d.http.CloseIdleConnections() }

// RefreshGateway verifies the current package, web version and resource
// fingerprint. Passing nil forces a fresh routing configuration.
func (n *Network) RefreshGateway(ctx context.Context, cached *Gateway) (Gateway, error) {
	return n.d.resolve(ctx, cached, "")
}

// Probe performs an anonymous handshake and returns the configuration
// actually used, including any resource rollout during setup.
func (n *Network) Probe(ctx context.Context, cached *Gateway) (Gateway, error) {
	s, _, err := n.d.open(ctx, cached)
	if err != nil {
		return Gateway{}, err
	}
	s.stop(ErrClosed)
	return s.gateway, nil
}

// Login performs at most one authenticated request.
func (n *Network) Login(ctx context.Context, credentials Credentials, opts LoginOptions) (*Client, error) {
	return n.d.login(ctx, credentials, opts)
}

// DXTShopHash checks the current goods table using this client's network.
func (c *Client) DXTShopHash(ctx context.Context) (string, error) {
	return c.s.source.shopHash(ctx)
}

// NetworkStage identifies a public setup step. It never contains a URL.
type NetworkStage string

const (
	StagePackage     NetworkStage = "package"
	StageWeb         NetworkStage = "web"
	StageManifest    NetworkStage = "manifest"
	StageConfig      NetworkStage = "config"
	StageFingerprint NetworkStage = "fingerprint"
	StageResources   NetworkStage = "resources"
	StageRoutes      NetworkStage = "routes"
	StageWebSocket   NetworkStage = "websocket"
	StageHandshake   NetworkStage = "handshake"
)

// NetworkProblem is a closed, non-sensitive diagnostic category.
type NetworkProblem string

const (
	ProblemCanceled    NetworkProblem = "canceled"
	ProblemTimeout     NetworkProblem = "timeout"
	ProblemDNS         NetworkProblem = "dns"
	ProblemTLS         NetworkProblem = "tls"
	ProblemProxy       NetworkProblem = "proxy"
	ProblemRefused     NetworkProblem = "refused"
	ProblemNetwork     NetworkProblem = "connection"
	ProblemHTTP        NetworkProblem = "http"
	ProblemInvalid     NetworkProblem = "invalid"
	ProblemNoRoute     NetworkProblem = "no_route"
	ProblemMaintenance NetworkProblem = "maintenance"
	ProblemRejected    NetworkProblem = "rejected"
	ProblemVersion     NetworkProblem = "version"
)

// NetworkEvent omits addresses, headers, credentials, response bodies and
// underlying error text. Problem is empty for successful steps.
type NetworkEvent struct {
	// Version is populated only for successfully validated public versions.
	Version    string
	Stage      NetworkStage
	Attempt    int
	Duration   time.Duration
	Problem    NetworkProblem
	HTTPStatus int
}

// NetworkError preserves errors.Is for SDK and context errors. A lower-level
// transport error can contain proxy credentials, so it is never retained.
type NetworkError struct {
	Stage      NetworkStage
	Problem    NetworkProblem
	HTTPStatus int
	cause      error
}

func (e *NetworkError) Error() string {
	if e.HTTPStatus != 0 {
		return fmt.Sprintf("majsoul: %s: %s (HTTP %d)", e.Stage, e.Problem, e.HTTPStatus)
	}
	return fmt.Sprintf("majsoul: %s: %s", e.Stage, e.Problem)
}
func (e *NetworkError) Unwrap() error { return e.cause }

func transportFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var cert *tls.CertificateVerificationError
	var invalid x509.CertificateInvalidError
	var record tls.RecordHeaderError
	var dns *net.DNSError
	var op *net.OpError
	var timeout net.Error
	problem := ProblemNetwork
	switch {
	case errors.As(err, &cert), errors.As(err, &invalid), errors.As(err, &record):
		problem = ProblemTLS
	case errors.As(err, &op) && op.Op == "proxyconnect":
		problem = ProblemProxy
	case errors.As(err, &dns):
		problem = ProblemDNS
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		problem = ProblemTimeout
	case errors.Is(err, syscall.ECONNREFUSED):
		problem = ProblemRefused
	}
	return &NetworkError{Problem: problem, cause: ErrGateway}
}

func classify(stage NetworkStage, err error) *NetworkError {
	var prior *NetworkError
	if errors.As(err, &prior) {
		if prior.Stage != "" {
			return prior
		}
		e := *prior
		e.Stage = stage
		return &e
	}
	e := &NetworkError{Stage: stage, Problem: ProblemInvalid, cause: err}
	var status httpStatus
	var rpc *RPCError
	switch {
	case errors.Is(err, context.Canceled):
		e.Problem = ProblemCanceled
	case errors.Is(err, context.DeadlineExceeded):
		e.Problem = ProblemTimeout
	case errors.As(err, &status):
		e.Problem, e.HTTPStatus = ProblemHTTP, int(status)
		if status == http.StatusProxyAuthRequired {
			e.Problem = ProblemProxy
		}
	case errors.Is(err, ErrMaintenance):
		e.Problem = ProblemMaintenance
	case errors.Is(err, ErrVersion):
		e.Problem = ProblemVersion
	case errors.As(err, &rpc):
		e.Problem = ProblemRejected
	case errors.Is(err, ErrDisconnected):
		e.Problem = ProblemNetwork
	}
	return e
}

func (d connector) finish(stage NetworkStage, attempt int, start time.Time, err error) error {
	return d.finishVersion(stage, attempt, start, "", err)
}

func (d connector) finishVersion(stage NetworkStage, attempt int, start time.Time, version string, err error) error {
	event := NetworkEvent{Stage: stage, Attempt: attempt, Duration: time.Since(start)}
	if err == nil {
		event.Version = version
	}
	if err != nil {
		e := classify(stage, err)
		if e.Stage != stage {
			return e
		} // already recorded by the failing substep
		event.Problem, event.HTTPStatus = e.Problem, e.HTTPStatus
		err = e
	}
	if d.observe != nil {
		d.observe(event)
	}
	return err
}

// Only transport failures before authentication may advance to another
// official host. Do not turn rejection, rate limits or bad TLS into retries.
func canSwitch(ctx context.Context, err error) bool {
	var e *NetworkError
	if ctx.Err() != nil || !errors.As(err, &e) {
		return false
	}
	switch e.Problem {
	case ProblemDNS, ProblemTimeout, ProblemRefused, ProblemNetwork, ProblemNoRoute:
		return true
	case ProblemHTTP:
		return errors.Is(err, ErrRouteRetired) || e.HTTPStatus == 502 || e.HTTPStatus == 503 || e.HTTPStatus == 504
	}
	return false
}
