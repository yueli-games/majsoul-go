package majsoul

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math/big"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

// Give the real HTTP and WebSocket stacks paired in-memory connections. No
// operating-system listener, proxy or DNS lookup is needed by the test suite.
type pipeListener struct {
	incoming chan net.Conn
	done     chan struct{}
	close    sync.Once
}

func (p *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-p.incoming:
		return conn, nil
	case <-p.done:
		return nil, net.ErrClosed
	}
}

func (p *pipeListener) Close() error {
	p.close.Do(func() { close(p.done) })
	return nil
}

func (p *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func (p *pipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case p.incoming <- server:
		return client, nil
	case <-p.done:
	case <-ctx.Done():
	}
	client.Close()
	server.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, net.ErrClosed
}

func localConnector(t *testing.T, handler http.Handler) connector {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		DNSNames: []string{"game.maj-soul.com", "router.maj-soul.com", "test.maj-soul.com"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	serverTLS := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	clientTLS := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	listener := &pipeListener{incoming: make(chan net.Conn), done: make(chan struct{})}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second}
	finished := make(chan error, 1)
	go func() { finished <- server.Serve(tls.NewListener(listener, serverTLS)) }()
	t.Cleanup(func() {
		server.Close()
		if err := <-finished; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("test transport: %v", err)
		}
	})
	d := official()
	d.bundles = &bundleCache{}
	tr := &http.Transport{DialContext: listener.dial, TLSClientConfig: clientTLS}
	t.Cleanup(tr.CloseIdleConnections)
	d.http.Transport = tr
	d.ws.Proxy = nil
	d.ws.NetDialContext = listener.dial
	d.ws.TLSClientConfig = clientTLS
	return d
}
