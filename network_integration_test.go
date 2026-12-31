package majsoul

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

func TestSwitchOnlyBeforeLogin(t *testing.T) {
	for _, scenario := range []string{"routers", "multi-http", "multi-dropped", "multi-403", "multi-429", "multi-rejected"} {
		t.Run(scenario, func(t *testing.T) {
			g := simulate(t, scenario, nil)
			var events []NetworkEvent
			var mu sync.Mutex
			g.connector.observe = func(e NetworkEvent) {
				mu.Lock()
				defer mu.Unlock()
				events = append(events, e)
			}
			var submissions int
			client, err := g.connector.login(t.Context(), fixtureCredentials(t), LoginOptions{BeforeLogin: func() error { submissions++; return nil }})
			if client != nil {
				defer client.Close()
			}
			switch scenario {
			case "multi-403", "multi-429", "multi-rejected":
				var e *NetworkError
				if client != nil || !errors.As(err, &e) || submissions != 0 || g.downloads("/gateway") != 1 || slices.Contains(g.calls(), catalog.Login) {
					t.Fatal("rejection was retried", err, g.calls())
				}
				if scenario == "multi-rejected" && e.Problem != ProblemRejected || scenario == "multi-429" && e.HTTPStatus != 429 || scenario == "multi-403" && e.HTTPStatus != 403 {
					t.Fatal(e)
				}
				return
			}
			if err != nil || submissions != 1 {
				t.Fatal(err, submissions)
			}
			expected := []string{catalog.RequestConnection, catalog.Login}
			if scenario == "multi-dropped" {
				expected = append([]string{catalog.RequestConnection}, expected...)
			}
			if !slices.Equal(g.calls(), expected) {
				t.Fatal(g.calls())
			}
			want := StageWebSocket
			if scenario == "routers" {
				want = StageRoutes
			}
			if !slices.ContainsFunc(events, func(e NetworkEvent) bool { return e.Stage == want && e.Attempt == 2 && e.Problem == "" }) {
				t.Fatal("missing successful second attempt", events)
			}
		})
	}
	g := simulate(t, "multi-http", func(r *request) bool {
		if r.method != catalog.Login {
			return false
		}
		r.reply(&wire.ResLogin{Error: &wire.Error{Code: 151}})
		return true
	})
	_, err := g.connector.login(t.Context(), fixtureCredentials(t), LoginOptions{})
	var rpc *RPCError
	if !errors.As(err, &rpc) || !slices.Equal(g.calls(), []string{catalog.RequestConnection, catalog.Login}) {
		t.Fatal("retried rejected login", err, g.calls())
	}
}

func TestCancelStalledUpgrade(t *testing.T) {
	g := simulate(t, "multi-stall", nil)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := g.connector.probe(ctx, nil); done <- err }()
	for g.downloads("/gateway") == 0 && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || g.downloads("/gateway") != 1 || len(g.calls()) != 0 {
			t.Fatal("not canceled", err, g.calls())
		}
	case <-time.After(time.Second):
		t.Fatal("upgrade not interrupted")
	}
}

func TestRefreshReusesOnlyMatchingPublicMetadata(t *testing.T) {
	g := simulate(t, "routers", nil)
	n := &Network{d: g.connector}
	cfg, err := n.RefreshGateway(t.Context(), nil)
	if err != nil || cfg.Alternates[0] != "https://router.maj-soul.com" || cfg.Alternates[1] != "" {
		t.Fatal(err, cfg)
	}
	other := simulate(t, "routers", nil)
	n = &Network{d: other.connector}
	next, err := n.RefreshGateway(t.Context(), &cfg)
	if err != nil || next != cfg || other.downloads("/1/version.json") != 1 || other.downloads("/1/resversion1.2.3.w.json") != 0 || other.downloads("/assetbundles/DXT/bundle_info_so.majset") != 0 {
		t.Fatal(next, err)
	}
	cfg.Web = "1.2.1.w"
	next, err = n.RefreshGateway(t.Context(), &cfg)
	if err != nil || next.Web == cfg.Web || other.downloads("/1/resversion1.2.3.w.json") != 1 {
		t.Fatal("routing version update missed", err)
	}
	next.Alternates[0] = "https://router.maj-soul.com.evil.test"
	if _, err = n.Probe(t.Context(), &next); err == nil || other.downloads("/api/clientgate/routes") != 0 {
		t.Fatal("untrusted backup router accepted")
	}
}

func TestIsolatedProxyAndSanitizedNetworkErrors(t *testing.T) {
	private := "secret-private-fixture"
	u, _ := url.Parse("http://user:" + private + "@proxy.invalid:8080")
	proxy := NewNetwork(NetworkOptions{Proxy: http.ProxyURL(u)})
	direct := NewNetwork(NetworkOptions{})
	for _, c := range []struct {
		n   *Network
		use bool
	}{{proxy, true}, {direct, false}} {
		tr := c.n.d.http.Transport.(*http.Transport)
		for _, fn := range []func(*http.Request) (*url.URL, error){tr.Proxy, c.n.d.ws.Proxy} {
			if !c.use {
				if fn != nil {
					t.Fatal("direct inherited a proxy")
				}
				continue
			}
			if got, err := fn(&http.Request{}); err != nil || got != u {
				t.Fatal("wrong proxy")
			}
		}
	}
	err := &url.Error{Op: "GET", URL: u.String(), Err: &net.DNSError{Name: private}}
	safe := classify(StageWeb, transportFailure(t.Context(), err))
	if safe.Problem != ProblemDNS || !errors.Is(safe, ErrGateway) || errors.As(safe, &err) || strings.Contains(fmt.Sprint(safe), private) {
		t.Fatal("raw network error escaped")
	}
}

func TestReadOnlyConfigPrefixFromLargeManifest(t *testing.T) {
	doc := `{"config.json":{"prefix":"v9.9.9.w"},"res":{"x":{"config.json":{"prefix":"v9.9.9.w"}},"config.json":{"prefix":"v1.2.3.w"},"tail":"` + strings.Repeat("x", 1<<20) + `"}}`
	r := strings.NewReader(doc)
	if v, err := manifestPrefix(r); err != nil || v != "1.2.3.w" || r.Len() < 1<<19 {
		t.Fatal("unneeded assets consumed or wrong prefix", v, err, r.Len())
	}
	for _, bad := range []string{`{"config.json":{"prefix":"v1.2.3.w"}}`, `{"res":{"other/config.json":{"prefix":"v1.2.3.w"}}}`, `{"res":{"config.json":{"prefix":"v1.2.3.w/../"}}}`, `{"res":{"config.json":{"prefix":"v1.2.3.w"`} {
		if _, err := manifestPrefix(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted untrusted config prefix")
		}
	}
}

func TestSlowFirstRouteLeavesTimeForNext(t *testing.T) {
	g := simulate(t, "multi-stall", nil)
	ctx, cancel := context.WithTimeout(t.Context(), 1800*time.Millisecond)
	defer cancel()
	_, err := g.connector.probe(ctx, nil)
	if err != nil || g.downloads("/gateway") != 2 || !slices.Equal(g.calls(), []string{catalog.RequestConnection}) {
		t.Fatal("stalled upgrade exhausted budget", err, g.calls())
	}
}

func TestRouteSwitchBoundAndRejections(t *testing.T) {
	g := simulate(t, "attempt-limit", nil)
	dials := 0
	g.connector.ws.NetDialContext = func(context.Context, string, string) (net.Conn, error) {
		dials++
		return nil, net.ErrClosed
	}
	if _, err := g.connector.probe(t.Context(), nil); !errors.Is(err, ErrGateway) || dials != 3 || len(g.calls()) != 0 {
		t.Fatal("socket attempts were not bounded", dials, err)
	}
	// The same policy applies to route lookup, a WSS upgrade and connection
	// negotiation. Unknown failures must not be treated as network outages.
	for _, e := range []*NetworkError{
		{Problem: ProblemTLS}, {Problem: ProblemRejected}, {Problem: ProblemProxy},
		{Problem: ProblemHTTP, HTTPStatus: 401}, {Problem: ProblemHTTP, HTTPStatus: 429},
		{Problem: ProblemInvalid}, {Problem: ProblemMaintenance},
	} {
		if canSwitch(t.Context(), e) {
			t.Fatal("unsafe retry", e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if canSwitch(ctx, &NetworkError{Problem: ProblemTimeout}) {
		t.Fatal("retried after cancellation")
	}
}
